// Package brief refreshes AI-maintained recruiter briefs in the background.
package brief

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

// Generator builds a recruiter brief. openrouter.Client implements it.
type Generator interface {
	GenerateRecruiterBrief(ctx context.Context, in openrouter.BriefInput) (openrouter.BriefResult, error)
}

// SettingsFunc returns the current OpenRouter configuration.
type SettingsFunc func(ctx context.Context) (store.Settings, error)

// GeneratorFactory builds a generator for a configuration. Tests replace it.
type GeneratorFactory func(cfg store.Settings) Generator

// Worker drains pending recruiter brief refreshes.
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
	if n, err := w.store.ResetRunningRecruiterBriefs(w.ctx); err != nil {
		log.Printf("recruiter brief: reset interrupted refreshes: %v", err)
	} else if n > 0 {
		log.Printf("recruiter brief: reset %d interrupted refreshes", n)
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
	brief, ok, err := w.store.ClaimPendingRecruiterBrief(ctx)
	if err != nil || !ok {
		return false, err
	}
	if strings.TrimSpace(cfg.OpenRouterKey) == "" {
		_ = w.store.FailRecruiterBrief(ctx, brief.RecruiterID, "OpenRouter API key is not set")
		return false, nil
	}
	interactions, err := w.store.ListRecruiterInteractions(ctx, brief.RecruiterID)
	if err != nil {
		_ = w.store.FailRecruiterBrief(ctx, brief.RecruiterID, "load interactions: "+err.Error())
		return false, err
	}
	if len(interactions) == 0 {
		_ = w.store.FailRecruiterBrief(ctx, brief.RecruiterID, "recruiter has no interactions to summarize")
		return false, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, w.callTimeout)
	defer cancel()
	res, err := w.newGenerator(cfg).GenerateRecruiterBrief(callCtx, openrouter.BriefInput{
		Interactions: interactions,
	})
	if err != nil {
		msg := err.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		_ = w.store.FailRecruiterBrief(context.Background(), brief.RecruiterID, msg)
		return false, err
	}
	model := cfg.OpenRouterModel
	if err := w.store.CompleteRecruiterBrief(ctx, brief.RecruiterID, res.Data, model); err != nil {
		log.Printf("recruiter brief: store recruiter %d: %v", brief.RecruiterID, err)
		return false, err
	}
	return true, nil
}
