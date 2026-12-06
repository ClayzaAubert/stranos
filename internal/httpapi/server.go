package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/auth"
	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/httpapi/webui"
	"github.com/stranos/stranos/internal/oidc"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/settings"
	"github.com/stranos/stranos/internal/store"
)

// Server wires HTTP handlers.
type Server struct {
	Cfg      *config.Config
	Store    *store.Store
	Auth     *auth.Service
	GH       *github.Client
	OIDC     *oidc.Verifier
	Pipeline *pipeline.Pipeline
	Agent    agentclient.Agent
	Bus      *events.Bus
	Settings *settings.Service
	Log      *slog.Logger
	Version  string

	limiter *rateLimiter
	sseMu   sync.Mutex
	sse     map[string]int
	setupMu sync.Mutex // serializes the one-time GitHub App bootstrap
}

// New builds the HTTP server state.
func New(cfg *config.Config, st *store.Store, au *auth.Service, gh *github.Client,
	ver *oidc.Verifier, pl *pipeline.Pipeline, ag agentclient.Agent, bus *events.Bus,
	sec *settings.Service, log *slog.Logger, version string) *Server {
	return &Server{
		Cfg: cfg, Store: st, Auth: au, GH: gh, OIDC: ver, Pipeline: pl, Agent: ag, Bus: bus,
		Settings: sec, Log: log, Version: version, limiter: newRateLimiter(),
	}
}

type ctxKey int

const (
	ctxRequestID ctxKey = iota
	ctxLogger
	ctxSession
)

func requestIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxRequestID).(string)
	return v
}

func loggerFrom(ctx context.Context) *slog.Logger {
	v, _ := ctx.Value(ctxLogger).(*slog.Logger)
	return v
}

func sessionFrom(ctx context.Context) *store.SessionWithUser {
	v, _ := ctx.Value(ctxSession).(*store.SessionWithUser)
	return v
}

// Handler returns the full router.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(s.middlewareRequestID)
	r.Use(s.middlewareLogger)
	r.Use(s.middlewareRecover)
	r.Use(s.middlewareHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		respondJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", s.handleReady)
	r.Get("/metrics", s.handleMetrics)
	r.Get("/internal/tls/ask", s.handleTLSAsk)

	r.Route("/auth", func(r chi.Router) {
		r.Use(s.middlewareRate("auth", 10, time.Minute, ipKey))
		r.Get("/github/login", s.handleLogin)
		r.Get("/github/callback", s.handleCallback)
		r.Post("/logout", s.handleLogout)
		r.Get("/dev-login", s.handleDevLogin)
	})
	r.Get("/github/installed", s.handleInstalled)

	r.With(s.middlewareRate("setup", 20, time.Minute, ipKey)).Get("/api/v1/setup/github-app", s.handleSetupManifest)
	r.With(s.middlewareRate("setup", 20, time.Minute, ipKey)).Post("/api/v1/setup/github-app", s.handleSetupComplete)

	r.Post("/webhooks/github", s.handleWebhook)

	r.Route("/api/v1/ci", func(r chi.Router) {
		r.Use(s.middlewareRate("ci", 60, time.Minute, ciKey))
		r.Post("/builds", s.handleCIBuild)
		r.Post("/builds/{rid}/events", s.handleCIEvent)
		r.Post("/builds/{rid}/logs", s.handleCILogs)
		r.Put("/builds/{rid}/artifact", s.handleCIArtifact)
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/system/info", s.handleSystemInfo)

		r.Group(func(r chi.Router) {
			r.Use(s.middlewareSession)
			r.Use(s.middlewareRate("api", 120, time.Minute, userKey))
			r.Use(s.middlewareCSRF)

			r.Get("/me", s.handleMe)
			r.Get("/system/setup-status", s.handleSetupStatus)
			r.Get("/installations", s.handleInstallations)
			r.Get("/repos", s.handleRepos)
			r.Post("/projects/detect", s.handleDetect)
			r.Get("/slugs/check", s.handleSlugCheck)

			r.Get("/projects", s.handleListProjects)
			r.With(s.middlewareRate("create", 10, time.Hour, userKey)).Post("/projects", s.handleCreateProject)
			r.Get("/projects/{id}", s.handleGetProject)
			r.Patch("/projects/{id}", s.handlePatchProject)
			r.Delete("/projects/{id}", s.handleDeleteProject)
			r.Post("/projects/{id}/deploy", s.handleDeploy)
			r.Post("/projects/{id}/pause", s.handlePause)
			r.Post("/projects/{id}/resume", s.handleResume)

			r.Get("/projects/{id}/releases", s.handleListReleases)
			r.Get("/releases/{rid}", s.handleGetRelease)
			r.Get("/releases/{rid}/events", s.handleReleaseEvents)
			r.Get("/releases/{rid}/logs", s.handleReleaseLogs)
			r.Post("/projects/{id}/releases/{rid}/promote", s.handlePromote)
			r.Post("/releases/{rid}/cancel", s.handleCancelRelease)

			r.Get("/projects/{id}/env", s.handleListEnv)
			r.Put("/projects/{id}/env", s.handlePutEnv)
			r.Post("/projects/{id}/env/reveal", s.handleRevealEnv)

			r.Get("/projects/{id}/stream", s.handleProjectStream)
			r.Get("/releases/{rid}/stream", s.handleReleaseStream)
		})
	})

	r.NotFound(s.serveUI)
	r.Get("/*", s.serveUI)
	return r
}

// Middleware.

func (s *Server) middlewareRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 {
			var b [12]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), ctxRequestID, id)
		ctx = context.WithValue(ctx, ctxLogger, s.Log.With("request_id", id))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) middlewareLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		lg := loggerFrom(r.Context())
		if lg == nil {
			lg = s.Log
		}
		lg.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) middlewareRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.Log.Error("panic", "panic", rec, "path", r.URL.Path)
				respondError(w, r, fmt.Errorf("panic: %v", rec))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) middlewareHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) middlewareSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			respondError(w, r, apperr.ErrUnauthorized.Wrap(errors.New("no session")))
			return
		}
		sw, err := s.Auth.LoadSession(r.Context(), c.Value)
		if err != nil || sw == nil {
			respondError(w, r, apperr.ErrUnauthorized.Wrap(errors.New("invalid session")))
			return
		}
		ctx := context.WithValue(r.Context(), ctxSession, sw)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) middlewareCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		sw := sessionFrom(r.Context())
		if sw == nil || !auth.CheckCSRF(sw.CSRFToken, r.Header.Get("X-CSRF-Token")) {
			respondError(w, r, apperr.ErrForbidden.Wrap(errors.New("csrf token mismatch")))
			return
		}
		next.ServeHTTP(w, r)
	})
}

const (
	sessionCookie = "stranos_session"
	csrfCookie    = "stranos_csrf"
	stateCookie   = "stranos_oauth_state"
	nextCookie    = "stranos_oauth_next"
)

// Cookie helpers.

func (s *Server) secure(r *http.Request) bool {
	return s.Cfg.Env != "development" || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) setSessionCookies(w http.ResponseWriter, r *http.Request, token, csrf string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(ttl.Seconds()),
	})
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookie, Value: csrf, Path: "/", HttpOnly: false, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(ttl.Seconds()),
	})
}

func (s *Server) clearCookies(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{sessionCookie, csrfCookie, stateCookie, nextCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1,
			HttpOnly: name != csrfCookie, Secure: s.secure(r), SameSite: http.SameSiteLaxMode})
	}
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") ||
		strings.HasPrefix(r.URL.Path, "/webhooks/") || strings.HasPrefix(r.URL.Path, "/internal/") {
		http.NotFound(w, r)
		return
	}
	sub, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name != "" {
		if f, err := sub.Open(name); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				if strings.HasPrefix(name, "_nuxt/") || strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.FileServer(http.FS(sub)).ServeHTTP(w, r)
				return
			}
		}
		if strings.HasPrefix(name, "_nuxt/") || strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The only allowed inline script is Nuxt UI's post-hydration cleanup of the
	// pre-hydration color style. Keep the hash in sync with @nuxt/ui's colors plugin.
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; img-src 'self' data: https://avatars.githubusercontent.com; "+
			"style-src 'self' 'unsafe-inline'; script-src 'self' 'sha256-tYCcUbFfjZ9QESuTWESGWrFg2SmiEdyD2MYUfRWUgK0='; "+
			"connect-src 'self'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(index)
}

func (s *Server) remoteIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" && s.Cfg.Env != "development" {
		if i := strings.IndexByte(v, ','); i > 0 {
			v = v[:i]
		}
		return strings.TrimSpace(v)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
