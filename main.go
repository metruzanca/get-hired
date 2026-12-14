//go:build !desktop

package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
)

func main() {
	rt, err := startRuntime(runtimeConfig{
		databasePath:      env("GH_DB", "./data/get-hired.db"),
		pluginsDir:        env("GH_PLUGINS_DIR", "./plugins"),
		openRouterKey:     os.Getenv("OPENROUTER_API_KEY"),
		ratingConcurrency: envInt("GH_RATING_CONCURRENCY", 3),
		syncInterval:      syncInterval(),
	})
	if err != nil {
		log.Fatalf("start app: %v", err)
	}
	defer rt.Close()

	addr := env("GH_ADDR", "0.0.0.0:8080")
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		addr = "0.0.0.0:" + port
	}

	s := newAppServer(rt.application, serverOptions{addr: addr})
	username := strings.TrimSpace(os.Getenv("GH_USERNAME"))
	password := os.Getenv("GH_PASSWORD")
	if username != "" || password != "" {
		if username == "" || password == "" {
			log.Fatal("GH_USERNAME and GH_PASSWORD must both be set to enable auth")
		}
		s.Use(newAuthGate(username, password, assetHref("/style.css", styleCSS)).middleware)
	}

	if err := s.Run(context.Background()); err != nil {
		if strings.Contains(err.Error(), "address already in use") {
			log.Fatalf("%v\nset GH_ADDR to another address, for example GH_ADDR=0.0.0.0:8788", err)
		}
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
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
