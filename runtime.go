package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/ats"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
)

type runtimeConfig struct {
	databasePath      string
	pluginsDir        string
	openRouterKey     string
	ratingConcurrency int
	syncInterval      time.Duration
}

type appRuntime struct {
	application *app.App
	store       *store.Store
	registry    *pluginhost.Registry
	worker      *rating.Worker
	atsWorker   *ats.Worker
	ctx         context.Context
	cancel      context.CancelFunc
	closeOnce   sync.Once
}

func startRuntime(cfg runtimeConfig) (*appRuntime, error) {
	st, err := store.Open(cfg.databasePath)
	if err != nil {
		return nil, err
	}

	httpClient := &http.Client{Timeout: 30 * time.Second}
	cool := pluginhost.NewCooldown()
	registry := pluginhost.LoadWithSettings(cfg.pluginsDir, httpClient, cool,
		func(ctx context.Context, plugin, key string) (string, error) {
			return st.PluginSetting(ctx, plugin, key)
		})

	ctx, cancel := context.WithCancel(context.Background())
	var application *app.App
	worker := rating.New(st, func(ctx context.Context) (store.Settings, error) {
		return application.CurrentSettings(ctx)
	}, cfg.ratingConcurrency)
	atsWorker := ats.New(st, ats.NewChecker(httpClient))
	application = app.New(st, registry, worker, cfg.openRouterKey)
	application.SetATSWorker(atsWorker)
	worker.Start(ctx)
	atsWorker.Start(ctx)

	if err := application.EnsurePluginSources(ctx); err != nil {
		log.Printf("ensure plugin sources: %v", err)
	}
	startAutoSync(ctx, application, cfg.syncInterval)

	return &appRuntime{
		application: application,
		store:       st,
		registry:    registry,
		worker:      worker,
		atsWorker:   atsWorker,
		ctx:         ctx,
		cancel:      cancel,
	}, nil
}

func (r *appRuntime) Close() {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		r.atsWorker.Stop()
		r.worker.Stop()
		r.application.CloseApplications()
		r.cancel()
		r.registry.Close()
		_ = r.store.Close()
	})
}

// syncInterval parses GH_SYNC_INTERVAL. An empty or invalid value disables
// automatic sync. Intervals shorter than a minute are clamped so a typo cannot
// hammer every source.
func syncInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("GH_SYNC_INTERVAL"))
	if raw == "" {
		return 0
	}
	interval, err := time.ParseDuration(raw)
	if err != nil || interval <= 0 {
		log.Printf("GH_SYNC_INTERVAL %q is not a positive duration, auto sync is off", raw)
		return 0
	}
	if interval < time.Minute {
		log.Printf("GH_SYNC_INTERVAL %q is shorter than a minute, using 1m", raw)
		return time.Minute
	}
	return interval
}

func startAutoSync(ctx context.Context, application *app.App, interval time.Duration) {
	if interval <= 0 {
		return
	}
	go func() {
		run := func() {
			summary := application.SyncDue(ctx, interval)
			if len(summary.Results) > 0 || len(summary.Errors) > 0 {
				log.Printf("auto sync: %s", summary.Message)
			}
			for _, failure := range summary.Errors {
				log.Printf("auto sync error: %s", failure)
			}
		}
		run()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}
