package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/pipeline"
	"github.com/stranos/stranos/internal/releases"
	"github.com/stranos/stranos/internal/store"
)

type workflowRunPayload struct {
	Action     string `json:"action"`
	Repository struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repository"`
	WorkflowRun struct {
		ID         int64  `json:"id"`
		RunAttempt int    `json:"run_attempt"`
		Name       string `json:"name"`
		Path       string `json:"path"`
		HeadSHA    string `json:"head_sha"`
		HeadBranch string `json:"head_branch"`
		Event      string `json:"event"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		HTMLURL    string `json:"html_url"`
		HeadCommit *struct {
			Message string `json:"message"`
			Author  struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"head_commit"`
	} `json:"workflow_run"`
}

type installationPayload struct {
	Action       string `json:"action"`
	Installation struct {
		ID      int64 `json:"id"`
		Account struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"account"`
		RepositorySelection string `json:"repository_selection"`
	} `json:"installation"`
	RepositoriesAdded []struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repositories_added"`
	RepositoriesRemoved []struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repositories_removed"`
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.GitHubWebhookSecret == "" {
		respondError(w, r, apperr.ErrUnavailable.Wrap(errors.New("webhook secret not configured")))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20+1))
	if err != nil {
		respondError(w, r, apperr.ErrBadRequest.Wrap(err))
		return
	}
	if len(body) > 5<<20 {
		respondError(w, r, apperr.ErrTooLarge)
		return
	}
	if !github.VerifyWebhook(s.Cfg.GitHubWebhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		respondError(w, r, apperr.ErrForbidden.Wrap(errors.New("bad signature")))
		return
	}
	event := r.Header.Get("X-GitHub-Event")
	delivery := r.Header.Get("X-GitHub-Delivery")
	if event == "" || delivery == "" {
		respondError(w, r, apperr.ErrBadRequest.Wrap(errors.New("missing event headers")))
		return
	}
	fresh, err := s.Store.InsertDelivery(r.Context(), delivery, event)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if !fresh {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		defer func() {
			_ = s.Store.MarkDeliveryProcessed(ctx, delivery)
		}()
		if err := s.processWebhook(ctx, event, body); err != nil {
			s.Log.Warn("webhook processing failed", "event", event, "delivery", delivery, "err", err)
		}
	}()
}

func (s *Server) processWebhook(ctx context.Context, event string, body []byte) error {
	switch event {
	case "ping":
		return nil
	case "workflow_run":
		return s.webhookWorkflowRun(ctx, body)
	case "installation":
		return s.webhookInstallation(ctx, body)
	case "installation_repositories":
		return s.webhookInstallationRepos(ctx, body)
	default:
		return nil
	}
}

func (s *Server) webhookWorkflowRun(ctx context.Context, body []byte) error {
	var p workflowRunPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return err
	}
	if p.WorkflowRun.Name != "Stranos" || p.WorkflowRun.Path != ".github/workflows/stranos.yml" {
		return nil
	}
	pr, err := s.Store.GetProjectByRepoID(ctx, p.Repository.ID)
	if err != nil || pr == nil {
		return err
	}
	if p.WorkflowRun.HeadBranch != "" && p.WorkflowRun.HeadBranch != pr.ProductionBranch {
		return nil
	}
	switch p.Action {
	case "requested", "in_progress":
		msg, author := "", ""
		if p.WorkflowRun.HeadCommit != nil {
			msg = p.WorkflowRun.HeadCommit.Message
			author = p.WorkflowRun.HeadCommit.Author.Name
		}
		rel, _, err := s.Pipeline.RegisterBuild(ctx, pr, pipeline.BuildInfo{
			RunID: p.WorkflowRun.ID, RunAttempt: p.WorkflowRun.RunAttempt,
			RunURL: p.WorkflowRun.HTMLURL, SHA: p.WorkflowRun.HeadSHA,
			Ref: "refs/heads/" + p.WorkflowRun.HeadBranch, CommitMessage: msg, CommitAuthor: author,
		})
		if err != nil {
			return nil
		}
		_ = rel
	case "completed":
		rel, err := s.Store.GetReleaseByRun(ctx, pr.ID, p.WorkflowRun.ID, p.WorkflowRun.RunAttempt)
		if err != nil || rel == nil {
			return err
		}
		if isFinal(rel.Status) || rel.Status == releases.Deploying {
			return nil
		}
		reason := "GitHub Actions run " + p.WorkflowRun.Conclusion
		switch p.WorkflowRun.Conclusion {
		case "failure", "timed_out", "startup_failure":
			_ = releases.MarkFailed(ctx, s.Store, rel.ID, releases.StageBuild, reason)
		case "cancelled":
			if releases.CanTransition(rel.Status, releases.Canceled) {
				_ = releases.Transition(ctx, s.Store, rel.ID, rel.Status, releases.Canceled, store.ReleaseTransitionOptions{})
			} else {
				_ = releases.MarkFailed(ctx, s.Store, rel.ID, releases.StageBuild, "build was cancelled")
			}
		}
	}
	return nil
}

func (s *Server) webhookInstallation(ctx context.Context, body []byte) error {
	var p installationPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return err
	}
	ghID := p.Installation.ID
	switch p.Action {
	case "created", "new_permissions_accepted":
		inst := &store.Installation{
			ID: crypto.NewULID(time.Now().UTC()), GitHubInstallationID: ghID,
			AccountID: p.Installation.Account.ID, AccountLogin: p.Installation.Account.Login,
			AccountType: p.Installation.Account.Type, RepositorySelection: p.Installation.RepositorySelection,
		}
		_, err := s.Store.UpsertInstallation(ctx, inst)
		return err
	case "deleted":
		stored, err := s.Store.GetInstallationByGHID(ctx, ghID)
		if err != nil || stored == nil {
			return err
		}
		now := time.Now().UTC()
		_ = s.Store.SetInstallationSuspended(ctx, ghID, &now)
		return s.Store.SetProjectsStatusByInstallation(ctx, stored.ID, "error")
	case "suspend":
		now := time.Now().UTC()
		return s.Store.SetInstallationSuspended(ctx, ghID, &now)
	case "unsuspend":
		return s.Store.SetInstallationSuspended(ctx, ghID, nil)
	}
	return nil
}

func (s *Server) webhookInstallationRepos(ctx context.Context, body []byte) error {
	var p installationPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return err
	}
	for _, repo := range p.RepositoriesRemoved {
		if err := s.Store.SetProjectStatusByRepoID(ctx, repo.ID, "error"); err != nil {
			return err
		}
	}
	for _, repo := range p.RepositoriesAdded {
		pr, err := s.Store.GetProjectByRepoID(ctx, repo.ID)
		if err != nil || pr == nil {
			continue
		}
		if pr.Status == "error" {
			_ = s.Store.SetProjectStatus(ctx, pr.ID, "active")
		}
	}
	return nil
}
