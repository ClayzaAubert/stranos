package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/oidc"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/store"
)

func bearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if len(v) > 7 && strings.EqualFold(v[:7], "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return ""
}

// verifyCI authenticates a release-scoped CI request.
func (s *Server) verifyCI(r *http.Request, rel *store.Release, pr *store.Project) (*oidc.Claims, error) {
	raw := bearer(r)
	if raw == "" {
		return nil, apperr.ErrOIDCInvalid
	}
	claims, err := s.OIDC.Verify(r.Context(), raw, oidc.Expect{
		RepoID: pr.RepoID, Branch: pr.ProductionBranch, Sha: rel.CommitSHA,
		RunID: rel.GHRunID, RunAttempt: rel.GHRunAttempt,
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

func (s *Server) ciRelease(r *http.Request, rid string) (*store.Release, *store.Project, error) {
	rel, err := s.Store.GetRelease(r.Context(), rid)
	if err != nil {
		return nil, nil, err
	}
	if rel == nil {
		return nil, nil, apperr.ErrNotFound
	}
	pr, err := s.Store.GetProject(r.Context(), rel.ProjectID)
	if err != nil || pr == nil {
		return nil, nil, apperr.ErrNotFound
	}
	return rel, pr, nil
}

func (s *Server) handleCIBuild(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID     string `json:"project_id"`
		RunID         int64  `json:"run_id"`
		RunAttempt    int    `json:"run_attempt"`
		RunURL        string `json:"run_url"`
		SHA           string `json:"sha"`
		Ref           string `json:"ref"`
		CommitMessage string `json:"commit_message"`
		CommitAuthor  string `json:"commit_author"`
	}
	if err := decodeJSON(w, r, &req, 64<<10); err != nil {
		respondError(w, r, err)
		return
	}
	raw := bearer(r)
	if raw == "" {
		respondError(w, r, apperr.ErrOIDCInvalid)
		return
	}
	pr, err := s.Store.GetProject(r.Context(), req.ProjectID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if pr == nil {
		respondError(w, r, apperr.ErrNotFound)
		return
	}
	if _, err := s.OIDC.Verify(r.Context(), raw, oidc.Expect{
		RepoID: pr.RepoID, Branch: pr.ProductionBranch, Sha: req.SHA,
		RunID: req.RunID, RunAttempt: req.RunAttempt,
	}); err != nil {
		respondError(w, r, err)
		return
	}
	rel, cfg, err := s.Pipeline.RegisterBuild(r.Context(), pr, pipelineBuildInfo(req.RunID, req.RunAttempt,
		req.RunURL, req.SHA, req.Ref, req.CommitMessage, req.CommitAuthor))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusCreated, map[string]any{
		"release_id": rel.ID, "number": rel.Number, "config": cfg,
		"upload_url": "/api/v1/ci/builds/" + rel.ID + "/artifact",
	})
}

func (s *Server) handleCIEvent(w http.ResponseWriter, r *http.Request) {
	rel, pr, err := s.ciRelease(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := s.verifyCI(r, rel, pr); err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Stage   string `json:"stage"`
		Level   string `json:"level"`
		Message string `json:"message"`
		Fatal   bool   `json:"fatal"`
	}
	if err := decodeJSON(w, r, &req, 64<<10); err != nil {
		respondError(w, r, err)
		return
	}
	if err := s.Pipeline.AppendCIEvent(r.Context(), rel.ID, req.Stage, req.Level, req.Message, req.Fatal); err != nil {
		respondError(w, r, err)
		return
	}
	respondNoContent(w)
}

func (s *Server) handleCILogs(w http.ResponseWriter, r *http.Request) {
	rel, pr, err := s.ciRelease(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := s.verifyCI(r, rel, pr); err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Lines []string `json:"lines"`
	}
	if err := decodeJSON(w, r, &req, 512<<10); err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := s.Pipeline.AppendLogs(r.Context(), rel.ID, req.Lines); err != nil {
		respondError(w, r, err)
		return
	}
	respondNoContent(w)
}

func (s *Server) handleCIArtifact(w http.ResponseWriter, r *http.Request) {
	rel, pr, err := s.ciRelease(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := s.verifyCI(r, rel, pr); err != nil {
		respondError(w, r, err)
		return
	}
	if r.ContentLength <= 0 {
		respondError(w, r, apperr.ErrBadRequest.Wrap(errors.New("Content-Length required")))
		return
	}
	max := s.Cfg.MaxArtifactMB * 1024 * 1024
	if r.ContentLength > max {
		respondError(w, r, apperr.ErrTooLarge)
		return
	}
	body := http.MaxBytesReader(w, r.Body, max)
	defer body.Close()
	updated, deploying, err := s.Pipeline.ReceiveArtifact(r.Context(), rel.ID, body, r.ContentLength,
		r.Header.Get("X-Artifact-Sha256"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	status := updated.Status
	if deploying {
		status = "deploying"
	}
	respondJSON(w, r, http.StatusAccepted, map[string]any{"release_id": updated.ID, "status": status})
}

// pipelineBuildInfo converts the CI request into pipeline input.
func pipelineBuildInfo(runID int64, attempt int, url, sha, ref, msg, author string) pipeline.BuildInfo {
	return pipeline.BuildInfo{RunID: runID, RunAttempt: attempt, RunURL: url, SHA: sha, Ref: ref,
		CommitMessage: msg, CommitAuthor: author}
}
