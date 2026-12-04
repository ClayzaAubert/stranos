// Package agent implements the root helper API for systemd, Caddy, and app files.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stranos/stranos/internal/agent/caddy"
	"github.com/stranos/stranos/internal/agent/systemd"
	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/archive"
)

var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Config configures the agent.
type Config struct {
	Version           string
	AppsRoot          string
	EnvDir            string
	CaddySnippetsDir  string
	Caddyfile         string
	NodeDir           string
	StagingRoot       string
	TargetArch        string
	DefaultMemoryMB   int
	DefaultCPUPercent int
}

func (c *Config) defaults() {
	if c.AppsRoot == "" {
		c.AppsRoot = "/srv/apps"
	}
	if c.EnvDir == "" {
		c.EnvDir = "/etc/stranos/env"
	}
	if c.CaddySnippetsDir == "" {
		c.CaddySnippetsDir = "/etc/caddy/apps.d"
	}
	if c.Caddyfile == "" {
		c.Caddyfile = "/etc/caddy/Caddyfile"
	}
	if c.NodeDir == "" {
		c.NodeDir = "/opt/stranos/node"
	}
	if c.StagingRoot == "" {
		c.StagingRoot = "/var/lib/stranos/staging"
	}
	if c.TargetArch == "" {
		c.TargetArch = "amd64"
	}
	if c.DefaultMemoryMB <= 0 {
		c.DefaultMemoryMB = 512
	}
	if c.DefaultCPUPercent <= 0 {
		c.DefaultCPUPercent = 100
	}
}

// Server is the agent HTTP handler.
type Server struct {
	Cfg    Config
	Runner Runner
	Node   *NodeManager
	HTTP   *http.Client
	Log    *slog.Logger

	mu         sync.Mutex
	locks      map[string]*sync.Mutex
	reloadMu   sync.Mutex
	lastReload time.Time
	now        func() time.Time
}

type meta struct {
	Slug        string `json:"slug"`
	RuntimeKind string `json:"runtime_kind"`
	Port        int    `json:"port"`
	MemoryMB    int    `json:"memory_mb"`
	CPUPercent  int    `json:"cpu_percent"`
}

// NewServer builds an agent server.
func NewServer(cfg Config) *Server {
	cfg.defaults()
	s := &Server{
		Cfg:    cfg,
		Runner: ExecRunner{},
		HTTP:   &http.Client{Timeout: 5 * time.Second},
		Log:    slog.Default(),
		locks:  map[string]*sync.Mutex{},
		now:    time.Now,
	}
	s.Node = &NodeManager{Dir: cfg.NodeDir, Arch: cfg.TargetArch, Runner: s.Runner}
	return s
}

// Handler returns the routed HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/projects/{id}/provision", s.handleProvision)
	mux.HandleFunc("POST /v1/projects/{id}/releases/{rid}/install", s.handleInstall)
	mux.HandleFunc("POST /v1/projects/{id}/activate", s.handleActivate)
	mux.HandleFunc("PUT /v1/projects/{id}/env", s.handleEnv)
	mux.HandleFunc("POST /v1/projects/{id}/start", s.handleStart)
	mux.HandleFunc("POST /v1/projects/{id}/stop", s.handleStop)
	mux.HandleFunc("POST /v1/projects/{id}/restart", s.handleRestart)
	mux.HandleFunc("GET /v1/projects/{id}/status", s.handleStatus)
	mux.HandleFunc("GET /v1/projects/{id}/logs", s.handleLogs)
	mux.HandleFunc("DELETE /v1/projects/{id}", s.handleDeleteProject)
	mux.HandleFunc("DELETE /v1/projects/{id}/releases/{rid}", s.handleDeleteRelease)
	mux.HandleFunc("POST /v1/node/ensure", s.handleEnsureNode)
	mux.HandleFunc("POST /v1/caddy/reload", s.handleReloadCaddy)
	return s.recoverer(mux)
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.Log.Error("agent panic", "panic", rec, "path", r.URL.Path)
				writeErr(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, agentclient.HealthInfo{OK: true, Version: s.Cfg.Version})
}

func (s *Server) lock(id string) func() {
	s.mu.Lock()
	m, ok := s.locks[id]
	if !ok {
		m = &sync.Mutex{}
		s.locks[id] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

func (s *Server) projectDir(id string) string  { return filepath.Join(s.Cfg.AppsRoot, id) }
func (s *Server) releasesDir(id string) string { return filepath.Join(s.projectDir(id), "releases") }
func (s *Server) releaseDir(id, rid string) string {
	return filepath.Join(s.releasesDir(id), rid)
}
func (s *Server) serviceName(id string) string { return systemd.ServiceName(id) }
func (s *Server) envFile(id string) string     { return filepath.Join(s.Cfg.EnvDir, id+".env") }
func (s *Server) snippetPath(id string) string {
	return filepath.Join(s.Cfg.CaddySnippetsDir, id+".caddy")
}
func (s *Server) metaPath(id string) string { return filepath.Join(s.projectDir(id), "meta.json") }

func (s *Server) loadMeta(id string) (*meta, error) {
	raw, err := os.ReadFile(s.metaPath(id))
	if err != nil {
		return nil, fmt.Errorf("project not provisioned")
	}
	var m meta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("invalid project metadata")
	}
	return &m, nil
}

func (s *Server) saveMeta(id string, m *meta) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicWrite(s.metaPath(id), raw, 0o640)
}

func validProjectID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !idRe.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "invalid project id")
		return "", false
	}
	return id, true
}

func (s *Server) handleProvision(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	var req agentclient.ProvisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.RuntimeKind != "node" && req.RuntimeKind != "binary" && req.RuntimeKind != "static" {
		writeErr(w, http.StatusBadRequest, "invalid runtime kind")
		return
	}
	if !regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`).MatchString(req.Slug) {
		writeErr(w, http.StatusBadRequest, "invalid slug")
		return
	}
	if req.RuntimeKind != "static" && (req.Port < 1024 || req.Port > 65535) {
		writeErr(w, http.StatusBadRequest, "invalid port")
		return
	}
	if req.Limits.MemoryMB == 0 {
		req.Limits.MemoryMB = s.Cfg.DefaultMemoryMB
	}
	if req.Limits.CPUPercent == 0 {
		req.Limits.CPUPercent = s.Cfg.DefaultCPUPercent
	}
	if req.Limits.MemoryMB < 64 || req.Limits.MemoryMB > 8192 {
		writeErr(w, http.StatusBadRequest, "memory limit out of range")
		return
	}
	if req.Limits.CPUPercent < 1 || req.Limits.CPUPercent > 800 {
		writeErr(w, http.StatusBadRequest, "cpu limit out of range")
		return
	}

	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	uid, gid, err := s.ensureUser(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dir := s.projectDir(id)
	for _, d := range []string{dir, s.releasesDir(id)} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.Chown(d, 0, gid); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.Chmod(d, 0o750); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	shared := filepath.Join(dir, "shared")
	if err := os.MkdirAll(shared, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Chown(shared, uid, gid); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Chmod(shared, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	m := &meta{Slug: req.Slug, RuntimeKind: req.RuntimeKind, Port: req.Port, MemoryMB: req.Limits.MemoryMB, CPUPercent: req.Limits.CPUPercent}
	if err := s.saveMeta(id, m); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if err := os.MkdirAll(s.Cfg.EnvDir, 0o750); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	f, err := os.OpenFile(s.envFile(id), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = f.Close()
	if err := os.Chown(s.envFile(id), 0, 0); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.RuntimeKind != "static" {
		unit, err := systemd.Render(systemd.Unit{
			ProjectID: id, Slug: req.Slug, Port: req.Port, MemoryMB: req.Limits.MemoryMB,
			CPUPercent: req.Limits.CPUPercent, EnvFile: s.envFile(id),
			WorkingDir: filepath.Join(dir, "current"), ExecStart: []string{"/bin/true"},
			AppsRoot: s.Cfg.AppsRoot,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.writeUnit(id, unit); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if out, err := s.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("daemon-reload: %v: %s", err, out))
			return
		}
	}
	snippet, err := s.snippetFor(id, *m, false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := atomicWrite(s.snippetPath(id), []byte(snippet), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.reloadCaddy(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) writeUnit(id, content string) error {
	p := filepath.Join("/etc/systemd/system", s.serviceName(id))
	return atomicWrite(p, []byte(content), 0o644)
}

func (s *Server) snippetFor(id string, m meta, paused bool) (string, error) {
	staticDir := "."
	spa := true
	if m.RuntimeKind == "static" {
		if raw, err := os.ReadFile(filepath.Join(s.projectDir(id), "manifest-cache", "static.json")); err == nil {
			var sc archive.StaticConfig
			if json.Unmarshal(raw, &sc) == nil {
				if sc.Dir != "" {
					staticDir = sc.Dir
				}
				spa = sc.SPA
			}
		}
	}
	return caddy.Snippet(caddy.Route{
		ProjectID: id, Slug: m.Slug, RuntimeKind: m.RuntimeKind, Port: m.Port,
		StaticDir: staticDir, SPA: spa, Paused: paused,
	})
}

func (s *Server) reloadCaddy(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if s.now == nil {
		s.now = time.Now
	}
	if wait := 500*time.Millisecond - s.now().Sub(s.lastReload); wait > 0 {
		time.Sleep(wait)
	}
	if out, err := s.Runner.Run(ctx, "caddy", "validate", "--config", s.Cfg.Caddyfile, "--adapter", "caddyfile"); err != nil {
		return fmt.Errorf("caddy validate: %v: %s", err, out)
	}
	if out, err := s.Runner.Run(ctx, "systemctl", "reload", "caddy"); err != nil {
		return fmt.Errorf("reload caddy: %v: %s", err, out)
	}
	s.lastReload = s.now()
	return nil
}

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	rid := r.PathValue("rid")
	if !idRe.MatchString(rid) {
		writeErr(w, http.StatusBadRequest, "invalid release id")
		return
	}
	var req struct {
		StagingPath string `json:"staging_path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	want := filepath.Join(s.Cfg.StagingRoot, rid)
	if filepath.Clean(req.StagingPath) != want {
		writeErr(w, http.StatusBadRequest, "invalid staging path")
		return
	}
	if fi, err := os.Lstat(want); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusBadRequest, "staging tree missing")
		return
	}
	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	if _, err := os.Stat(s.metaPath(id)); err != nil {
		writeErr(w, http.StatusBadRequest, "project not provisioned")
		return
	}
	if _, _, err := s.ensureUser(ctx, id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	u, err := user.Lookup("app-" + id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "app user missing")
		return
	}
	gid, _ := strconv.Atoi(u.Gid)
	target := s.releaseDir(id, rid)
	if readCurrent(s.projectDir(id)) == rid {
		if _, err := os.Stat(target); err == nil {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	}
	if err := withinRoot(s.releasesDir(id), target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = os.RemoveAll(target)
	if err := os.MkdirAll(s.releasesDir(id), 0o750); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := copyTree(want, target, gid); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Chown(target, 0, gid); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Chmod(target, 0o750); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	var req agentclient.ActivateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if !idRe.MatchString(req.ReleaseID) {
		writeErr(w, http.StatusBadRequest, "invalid release id")
		return
	}
	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	m, err := s.loadMeta(id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.Manifest.Validate(s.Cfg.TargetArch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	relDir := s.releaseDir(id, req.ReleaseID)
	if fi, err := os.Stat(relDir); err != nil || !fi.IsDir() {
		writeErr(w, http.StatusBadRequest, "release not installed")
		return
	}
	start := s.now()
	previous := readCurrent(s.projectDir(id))
	projectDir := s.projectDir(id)

	if m.RuntimeKind == "static" {
		sc := req.Manifest.StaticConfigOf()
		dir := "."
		spa := true
		if sc != nil {
			if sc.Dir != "" {
				dir = sc.Dir
			}
			spa = sc.SPA
		}
		root := filepath.Join(relDir, filepath.FromSlash(dir))
		if err := withinRoot(relDir, root); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			writeErr(w, http.StatusBadRequest, "static dir missing")
			return
		}
		if spa {
			if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
				writeErr(w, http.StatusBadRequest, "index.html missing for SPA")
				return
			}
		}
		if err := os.MkdirAll(filepath.Join(projectDir, "manifest-cache"), 0o750); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		scJSON, _ := json.Marshal(archive.StaticConfig{Dir: dir, SPA: spa})
		if err := atomicWrite(filepath.Join(projectDir, "manifest-cache", "static.json"), scJSON, 0o640); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := s.ensureNodeFor(ctx, req.Manifest.Runtime.Node); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		execStart, err := s.resolveCmd(id, req.Manifest)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		unit, err := systemd.Render(systemd.Unit{
			ProjectID: id, Slug: m.Slug, Port: m.Port, MemoryMB: m.MemoryMB, CPUPercent: m.CPUPercent,
			EnvFile: s.envFile(id), WorkingDir: filepath.Join(projectDir, "current"),
			ExecStart: execStart, Binary: req.Manifest.Runtime.Kind == "binary", AppsRoot: s.Cfg.AppsRoot,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.writeUnit(id, unit); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if out, err := s.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("daemon-reload: %v: %s", err, out))
			return
		}
	}

	if err := atomicSymlink(filepath.Join("releases", req.ReleaseID), filepath.Join(projectDir, "current")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if m.RuntimeKind != "static" {
		if out, err := s.Runner.Run(ctx, "systemctl", "restart", s.serviceName(id)); err != nil {
			s.rollback(ctx, id, previous)
			writeJSON(w, http.StatusConflict, agentclient.ActivateResponse{
				OK: false, PreviousReleaseID: previous, Healthy: false, RolledBackTo: previous,
				Reason: fmt.Sprintf("service start failed: %v: %s", err, out), TookMS: time.Since(start).Milliseconds(),
			})
			return
		}
		if err := s.waitHealthy(ctx, m.Port, healthPath(req), healthTimeout(req)); err != nil {
			s.rollback(ctx, id, previous)
			writeJSON(w, http.StatusConflict, agentclient.ActivateResponse{
				OK: false, PreviousReleaseID: previous, Healthy: false, RolledBackTo: previous,
				Reason: err.Error(), TookMS: time.Since(start).Milliseconds(),
			})
			return
		}
	} else if err := s.checkStatic(id, req.Manifest); err != nil {
		s.restore(ctx, id, previous)
		writeJSON(w, http.StatusConflict, agentclient.ActivateResponse{
			OK: false, PreviousReleaseID: previous, Healthy: false, RolledBackTo: previous,
			Reason: err.Error(), TookMS: time.Since(start).Milliseconds(),
		})
		return
	}
	snippet, err := s.snippetWithManifest(id, *m, req.Manifest)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := atomicWrite(s.snippetPath(id), []byte(snippet), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.reloadCaddy(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, agentclient.ActivateResponse{
		OK: true, PreviousReleaseID: previous, Healthy: true, TookMS: time.Since(start).Milliseconds(),
	})
}

func (s *Server) snippetWithManifest(id string, m meta, manifest archive.Manifest) (string, error) {
	staticDir, spa := ".", true
	if sc := manifest.StaticConfigOf(); sc != nil {
		if sc.Dir != "" {
			staticDir = sc.Dir
		}
		spa = sc.SPA
	}
	return caddy.Snippet(caddy.Route{
		ProjectID: id, Slug: m.Slug, RuntimeKind: m.RuntimeKind, Port: m.Port,
		StaticDir: staticDir, SPA: spa,
	})
}

func (s *Server) ensureNodeFor(ctx context.Context, major string) error {
	if major == "" {
		return errors.New("manifest runtime.node required")
	}
	link := filepath.Join(s.Cfg.NodeDir, major)
	if fi, err := os.Stat(filepath.Join(link, "bin", "node")); err == nil && !fi.IsDir() {
		return nil
	}
	_, err := s.Node.Ensure(ctx, major)
	return err
}

func (s *Server) resolveCmd(id string, m archive.Manifest) ([]string, error) {
	cur := filepath.Join(s.projectDir(id), "current")
	cmd := append([]string(nil), m.Runtime.Cmd...)
	if len(cmd) == 0 {
		return nil, errors.New("empty cmd")
	}
	if m.Runtime.Kind == "node" {
		nodePath := filepath.Join(s.Cfg.NodeDir, m.Runtime.Node, "bin", "node")
		if _, err := os.Stat(nodePath); err != nil {
			return nil, fmt.Errorf("node %s not installed", m.Runtime.Node)
		}
		if cmd[0] == "node" {
			cmd[0] = nodePath
		}
	}
	for i, arg := range cmd {
		if i == 0 && m.Runtime.Kind == "node" {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if strings.HasPrefix(arg, "/") || strings.Contains(arg, "..") {
			return nil, fmt.Errorf("invalid cmd path %q", arg)
		}
		if i == 0 {
			p := filepath.Join(cur, filepath.FromSlash(arg))
			if err := withinRoot(cur, p); err != nil {
				return nil, err
			}
			if _, err := os.Stat(p); err != nil {
				return nil, fmt.Errorf("command %q not found in release", arg)
			}
			cmd[i] = p
			continue
		}
		if strings.Contains(arg, "/") || strings.HasSuffix(arg, ".js") || strings.HasSuffix(arg, ".mjs") {
			p := filepath.Join(cur, filepath.FromSlash(strings.TrimPrefix(arg, "./")))
			if err := withinRoot(cur, p); err != nil {
				return nil, err
			}
			if _, err := os.Stat(p); err != nil {
				return nil, fmt.Errorf("cmd file %q not found", arg)
			}
		}
	}
	return cmd, nil
}

func healthPath(req agentclient.ActivateRequest) string {
	if req.Health.Path != "" {
		return req.Health.Path
	}
	if req.Manifest.Health.Path != "" {
		return req.Manifest.Health.Path
	}
	return "/"
}

func healthTimeout(req agentclient.ActivateRequest) time.Duration {
	sec := req.Health.TimeoutS
	if sec <= 0 {
		sec = req.Manifest.Health.TimeoutS
	}
	if sec <= 0 {
		sec = 30
	}
	if sec > 300 {
		sec = 300
	}
	return time.Duration(sec) * time.Second
}

func (s *Server) waitHealthy(ctx context.Context, port int, path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode < 500 {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("health check timeout after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *Server) checkStatic(id string, m archive.Manifest) error {
	sc := m.StaticConfigOf()
	if sc == nil {
		return errors.New("static config missing")
	}
	dir := filepath.Join(s.projectDir(id), "current", filepath.FromSlash(sc.Dir))
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return errors.New("static dir missing")
	}
	if sc.SPA {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
			return errors.New("index.html missing")
		}
	}
	return nil
}

func (s *Server) restore(ctx context.Context, id, previous string) {
	if previous == "" {
		return
	}
	_ = atomicSymlink(filepath.Join("releases", previous), filepath.Join(s.projectDir(id), "current"))
	_, _ = s.Runner.Run(ctx, "systemctl", "restart", s.serviceName(id))
}

func (s *Server) rollback(ctx context.Context, id, previous string) {
	s.restore(ctx, id, previous)
	if previous == "" {
		_, _ = s.Runner.Run(ctx, "systemctl", "stop", s.serviceName(id))
	}
	m, err := s.loadMeta(id)
	if err == nil {
		if snippet, err := s.snippetFor(id, *m, false); err == nil {
			_ = atomicWrite(s.snippetPath(id), []byte(snippet), 0o644)
			_ = s.reloadCaddy(ctx)
		}
	}
}

func (s *Server) handleEnv(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	var req struct {
		Vars map[string]string `json:"vars"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	keys := make([]string, 0, len(req.Vars))
	for k, v := range req.Vars {
		if !envKeyRe.MatchString(k) || len(k) > 255 {
			writeErr(w, http.StatusBadRequest, "invalid env key")
			return
		}
		if k == "PORT" || k == "HOST" || strings.HasPrefix(k, "STRANOS_") {
			writeErr(w, http.StatusBadRequest, "reserved env key")
			return
		}
		if len(v) > 8192 || strings.ContainsAny(v, "\x00\r\n") {
			writeErr(w, http.StatusBadRequest, "invalid env value")
			return
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=\"%s\"\n", k, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(req.Vars[k]))
	}
	unlock := s.lock(id)
	defer unlock()
	if err := os.MkdirAll(s.Cfg.EnvDir, 0o750); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := atomicWrite(s.envFile(id), []byte(b.String()), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Chown(s.envFile(id), 0, 0); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	s.controlService(w, r, "start")
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	s.controlService(w, r, "stop")
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	s.controlService(w, r, "restart")
}

func (s *Server) controlService(w http.ResponseWriter, r *http.Request, action string) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	unlock := s.lock(id)
	defer unlock()
	m, err := s.loadMeta(id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if m.RuntimeKind == "static" {
		paused := action == "stop"
		snippet, err := s.snippetFor(id, *m, paused)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := atomicWrite(s.snippetPath(id), []byte(snippet), 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.reloadCaddy(ctx); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	var args []string
	switch action {
	case "start":
		args = []string{"enable", "--now", s.serviceName(id)}
	case "stop":
		args = []string{"disable", "--now", s.serviceName(id)}
	default:
		args = []string{"restart", s.serviceName(id)}
	}
	if out, err := s.Runner.Run(ctx, "systemctl", args...); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("%v: %s", err, out))
		return
	}
	// Keep the Caddy route in sync: paused services answer 503 instead of a
	// proxy error while the unit is stopped.
	snippet, err := s.snippetFor(id, *m, action == "stop")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := atomicWrite(s.snippetPath(id), []byte(snippet), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.reloadCaddy(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	m, err := s.loadMeta(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	st := agentclient.Status{ReleaseID: readCurrent(s.projectDir(id))}
	if m.RuntimeKind == "static" {
		st.ActiveState = "active"
		st.SubState = "running"
		if raw, err := os.ReadFile(s.snippetPath(id)); err == nil && strings.Contains(string(raw), "This project is paused") {
			st.SubState = "paused"
		}
		writeJSON(w, http.StatusOK, st)
		return
	}
	out, err := s.Runner.Run(r.Context(), "systemctl", "show", "--no-pager",
		"-p", "ActiveState", "-p", "SubState", "-p", "MainPID", "-p", "MemoryCurrent", s.serviceName(id))
	if err != nil {
		st.ActiveState = "inactive"
		writeJSON(w, http.StatusOK, st)
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ActiveState":
			st.ActiveState = v
		case "SubState":
			st.SubState = v
		case "MainPID":
			st.PID, _ = strconv.Atoi(v)
		case "MemoryCurrent":
			if n, err := strconv.ParseUint(v, 10, 64); err == nil && n < 1<<60 {
				st.Memory = n
			}
		}
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	m, err := s.loadMeta(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if m.RuntimeKind == "static" {
		writeJSON(w, http.StatusOK, map[string]string{"logs": ""})
		return
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines <= 0 || lines > 1000 {
		lines = 200
	}
	out, err := s.Runner.Run(r.Context(), "journalctl", "--no-pager", "-o", "cat", "-n", strconv.Itoa(lines), "-u", s.serviceName(id))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": string(out)})
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	_, _ = s.Runner.Run(ctx, "systemctl", "disable", "--now", s.serviceName(id))
	_ = os.Remove(filepath.Join("/etc/systemd/system", s.serviceName(id)))
	_, _ = s.Runner.Run(ctx, "systemctl", "daemon-reload")
	_ = os.Remove(s.snippetPath(id))
	_ = s.reloadCaddy(ctx)
	_ = os.Remove(s.envFile(id))
	if err := withinRoot(s.Cfg.AppsRoot, s.projectDir(id)); err == nil {
		_ = os.RemoveAll(s.projectDir(id))
	}
	s.deleteUser(ctx, id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := validProjectID(w, r)
	if !ok {
		return
	}
	rid := r.PathValue("rid")
	if !idRe.MatchString(rid) {
		writeErr(w, http.StatusBadRequest, "invalid release id")
		return
	}
	unlock := s.lock(id)
	defer unlock()
	if readCurrent(s.projectDir(id)) == rid {
		writeErr(w, http.StatusConflict, "release is current")
		return
	}
	target := s.releaseDir(id, rid)
	if err := withinRoot(s.releasesDir(id), target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.RemoveAll(target); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleEnsureNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if _, err := s.Node.Ensure(r.Context(), req.Version); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleReloadCaddy(w http.ResponseWriter, r *http.Request) {
	if err := s.reloadCaddy(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
