// AI service: deterministic insight engine for the SA Portal.
// Win-probability scoring, org-wide opportunity insights, weekly summaries.
// Standalone microservice — build & host independently.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"ai/config"
	"ai/handler"
	"ai/routes"
	"ai/services"
)

func main() {
	cfg := config.Load("ai")
	ctx := context.Background()

	pool, err := services.Connect(ctx, cfg.DataServiceURL, cfg.InternalToken)
	if err != nil {
		slog.Error("dataservice connect failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	jwtm := services.NewManager(cfg.JWTSecret, cfg.JWTAccessTTL, cfg.JWTRefreshTTL)
	h := &handler.Handler{DB: pool, Model: handler.ModelConfig{
		BaseURL: cfg.AIModelBaseURL, APIKey: cfg.AIModelAPIKey, Name: cfg.AIModelName, Timeout: cfg.AIModelTimeout,
	}, Models: services.NewModelStore(pool, cfg.AIEncryptionKey, cfg.JWTSecret)}

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           routes.New(h, jwtm),
		ReadHeaderTimeout: 5 * time.Second,
	}
	slog.Info("ai listening", "addr", cfg.Addr())
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("serve failed", "err", err)
		os.Exit(1)
	}
}
