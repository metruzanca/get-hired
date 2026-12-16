// Package questions generates interview questions for applications in the background.
package questions

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/store"
)

// Generator builds interview questions. openrouter.Client implements it.
type Generator interface {
	GenerateInterviewQuestions(ctx context.Context, in openrouter.QuestionInput) (openrouter.QuestionResult, error)
}

// SettingsFunc returns the current OpenRouter configuration.
type SettingsFunc func(ctx context.Context) (store.Settings, error)

// GeneratorFactory builds a generator for a configuration. Tests replace it.
type GeneratorFactory func(cfg store.Settings) Generator

// Worker drains queued interview question runs.
type Worker struct {
	store        *store.Store
	settings     SettingsFunc
	newGenerator GeneratorFactory
	callTimeout  time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu   sync.Mutex
	wake chan struct{}
}

func New(st *store.Store, settings SettingsFunc) *Worker {
	return &Worker{
		store:    st,
		settings: settings,
		newGenerator: func(cfg store.Settings) Generator {
			client := openrouter.New(cfg.OpenRouterKey, cfg.OpenRouterModel)
			if base := strings.TrimSpace(os.Getenv("GH_OPENROUTER_BASE_URL")); base != "" {
				client.BaseURL = base
			}
			return client
		},
		callTimeout: 2 * time.Minute,
		wake:        make(chan struct{}),
	}
}

func (w *Worker) Start(ctx context.Context) {
	w.ctx, w.cancel = context.WithCancel(ctx)
	if n, err := w.store.ResetInterviewQuestionRuns(w.ctx); err != nil {
		log.Printf("questions: reset interrupted runs: %v", err)
	} else if n > 0 {
		log.Printf("questions: reset %d interrupted runs", n)
	}
	w.wg.Add(1)
	go w.loop()
}

func (w *Worker) Stop() {
	if w.cancel == nil {
		return
	}
	w.cancel()
	w.wg.Wait()
}

func (w *Worker) Wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	close(w.wake)
	w.wake = make(chan struct{})
}

func (w *Worker) wakeChan() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wake
}

func (w *Worker) loop() {
	defer w.wg.Done()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-ticker.C:
		case <-w.wakeChan():
		}
		for {
			more, err := w.processOne(w.ctx)
			if !more || err != nil || w.ctx.Err() != nil {
				break
			}
		}
	}
}

func (w *Worker) processOne(ctx context.Context) (bool, error) {
	cfg, err := w.settings(ctx)
	if err != nil {
		return false, err
	}
	run, ok, err := w.store.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil || !ok {
		return false, err
	}
	if strings.TrimSpace(cfg.OpenRouterKey) == "" {
		_ = w.store.FailInterviewQuestionRun(ctx, run.ID, "OpenRouter API key is not set")
		return false, nil
	}
	if strings.TrimSpace(cfg.ResumeJSON) == "" {
		_ = w.store.FailInterviewQuestionRun(ctx, run.ID, "master resume is not set")
		return false, nil
	}
	dossier, err := w.store.GetInterviewQuestionDossier(ctx, run.ApplicationID)
	if err != nil {
		_ = w.store.FailInterviewQuestionRun(ctx, run.ID, "load application: "+err.Error())
		return false, err
	}
	callCtx, cancel := context.WithTimeout(ctx, w.callTimeout)
	defer cancel()
	res, err := w.newGenerator(cfg).GenerateInterviewQuestions(callCtx, openrouter.QuestionInput{
		Dossier:       dossier,
		ResumeJSON:    cfg.ResumeJSON,
		MatchingNotes: cfg.MatchingNotes,
		Preferences:   cfg.Preferences,
	})
	if err != nil {
		_ = w.store.FailInterviewQuestionRun(context.Background(), run.ID, err.Error())
		return false, err
	}
	if err := w.store.CompleteInterviewQuestionRun(
		ctx, run, res.Data, res.Usage, cfg.OpenRouterModel,
	); err != nil {
		log.Printf("questions: complete run %d for application %d: %v", run.ID, run.ApplicationID, err)
		return false, err
	}
	return true, nil
}
