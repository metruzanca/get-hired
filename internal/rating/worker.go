// Package rating runs background match ratings against the master resume.
package rating

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/store"
)

// Rater matches one posting. openrouter.Client implements it.
type Rater interface {
	Rate(ctx context.Context, in openrouter.RateInput) (openrouter.RateResult, error)
}

// SettingsFunc returns the current rating configuration. The app applies its
// environment fallbacks here.
type SettingsFunc func(ctx context.Context) (store.Settings, error)

// RaterFactory builds a rater for a configuration. Tests replace it.
type RaterFactory func(cfg store.Settings) Rater

// errPaused stops a drain without treating a rate limit as a failure.
var errPaused = errors.New("rating paused")

// Worker drains pending postings in the background.
type Worker struct {
	store       *store.Store
	settings    SettingsFunc
	newRater    RaterFactory
	workers     int
	callTimeout time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu         sync.Mutex
	wake       chan struct{}
	fatal      bool
	pauseUntil time.Time

	raterMu  sync.Mutex
	rater    Rater
	raterKey string
}

// New creates a worker. workers is clamped to at least 1.
func New(st *store.Store, settings SettingsFunc, workers int) *Worker {
	if workers < 1 {
		workers = 1
	}
	return &Worker{
		store:    st,
		settings: settings,
		newRater: func(cfg store.Settings) Rater {
			client := openrouter.New(cfg.OpenRouterKey, cfg.OpenRouterModel)
			if base := strings.TrimSpace(os.Getenv("GH_OPENROUTER_BASE_URL")); base != "" {
				client.BaseURL = base
			}
			return client
		},
		workers:     workers,
		callTimeout: 2 * time.Minute,
		wake:        make(chan struct{}),
	}
}

// Start recovers interrupted rows and starts the worker goroutines.
func (w *Worker) Start(ctx context.Context) {
	w.ctx, w.cancel = context.WithCancel(ctx)
	if n, err := w.store.ResetRunningRatings(w.ctx); err != nil {
		log.Printf("rating: reset interrupted ratings: %v", err)
	} else if n > 0 {
		log.Printf("rating: reset %d interrupted ratings", n)
	}
	for i := 0; i < w.workers; i++ {
		w.wg.Add(1)
		go w.loop()
	}
}

// Stop cancels the workers and waits for them to finish.
func (w *Worker) Stop() {
	if w.cancel == nil {
		return
	}
	w.cancel()
	w.wg.Wait()
}

// Wake clears a paused or fatal state and nudges every worker.
func (w *Worker) Wake() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fatal = false
	w.pauseUntil = time.Time{}
	close(w.wake)
	w.wake = make(chan struct{})
}

func (w *Worker) loop() {
	defer w.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-ticker.C:
		case <-w.wakeChan():
		}
		if w.paused() {
			continue
		}
		for {
			more, err := w.processOne(w.ctx)
			if !more || err != nil {
				break
			}
			if w.ctx.Err() != nil {
				return
			}
		}
	}
}

func (w *Worker) wakeChan() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wake
}

func (w *Worker) paused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fatal {
		return true
	}
	return time.Now().Before(w.pauseUntil)
}

func (w *Worker) pauseFor(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if d < 5*time.Second {
		d = 5 * time.Second
	}
	if d > 5*time.Minute {
		d = 5 * time.Minute
	}
	w.pauseUntil = time.Now().Add(d)
}

func (w *Worker) setFatal() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fatal = true
}

// processOne claims and rates a single pending posting. It returns true when it
// handled a posting and a fatal error when the worker should stop retrying.
func (w *Worker) processOne(ctx context.Context) (bool, error) {
	cfg, err := w.settings(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(cfg.OpenRouterKey) == "" || strings.TrimSpace(cfg.ResumeJSON) == "" {
		return false, nil
	}
	posting, ok, err := w.store.ClaimPendingPosting(ctx)
	if err != nil || !ok {
		return false, err
	}

	callCtx, cancel := context.WithTimeout(ctx, w.callTimeout)
	defer cancel()
	res, err := w.raterFor(cfg).Rate(callCtx, openrouter.RateInput{
		ResumeJSON:    cfg.ResumeJSON,
		MatchingNotes: cfg.MatchingNotes,
		Preferences:   cfg.Preferences,
		Posting:       posting,
	})
	if err != nil {
		var rl *openrouter.RateLimitError
		if errors.As(err, &rl) {
			_ = w.store.SetPostingRatingPending(context.Background(), posting.ID)
			_ = w.store.SetRatingError(context.Background(), rl.Error())
			w.pauseFor(rl.RetryAfter)
			log.Printf("rating: paused: %v", err)
			return true, errPaused
		}
		var apiErr *openrouter.APIError
		if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 && apiErr.Status != 429 {
			_ = w.store.SetPostingRatingPending(context.Background(), posting.ID)
			_ = w.store.SetRatingError(context.Background(), apiErr.Error())
			w.setFatal()
			log.Printf("rating: stopped after fatal OpenRouter error: %v", err)
			return true, err
		}
		msg := err.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		raw := ""
		var respErr *openrouter.ResponseError
		if errors.As(err, &respErr) {
			raw = respErr.Raw
		}
		_ = w.store.FailRating(context.Background(), posting.ID, msg, raw)
		_ = w.store.SetRatingError(context.Background(), "last rating failed: "+msg)
		log.Printf("rating: posting %d failed: %v", posting.ID, err)
		return true, nil
	}

	if err := w.store.CompleteRating(ctx, posting.ID, res.Rating, res.Raw, cfg.OpenRouterModel, res.Usage, cfg.AutoAdd, cfg.Threshold); err != nil {
		_ = w.store.FailRating(context.Background(), posting.ID, "save rating: "+err.Error(), "")
		return true, err
	}
	_ = w.store.SetRatingError(context.Background(), "")
	log.Printf("rating: posting %d scored %d (job=%t)", posting.ID, res.Rating.Score, res.Rating.IsJobPosting)
	return true, nil
}

// raterFor reuses one client while the key and model stay the same, so rating
// calls share connections.
func (w *Worker) raterFor(cfg store.Settings) Rater {
	key := cfg.OpenRouterKey + "|" + cfg.OpenRouterModel
	w.raterMu.Lock()
	defer w.raterMu.Unlock()
	if w.rater == nil || w.raterKey != key {
		w.rater = w.newRater(cfg)
		w.raterKey = key
	}
	return w.rater
}

// Drain processes pending postings sequentially. It is used by tests and one-off
// maintenance.
func (w *Worker) Drain(ctx context.Context) error {
	for {
		more, err := w.processOne(ctx)
		if errors.Is(err, errPaused) {
			return nil
		}
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// String describes the worker for logs.
func (w *Worker) String() string {
	return fmt.Sprintf("rating worker (%d)", w.workers)
}
