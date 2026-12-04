// Command stranos-agent serves the root helper API over a unix socket.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"
	"time"

	"github.com/stranos/stranos/internal/agent"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	socket := env("AGENT_SOCKET", "/run/stranos/agent.sock")
	cfg := agent.Config{
		Version:           version,
		AppsRoot:          env("APPS_ROOT", "/srv/apps"),
		EnvDir:            env("ENV_DIR", "/etc/stranos/env"),
		CaddySnippetsDir:  env("CADDY_SNIPPETS_DIR", "/etc/caddy/apps.d"),
		Caddyfile:         env("CADDYFILE", "/etc/caddy/Caddyfile"),
		NodeDir:           env("NODE_DIR", "/opt/stranos/node"),
		StagingRoot:       env("STAGING_DIR", "/var/lib/stranos/staging"),
		TargetArch:        env("TARGET_ARCH", "amd64"),
		DefaultMemoryMB:   envInt("DEFAULT_MEMORY_MB", 512),
		DefaultCPUPercent: envInt("DEFAULT_CPU_PERCENT", 100),
	}
	s := agent.NewServer(cfg)
	s.Log = logger

	if err := os.MkdirAll(filepathDir(socket), 0o750); err != nil {
		return err
	}
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(socket)
	}()
	if err := os.Chmod(socket, 0o660); err != nil {
		return err
	}
	if g, err := user.LookupGroup("stranos"); err == nil {
		if gid, err := strconv.Atoi(g.Gid); err == nil {
			_ = os.Chown(socket, 0, gid)
		}
	}

	hs := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Minute,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() {
		logger.Info("stranos-agent listening", "socket", socket, "version", version)
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return hs.Shutdown(shutdownCtx)
}

func filepathDir(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
