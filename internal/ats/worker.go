package ats

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

// JobChecker checks one posting's linked job. Checker implements it.
type JobChecker interface {
	CheckPosting(ctx context.Context, posting domain.Posting) (domain.ATSPosting, error)
}

// Worker checks linked ATS jobs in the background.
type Worker struct {
	store   *store.Store
	checker JobChecker

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	wake chan struct{}
	mu   sync.Mutex

	recheck     time.Duration
	retry       time.Duration
	noneTTL     time.Duration
	callTimeout time.Duration
}

func New(st *store.Store, checker JobChecker) *Worker {
	return &Worker{
		store:       st,
		checker:     checker,
		wake:        make(chan struct{}),
		recheck:     envDuration("GH_ATS_RECHECK", 24*time.Hour),
		retry:       envDuration("GH_ATS_RETRY", time.Hour),
		noneTTL:     7 * 24 * time.Hour,
		callTimeout: 30 * time.Second,
	}
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func (w *Worker) Start(ctx context.Context) {
	w.ctx, w.cancel = context.WithCancel(ctx)
	if n, err := w.store.ResetATSChecks(w.ctx); err != nil {
		log.Printf("ats: reset interrupted checks: %v", err)
	} else if n > 0 {
		log.Printf("ats: reset %d interrupted checks", n)
	}
	w.wg.Add(1)
	go w.loop()
	w.Wake()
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
	ticker := time.NewTicker(5 * time.Second)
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
			if err != nil {
				log.Printf("ats: %v", err)
				break
			}
			if !more || w.ctx.Err() != nil {
				break
			}
		}
	}
}

func (w *Worker) processOne(ctx context.Context) (bool, error) {
	posting, ok, err := w.store.ClaimATSCheck(ctx, w.recheck, w.retry, w.noneTTL)
	if err != nil || !ok {
		return false, err
	}
	callCtx, cancel := context.WithTimeout(ctx, w.callTimeout)
	defer cancel()
	checked, err := w.checker.CheckPosting(callCtx, posting)
	if errors.Is(err, ErrNoLink) {
		if markErr := w.store.MarkATSNoLink(context.Background(), posting.ID); markErr != nil {
			return true, markErr
		}
		return true, nil
	}
	if err != nil {
		if failErr := w.store.FailATSCheck(context.Background(), posting.ID, checked, err.Error()); failErr != nil {
			return true, failErr
		}
		log.Printf("ats: posting %d check failed: %v", posting.ID, err)
		return true, nil
	}
	if err := w.store.CompleteATSCheck(ctx, posting.ID, checked); err != nil {
		return true, err
	}
	log.Printf("ats: posting %d %s job %s (%s)", posting.ID, checked.Status, checked.JobID, checked.Provider)
	return true, nil
}

// Drain processes every due check sequentially. Tests and one-off maintenance
// use it.
func (w *Worker) Drain(ctx context.Context) error {
	for {
		more, err := w.processOne(ctx)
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

// QueueAll marks every posting for a fresh check.
func (w *Worker) QueueAll(ctx context.Context) (int64, error) {
	n, err := w.store.QueueAllATSChecks(ctx)
	if err != nil {
		return 0, err
	}
	w.Wake()
	return n, nil
}

// Pending reports how many postings still need a first check.
func (w *Worker) Pending(ctx context.Context) (int, error) {
	return w.store.CountATSPending(ctx)
}

// Status is used by the UI to show a short worker label.
func (w *Worker) Status() string {
	return "linked job checker"
}
