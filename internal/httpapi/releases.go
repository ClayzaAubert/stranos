package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/store"
)

func releaseDTO(rel *store.Release, activeID *string) map[string]any {
	var size, sha any
	if rel.ArtifactSize != nil {
		size = *rel.ArtifactSize
	}
	if rel.ArtifactSHA256 != nil {
		sha = *rel.ArtifactSHA256
	}
	durations := map[string]any{"build_s": nil, "upload_s": nil, "deploy_s": nil}
	if rel.StartedAt != nil && rel.FinishedAt != nil {
		s := int64(rel.FinishedAt.Sub(*rel.StartedAt).Seconds())
		if s < 0 {
			s = 0
		}
		durations["build_s"] = s
	}
	if rel.FinishedAt != nil && rel.ActivatedAt != nil {
		s := int64(rel.ActivatedAt.Sub(*rel.FinishedAt).Seconds())
		if s < 0 {
			s = 0
		}
		durations["deploy_s"] = s
	}
	live := activeID != nil && *activeID == rel.ID
	return map[string]any{
		"id": rel.ID, "project_id": rel.ProjectID, "number": rel.Number, "status": rel.Status,
		"is_live": live, "is_staged": rel.Status == "ready" && !live,
		"failure_stage": strPtr(rel.FailureStage), "failure_reason": strPtr(rel.FailureReason),
		"commit":     map[string]any{"sha": rel.CommitSHA, "message": strPtr(rel.CommitMessage), "author": strPtr(rel.CommitAuthor)},
		"ref":        rel.Ref,
		"run":        map[string]any{"id": rel.GHRunID, "attempt": rel.GHRunAttempt, "url": strPtr(rel.GHRunURL)},
		"artifact":   map[string]any{"size": size, "sha256": sha},
		"purged":     rel.PurgedAt != nil,
		"created_at": ts(rel.CreatedAt), "started_at": tsPtr(rel.StartedAt), "finished_at": tsPtr(rel.FinishedAt),
		"activated_at": tsPtr(rel.ActivatedAt), "durations": durations,
	}
}

func (s *Server) loadReleaseForUser(r *http.Request, rid string) (*store.Release, *store.Project, error) {
	sw, err := requireUser(r)
	if err != nil {
		return nil, nil, err
	}
	rel, err := s.Store.GetReleaseForUser(r.Context(), rid, sw.User.ID)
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

func (s *Server) handleListReleases(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	limit, _ := pagination(r)
	before := 0
	if c := r.URL.Query().Get("cursor"); c != "" {
		before, _ = strconv.Atoi(c)
	}
	status := r.URL.Query().Get("status")
	rows, err := s.Store.ListReleases(r.Context(), pr.ID, status, before, limit+1)
	if err != nil {
		respondError(w, r, err)
		return
	}
	var next any
	if len(rows) > limit {
		next = rows[limit-1].Number
		rows = rows[:limit]
	}
	data := make([]map[string]any, 0, len(rows))
	for _, rel := range rows {
		data = append(data, releaseDTO(rel, pr.ActiveReleaseID))
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": data, "next_cursor": next})
}

func (s *Server) handleGetRelease(w http.ResponseWriter, r *http.Request) {
	rel, pr, err := s.loadReleaseForUser(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusOK, releaseDTO(rel, pr.ActiveReleaseID))
}

func (s *Server) handleReleaseEvents(w http.ResponseWriter, r *http.Request) {
	rel, _, err := s.loadReleaseForUser(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	events, err := s.Store.ListEvents(r.Context(), rel.ID, after, 500)
	if err != nil {
		respondError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(events))
	for _, e := range events {
		out = append(out, map[string]any{
			"id": e.ID, "stage": e.Stage, "level": e.Level, "message": e.Message, "created_at": ts(e.CreatedAt),
		})
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": out})
}

func (s *Server) handleReleaseLogs(w http.ResponseWriter, r *http.Request) {
	rel, _, err := s.loadReleaseForUser(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	data, err := s.Pipeline.ReadLogs(r.Context(), rel.ID, offset)
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Log-Offset", strconv.FormatInt(offset+int64(len(data)), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handlePromote(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	rid := pathID(r, "rid")
	sw, _ := requireUser(r)
	rel, err := s.Pipeline.Promote(r.Context(), sw.User.ID, pr.ID, rid)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusAccepted, map[string]any{"release_id": rel.ID, "status": "deploying"})
}

func (s *Server) handleCancelRelease(w http.ResponseWriter, r *http.Request) {
	rel, _, err := s.loadReleaseForUser(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	sw, _ := requireUser(r)
	if err := s.Pipeline.Cancel(r.Context(), sw.User.ID, rel.ID); err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusAccepted, map[string]any{"release_id": rel.ID, "status": "canceled"})
}

// env handlers

func (s *Server) handleListEnv(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	target := r.URL.Query().Get("target")
	rows, err := s.Pipeline.ListEnv(r.Context(), pr, target)
	if err != nil {
		respondError(w, r, err)
		return
	}
	data := make([]map[string]any, 0, len(rows))
	for _, v := range rows {
		data = append(data, map[string]any{
			"key": v.Key, "target": v.Target, "updated_at": ts(v.UpdatedAt), "value_preview": v.Preview,
		})
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"data": data})
}

func (s *Server) handlePutEnv(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Set []struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Target string `json:"target"`
		} `json:"set"`
		Delete []string `json:"delete"`
	}
	if err := decodeJSON(w, r, &req, 1<<20); err != nil {
		respondError(w, r, err)
		return
	}
	vars := make([]pipeline.EnvInput, 0, len(req.Set))
	for _, v := range req.Set {
		vars = append(vars, pipeline.EnvInput{Key: v.Key, Value: v.Value, Target: v.Target})
	}
	apply := r.URL.Query().Get("apply") == "true"
	if err := s.Pipeline.UpdateEnv(r.Context(), pr, vars, req.Delete, "runtime", apply); err != nil {
		respondError(w, r, err)
		return
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"requires_restart": !apply})
}

func (s *Server) handleRevealEnv(w http.ResponseWriter, r *http.Request) {
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req struct {
		Key    string `json:"key"`
		Target string `json:"target"`
	}
	if err := decodeJSON(w, r, &req, 4096); err != nil {
		respondError(w, r, err)
		return
	}
	if req.Key == "" {
		respondError(w, r, apperr.ErrValidation.WithDetails(map[string]any{"field": "key"}))
		return
	}
	value, err := s.Pipeline.RevealEnv(r.Context(), pr, req.Key, req.Target)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if sw := sessionFrom(r.Context()); sw != nil {
		meta, _ := json.Marshal(map[string]string{"key": req.Key, "target": req.Target})
		uid, pid := sw.User.ID, pr.ID
		_ = s.Store.InsertAudit(r.Context(), &uid, &pid, "env.reveal", s.remoteIP(r), meta)
	}
	respondJSON(w, r, http.StatusOK, map[string]any{"value": value})
}

var _ = time.Second
