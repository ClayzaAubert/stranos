// Command stranos runs the control plane.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/auth"
	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/httpapi"
	"github.com/stranos/stranos/internal/oidc"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/settings"
	"github.com/stranos/stranos/internal/store"
)

var version = "dev"

func main() {
	if err := dispatch(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DBDSN, cfg.DBMaxOpen, cfg.DBMaxIdle)
	if err != nil {
		return err
	}
	defer st.Close()
	if cfg.DBAutoMigrate {
		if err := st.Migrate(ctx); err != nil {
			return err
		}
	}

	sec, err := settings.New(st, cfg.EncryptionKey)
	if err != nil {
		return err
	}
	gh := github.New(cfg.GitHubAppID, cfg.GitHubPrivateKey, cfg.GitHubClientID, cfg.GitHubClientSecret)
	if cfg.GitHubAPIBase != "" {
		gh.APIBase = cfg.GitHubAPIBase
	}
	applyStoredGitHub(ctx, gh, sec, cfg, logger)
	au, err := auth.New(cfg, st, gh)
	if err != nil {
		return err
	}
	ver := oidc.New(cfg.OIDCAudience, cfg.WorkflowRepo, cfg.WorkflowFile, "", cfg.WorkflowAllowedRe)
	ag := agentclient.New(cfg.AgentSocket)
	bus := events.NewBus()
	pl, err := pipeline.New(cfg, st, gh, ag, bus)
	if err != nil {
		return err
	}
	defer pl.Close()
	pl.Log = logger
	pl.Reconcile(ctx)

	srv := httpapi.New(cfg, st, au, gh, ver, pl, ag, bus, sec, logger, version)
	hs := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      0, // SSE streams
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go housekeeping(ctx, st, logger)

	errc := make(chan error, 1)
	go func() {
		logger.Info("stranos listening", "addr", cfg.ListenAddr, "version", version, "env", cfg.Env)
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	logger.Info("shutting down")
	return hs.Shutdown(shutdownCtx)
}

// applyStoredGitHub merges GitHub App credentials saved by the setup wizard.
// Explicit environment values win; stored values fill the gaps.
func applyStoredGitHub(ctx context.Context, gh *github.Client, sec *settings.Service,
	cfg *config.Config, log *slog.Logger) {
	stored, err := sec.LoadGitHub(ctx)
	if err != nil {
		log.Warn("load stored github app", "err", err)
		return
	}
	if stored == nil {
		return
	}
	creds := *stored
	if cfg.GitHubAppID != 0 {
		creds.AppID = cfg.GitHubAppID
	}
	if cfg.GitHubAppSlug != "" {
		creds.Slug = cfg.GitHubAppSlug
	}
	if cfg.GitHubClientID != "" {
		creds.ClientID = cfg.GitHubClientID
	}
	if cfg.GitHubClientSecret != "" {
		creds.ClientSecret = cfg.GitHubClientSecret
	}
	if cfg.GitHubWebhookSecret != "" {
		creds.WebhookSecret = cfg.GitHubWebhookSecret
	}
	if cfg.GitHubPrivateKey != nil {
		creds.PrivateKey = cfg.GitHubPrivateKey
		creds.PrivateKeyPEM = nil
	}
	gh.Configure(creds)
}

// housekeeping prunes expired sessions and old webhook deliveries.
func housekeeping(ctx context.Context, st *store.Store, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if n, err := st.DeleteExpiredSessions(cctx); err != nil {
				log.Warn("cleanup sessions", "err", err)
			} else if n > 0 {
				log.Info("deleted expired sessions", "count", n)
			}
			if n, err := st.DeleteOldDeliveries(cctx, time.Now().UTC().Add(-7*24*time.Hour)); err != nil {
				log.Warn("cleanup deliveries", "err", err)
			} else if n > 0 {
				log.Info("deleted old webhook deliveries", "count", n)
			}
			cancel()
		}
	}
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}
