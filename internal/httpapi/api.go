package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/detect"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/projects"
	"github.com/stranos/stranos/internal/store"
)

func requireUser(r *http.Request) (*store.SessionWithUser, error) {
	sw := sessionFrom(r.Context())
	if sw == nil || sw.User == nil {
		return nil, apperr.ErrUnauthorized
	}
	return sw, nil
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	checks := map[string]string{"db": "ok", "agent": "ok"}
	status := http.StatusOK
	if err := s.Store.Ping(ctx); err != nil {
		checks["db"] = "error"
		status = http.StatusServiceUnavailable
	}
	if _, err := s.Agent.Health(ctx); err != nil {
		checks["agent"] = "error"
		status = http.StatusServiceUnavailable
	}
	if status != http.StatusOK {
		respondJSON(w, r, status, map[string]any{"status": "degraded", "checks": checks})
		return
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"status": "ok", "checks": checks})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r.RemoteAddr) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP stranos_up Whether the control plane process is up.\n# TYPE stranos_up gauge\nstranos_up 1\n")
	if projectsByStatus, err := s.Store.CountProjectsByStatus(ctx); err == nil {
		fmt.Fprintf(&b, "# TYPE stranos_projects gauge\n")
		for k, v := range projectsByStatus {
			fmt.Fprintf(&b, "stranos_projects{status=%q} %d\n", k, v)
		}
	}
	if releasesByStatus, err := s.Store.CountReleasesByStatus(ctx); err == nil {
		fmt.Fprintf(&b, "# TYPE stranos_releases gauge\n")
		for k, v := range releasesByStatus {
			fmt.Fprintf(&b, "stranos_releases{status=%q} %d\n", k, v)
		}
	}
	if users, err := s.Store.CountUsers(ctx); err == nil {
		fmt.Fprintf(&b, "# TYPE stranos_users gauge\nstranos_users %d\n", users)
	}
	fmt.Fprintf(&b, "# TYPE stranos_sse_subscribers gauge\nstranos_sse_subscribers %d\n", s.Bus.Count())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(b.String()))
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handleTLSAsk(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r.RemoteAddr) {
		http.NotFound(w, r)
		return
	}
	host := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if host == "" || strings.ContainsAny(host, "/\\@ \t\r\n") {
		http.NotFound(w, r)
		return
	}
	suffix := "." + s.Cfg.AppsDomain
	if strings.HasSuffix(host, suffix) {
		slug := strings.TrimSuffix(host, suffix)
		if pr, err := s.Store.GetProjectBySlug(r.Context(), slug); err == nil && pr != nil && pr.Status != "deleted" {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	if ok, err := s.Store.DomainExists(r.Context(), host); err == nil && ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, r, http.StatusOK, map[string]any{
		"version":           s.Version,
		"dashboard_domain":  s.Cfg.DashboardDomain,
		"apps_domain":       s.Cfg.AppsDomain,
		"github_app_slug":   s.GH.Slug(),
		"github_configured": s.GH.Configured(),
		"limits": map[string]any{
			"max_projects":    s.Cfg.MaxProjectsPerUser,
			"max_artifact_mb": s.Cfg.MaxArtifactMB,
		},
		"frameworks": []string{"nextjs", "nuxt", "static", "go"},
	})
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	sw, err := requireUser(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if sw.User.Role != "admin" {
		respondError(w, r, apperr.ErrForbidden)
		return
	}
	type check struct {
		ID   string `json:"id"`
		OK   bool   `json:"ok"`
		Hint string `json:"hint,omitempty"`
	}
	checks := make([]check, 0, 6)
	resolve := func(name string) bool {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupHost(ctx, name)
		return err == nil && len(addrs) > 0
	}
	checks = append(checks, check{ID: "dns_dashboard", OK: resolve(s.Cfg.DashboardDomain),
		Hint: "A/AAAA record untuk " + s.Cfg.DashboardDomain})
	// Probe a random-looking subdomain so this verifies the wildcard record,
	// not just an apex record that may not exist.
	appsOK := resolve("stranos-check." + s.Cfg.AppsDomain)
	checks = append(checks, check{ID: "dns_apps_wildcard", OK: appsOK,
		Hint: "Tambahkan record A * untuk " + s.Cfg.AppsDomain})
	tlsHint := "Sertifikat per subdomain lewat on-demand TLS"
	if s.Cfg.TLSMode == "dns" {
		tlsHint = "Sertifikat wildcard lewat DNS-01; periksa token DNS"
	}
	checks = append(checks, check{ID: "tls", OK: s.Cfg.Env != "development", Hint: tlsHint})
	checks = append(checks, check{ID: "github_app", OK: s.GH.Configured(),
		Hint: "Buat GitHub App dari checklist ini (manifest flow)"})
	checks = append(checks, check{ID: "db", OK: s.Store.Ping(r.Context()) == nil})
	_, agentErr := s.Agent.Health(r.Context())
	checks = append(checks, check{ID: "agent", OK: agentErr == nil, Hint: "Pastikan stranos-agent jalan"})
	respondJSON(w, r, http.StatusOK, map[string]any{"checks": checks})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	sw, err := requireUser(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	// Keep the double-submit cookie in sync.
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: sw.CSRFToken, Path: "/", HttpOnly: false,
		Secure: s.secure(r), SameSite: http.SameSiteLaxMode, MaxAge: int(s.Cfg.SessionTTL.Seconds())})
	u := sw.User
	respondJSON(w, r, http.StatusOK, map[string]any{
		"id": u.ID, "login": u.Login, "name": strPtr(u.Name), "avatar_url": strPtr(u.AvatarURL),
		"role": u.Role, "csrf_token": sw.CSRFToken,
	})
}

func (s *Server) handleInstallations(w http.ResponseWriter, r *http.Request) {
	sw, err := requireUser(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	insts, err := s.Store.ListInstallationsForUser(r.Context(), sw.User.ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	data := make([]map[string]any, 0, len(insts))
	for _, i := range insts {
		data = append(data, map[string]any{
			"id": i.ID, "account_login": i.AccountLogin, "account_type": i.AccountType,
			"repository_selection": i.RepositorySelection,
		})
	}
	installURL := ""
	if slug := s.GH.Slug(); slug != "" {
		installURL = "https://github.com/apps/" + slug + "/installations/new"
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": data, "install_url": installURL})
}

func (s *Server) userToken(r *http.Request) (string, *store.SessionWithUser, error) {
	sw, err := requireUser(r)
	if err != nil {
		return "", nil, err
	}
	token, err := s.Auth.UserToken(r.Context(), sw)
	if err != nil {
		return "", nil, apperr.ErrGitHub.Wrap(err)
	}
	return token, sw, nil
}

func (s *Server) installationForUser(ctx context.Context, userID, internalID string) (*store.Installation, error) {
	insts, err := s.Store.ListInstallationsForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, i := range insts {
		if i.ID == internalID {
			return i, nil
		}
	}
	return nil, nil
}

// findRepo resolves a GitHub repository visible to the user's installations.
func (s *Server) findRepo(r *http.Request, token, userID string, repoID int64) (*store.Installation, *github.Repo, error) {
	insts, err := s.Store.ListInstallationsForUser(r.Context(), userID)
	if err != nil {
		return nil, nil, err
	}
	for _, inst := range insts {
		repos, err := s.GH.ListInstallationRepos(r.Context(), token, inst.GitHubInstallationID)
		if err != nil {
			continue
		}
		for i := range repos {
			if repos[i].ID == repoID {
				return inst, &repos[i], nil
			}
		}
	}
	return nil, nil, apperr.ErrNotFound.Wrap(errors.New("repository not found in installations"))
}

func (s *Server) handleRepos(w http.ResponseWriter, r *http.Request) {
	token, sw, err := s.userToken(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	instID := r.URL.Query().Get("installation_id")
	inst, err := s.installationForUser(r.Context(), sw.User.ID, instID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if inst == nil {
		respondError(w, r, apperr.ErrNotFound)
		return
	}
	repos, err := s.GH.ListInstallationRepos(r.Context(), token, inst.GitHubInstallationID)
	if err != nil {
		respondError(w, r, apperr.ErrGitHub.Wrap(err))
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := make([]map[string]any, 0, len(repos))
	for _, repo := range repos {
		if repo.Archived {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(repo.FullName), q) {
			continue
		}
		var projectID any
		if pr, err := s.Store.GetProjectByRepoID(r.Context(), repo.ID); err == nil && pr != nil {
			projectID = pr.ID
		}
		out = append(out, map[string]any{
			"repo_id": repo.ID, "full_name": repo.FullName, "private": repo.Private,
			"default_branch": repo.DefaultBranch, "pushed_at": ts(repo.PushedAt),
			"owner_avatar_url": repo.Owner.AvatarURL, "project_id": projectID,
		})
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": out, "next_cursor": nil})
}

func (s *Server) handleDetect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RepoID int64  `json:"repo_id"`
		Branch string `json:"branch"`
	}
	if err := decodeJSON(w, r, &req, 64<<10); err != nil {
		respondError(w, r, err)
		return
	}
	token, sw, err := s.userToken(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	inst, repo, err := s.findRepo(r, token, sw.User.ID, req.RepoID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	branch := req.Branch
	if branch == "" {
		branch = repo.DefaultBranch
	}
	det, _, suggested, err := s.Pipeline.Detect(r.Context(),
		&pipeline.RepoAccess{Installation: inst, Repo: *repo, Token: token}, branch, "")
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusOK, map[string]any{
		"framework": det.Framework, "runtime_kind": det.RuntimeKind, "confidence": det.Confidence,
		"suggested": map[string]any{
			"name": suggested, "slug": suggested, "node_version": det.NodeVersion,
			"package_manager": det.PackageManager, "install_command": det.InstallCommand,
			"build_command": det.BuildCommand, "output_dir": det.OutputDir,
		},
		"warnings": det.Warnings,
	})
}

func (s *Server) handleSlugCheck(w http.ResponseWriter, r *http.Request) {
	if _, err := requireUser(r); err != nil {
		respondError(w, r, err)
		return
	}
	slug := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("slug")))
	reason, err := projects.ValidateSlug(r.Context(), s.Store, slug, s.Cfg.ReservedExtra)
	if err != nil {
		respondError(w, r, err)
		return
	}
	resp := map[string]any{"slug": slug, "available": reason == projects.ReasonOK, "reason": string(reason)}
	if reason != projects.ReasonOK {
		resp["suggestion"] = projects.WithSuffix(projects.Suggest(slug))
	}
	respondJSON(w, r, http.StatusOK, resp)
}

// Project DTOs.

type releaseSummary struct {
	ID            string `json:"id"`
	Number        int    `json:"number"`
	Status        string `json:"status"`
	CommitSHA     string `json:"commit_sha,omitempty"`
	CommitMessage any    `json:"commit_message,omitempty"`
	ActivatedAt   any    `json:"activated_at,omitempty"`
	CreatedAt     string `json:"created_at,omitempty"`
}

func releaseSummaryOf(rel *store.Release) *releaseSummary {
	if rel == nil {
		return nil
	}
	return &releaseSummary{ID: rel.ID, Number: rel.Number, Status: rel.Status,
		CommitSHA: rel.CommitSHA, CommitMessage: strPtr(rel.CommitMessage),
		ActivatedAt: tsPtr(rel.ActivatedAt), CreatedAt: ts(rel.CreatedAt)}
}

func (s *Server) projectDTO(ctx context.Context, pr *store.Project) map[string]any {
	var active, latest *store.Release
	if pr.ActiveReleaseID != nil {
		active, _ = s.Store.GetRelease(ctx, *pr.ActiveReleaseID)
	}
	if rels, err := s.Store.ListReleases(ctx, pr.ID, "", 0, 1); err == nil && len(rels) > 0 {
		latest = rels[0]
	}
	bc := map[string]any{}
	if len(pr.BuildConfig) > 0 {
		_ = json.Unmarshal(pr.BuildConfig, &bc)
	}
	return map[string]any{
		"id": pr.ID, "name": pr.Name, "slug": pr.Slug,
		"url":       "https://" + pr.Slug + "." + s.Cfg.AppsDomain,
		"repo":      map[string]any{"id": pr.RepoID, "full_name": pr.RepoFullName, "private": pr.RepoPrivate},
		"framework": pr.Framework, "runtime_kind": pr.RuntimeKind,
		"production_branch": pr.ProductionBranch, "auto_promote": pr.AutoPromote, "status": pr.Status,
		"build_config":   bc,
		"active_release": releaseSummaryOf(active),
		"latest_release": releaseSummaryOf(latest),
		"created_at":     ts(pr.CreatedAt),
		"updated_at":     ts(pr.UpdatedAt),
	}
}

func (s *Server) ownProject(r *http.Request, id string) (*store.Project, error) {
	sw, err := requireUser(r)
	if err != nil {
		return nil, err
	}
	pr, err := s.Store.GetProjectForUser(r.Context(), id, sw.User.ID)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, apperr.ErrNotFound
	}
	return pr, nil
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	sw, err := requireUser(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	limit, cursor := pagination(r)
	rows, err := s.Store.ListProjectsForUser(r.Context(), sw.User.ID, strings.TrimSpace(r.URL.Query().Get("q")), cursor, limit+1)
	if err != nil {
		respondError(w, r, err)
		return
	}
	var next any
	if len(rows) > limit {
		next = rows[limit-1].ID
		rows = rows[:limit]
	}
	data := make([]map[string]any, 0, len(rows))
	for _, pr := range rows {
		dto := s.projectDTO(r.Context(), pr)
		dto["url"] = "https://" + pr.Slug + "." + s.Cfg.AppsDomain
		data = append(data, dto)
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": data, "next_cursor": next})
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusOK, s.projectDTO(r.Context(), pr))
}

type buildConfigInput struct {
	InstallCommand *string `json:"install_command"`
	BuildCommand   *string `json:"build_command"`
	OutputDir      *string `json:"output_dir"`
	NodeVersion    *string `json:"node_version"`
	PackageManager *string `json:"package_manager"`
	RootDirectory  *string `json:"root_directory"`
	MemoryMB       *int    `json:"memory_mb"`
	CPUPercent     *int    `json:"cpu_percent"`
}

func (in buildConfigInput) merge(base pipeline.BuildConfig) pipeline.BuildConfig {
	if in.InstallCommand != nil {
		base.InstallCommand = *in.InstallCommand
	}
	if in.BuildCommand != nil {
		base.BuildCommand = *in.BuildCommand
	}
	if in.OutputDir != nil {
		base.OutputDir = *in.OutputDir
	}
	if in.NodeVersion != nil {
		base.NodeVersion = *in.NodeVersion
	}
	if in.PackageManager != nil {
		base.PackageManager = *in.PackageManager
	}
	if in.RootDirectory != nil {
		base.RootDirectory = *in.RootDirectory
	}
	if in.MemoryMB != nil {
		base.MemoryMB = *in.MemoryMB
	}
	if in.CPUPercent != nil {
		base.CPUPercent = *in.CPUPercent
	}
	return base
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RepoID           int64               `json:"repo_id"`
		Name             string              `json:"name"`
		Slug             string              `json:"slug"`
		ProductionBranch string              `json:"production_branch"`
		Framework        string              `json:"framework"`
		BuildConfig      *buildConfigInput   `json:"build_config"`
		AutoPromote      *bool               `json:"auto_promote"`
		Env              []pipeline.EnvInput `json:"env"`
	}
	if err := decodeJSON(w, r, &req, 256<<10); err != nil {
		respondError(w, r, err)
		return
	}
	token, sw, err := s.userToken(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	inst, repo, err := s.findRepo(r, token, sw.User.ID, req.RepoID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	bc := pipeline.BuildConfig{}
	if req.BuildConfig != nil {
		bc = req.BuildConfig.merge(bc)
	}
	auto := true
	if req.AutoPromote != nil {
		auto = *req.AutoPromote
	}
	pr, err := s.Pipeline.CreateProject(r.Context(), pipeline.CreateInput{
		UserID: sw.User.ID, Installation: inst, Repo: *repo, Token: token,
		Name: req.Name, Slug: req.Slug, Branch: req.ProductionBranch, Framework: req.Framework,
		BuildConfig: bc, AutoPromote: auto, Env: req.Env,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusCreated, s.projectDTO(r.Context(), pr))
}

func (s *Server) handlePatchProject(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Name             *string           `json:"name"`
		ProductionBranch *string           `json:"production_branch"`
		AutoPromote      *bool             `json:"auto_promote"`
		Framework        *string           `json:"framework"`
		BuildConfig      *buildConfigInput `json:"build_config"`
	}
	if err := decodeJSON(w, r, &req, 128<<10); err != nil {
		respondError(w, r, err)
		return
	}
	upd := store.ProjectUpdate{
		Name: pr.Name, ProductionBranch: pr.ProductionBranch, AutoPromote: pr.AutoPromote,
		Framework: pr.Framework, RuntimeKind: pr.RuntimeKind, BuildConfig: pr.BuildConfig,
	}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" || len(n) > 100 {
			respondError(w, r, apperr.ErrValidation.WithDetails(map[string]any{"field": "name"}))
			return
		}
		upd.Name = n
	}
	if req.ProductionBranch != nil {
		if err := pipeline.ValidateBranch(*req.ProductionBranch); err != nil {
			respondError(w, r, apperr.ErrValidation.WithDetails(map[string]any{"field": "production_branch"}))
			return
		}
		upd.ProductionBranch = *req.ProductionBranch
	}
	if req.AutoPromote != nil {
		upd.AutoPromote = *req.AutoPromote
	}
	if req.Framework != nil {
		if !pipeline.SupportedFramework(*req.Framework) {
			respondError(w, r, apperr.ErrFramework)
			return
		}
		upd.Framework = *req.Framework
		upd.RuntimeKind = projects.RuntimeForFramework(*req.Framework)
	}
	var bc pipeline.BuildConfig
	_ = json.Unmarshal(pr.BuildConfig, &bc)
	if req.BuildConfig != nil {
		bc = req.BuildConfig.merge(bc)
	}
	raw, err := json.Marshal(bc)
	if err != nil {
		respondError(w, r, err)
		return
	}
	upd.BuildConfig = raw
	if err := s.Store.UpdateProject(r.Context(), pr.ID, upd); err != nil {
		respondError(w, r, err)
		return
	}
	if upd.Framework != pr.Framework || upd.ProductionBranch != pr.ProductionBranch {
		if err := s.Pipeline.RewriteWorkflow(r.Context(), pr.ID); err != nil {
			s.Log.Warn("rewrite workflow", "project_id", pr.ID, "err", err)
		}
	}
	pr, _ = s.Store.GetProject(r.Context(), pr.ID)
	respondJSON(w, r, http.StatusOK, s.projectDTO(r.Context(), pr))
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req, 4096); err != nil {
		respondError(w, r, err)
		return
	}
	if req.Confirm != pr.Slug {
		respondError(w, r, apperr.ErrValidation.WithDetails(map[string]any{"field": "confirm"}))
		return
	}
	sw, _ := requireUser(r)
	if err := s.Pipeline.DeleteProject(r.Context(), sw.User.ID, pr.ID); err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusAccepted, map[string]any{"deleted": true})
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	sw, _ := requireUser(r)
	if err := s.Pipeline.Redeploy(r.Context(), sw.User.ID, pr.ID); err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusAccepted, map[string]any{"queued": true})
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	sw, _ := requireUser(r)
	if err := s.Pipeline.Pause(r.Context(), sw.User.ID, pr.ID); err != nil {
		respondError(w, r, err)
		return
	}
	respondNoContent(w)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	sw, _ := requireUser(r)
	if err := s.Pipeline.Resume(r.Context(), sw.User.ID, pr.ID); err != nil {
		respondError(w, r, err)
		return
	}
	respondNoContent(w)
}

var _ = detect.Detection{}
