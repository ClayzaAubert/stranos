package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/detect"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/projects"
	"github.com/stranos/stranos/internal/store"
)

// EnvInput is one environment variable at creation.
type EnvInput struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Target string `json:"target"`
}

// CreateInput is the validated input for creating a project.
type CreateInput struct {
	UserID       string
	Installation *store.Installation
	Repo         github.Repo
	Token        string
	Name         string
	Slug         string
	Branch       string
	Framework    string
	BuildConfig  BuildConfig
	AutoPromote  bool
	Env          []EnvInput
}

// SupportedFramework reports whether a framework is allowed.
func SupportedFramework(f string) bool {
	switch f {
	case "nextjs", "nuxt", "static", "go":
		return true
	}
	return false
}

// Detect previews detection for a repository.
func (p *Pipeline) Detect(ctx context.Context, access *RepoAccess, branch, nodeOverride string) (detect.Detection, string, string, error) {
	owner, name, err := SplitRepo(access.Repo.FullName)
	if err != nil {
		return detect.Detection{}, "", "", err
	}
	if branch == "" {
		branch = access.Repo.DefaultBranch
	}
	if err := ValidateBranch(branch); err != nil {
		return detect.Detection{}, "", "", apperr.ErrValidation.Wrap(err)
	}
	files, err := p.GH.FetchDetectionFiles(ctx, access.Token, owner, name, branch)
	if err != nil {
		return detect.Detection{}, "", "", apperr.ErrGitHub.Wrap(err)
	}
	det, ok := detect.Detect(detect.Files(files), detect.Options{NodeVersionOverride: nodeOverride})
	if !ok {
		return detect.Detection{}, "", "", apperr.ErrFramework
	}
	return det, name, projects.Suggest(name), nil
}

// CreateProject provisions and registers a new project.
func (p *Pipeline) CreateProject(ctx context.Context, in CreateInput) (*store.Project, error) {
	owner, repoName, err := SplitRepo(in.Repo.FullName)
	if err != nil {
		return nil, apperr.ErrBadRequest.Wrap(err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = repoName
	}
	if len(name) > 100 || name == "" {
		return nil, apperr.ErrValidation.WithDetails(map[string]any{"field": "name"})
	}
	if existing, err := p.Store.GetProjectByRepoID(ctx, in.Repo.ID); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, apperr.ErrConflict.WithDetails(map[string]any{"field": "repo_id"})
	}
	n, err := p.Store.CountProjectsForUser(ctx, in.UserID)
	if err != nil {
		return nil, err
	}
	if n >= p.Cfg.MaxProjectsPerUser {
		return nil, apperr.ErrLimit
	}

	det, _, suggested, err := p.Detect(ctx, &RepoAccess{Installation: in.Installation, Repo: in.Repo, Token: in.Token}, in.Branch, in.BuildConfig.NodeVersion)
	if err != nil && in.Framework == "" {
		return nil, err
	}
	if in.Framework == "" {
		in.Framework = det.Framework
	}
	if !SupportedFramework(in.Framework) {
		return nil, apperr.ErrFramework
	}
	runtimeKind := projects.RuntimeForFramework(in.Framework)

	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = suggested
	}
	for attempt := 0; ; attempt++ {
		reason, err := projects.ValidateSlug(ctx, p.Store, slug, p.Cfg.ReservedExtra)
		if err != nil {
			return nil, err
		}
		switch reason {
		case projects.ReasonOK:
		case projects.ReasonTaken, projects.ReasonReserved:
			if in.Slug != "" || attempt > 4 {
				if reason == projects.ReasonReserved {
					return nil, apperr.ErrSlugReserved.WithDetails(map[string]any{"field": "slug"})
				}
				return nil, apperr.ErrSlugTaken.WithDetails(map[string]any{"field": "slug"})
			}
			slug = projects.WithSuffix(projects.Suggest(repoName))
			continue
		default:
			return nil, apperr.ErrValidation.WithDetails(map[string]any{"field": "slug"})
		}
		break
	}

	branch := in.Branch
	if branch == "" {
		branch = in.Repo.DefaultBranch
	}
	if err := ValidateBranch(branch); err != nil {
		return nil, apperr.ErrValidation.WithDetails(map[string]any{"field": "production_branch"})
	}
	exists, err := p.GH.BranchExists(ctx, in.Token, owner, repoName, branch)
	if err != nil {
		return nil, apperr.ErrGitHub.Wrap(err)
	}
	if !exists {
		return nil, apperr.ErrValidation.WithDetails(map[string]any{"field": "production_branch"})
	}

	bc := in.BuildConfig
	if det.Framework == in.Framework {
		if bc.InstallCommand == "" {
			bc.InstallCommand = det.InstallCommand
		}
		if bc.BuildCommand == "" {
			bc.BuildCommand = det.BuildCommand
		}
		if bc.OutputDir == "" {
			bc.OutputDir = det.OutputDir
		}
		if bc.PackageManager == "" {
			bc.PackageManager = det.PackageManager
		}
		if bc.NodeVersion == "" {
			bc.NodeVersion = det.NodeVersion
		}
	}
	if bc.NodeVersion == "" && runtimeKind == "node" {
		bc.NodeVersion = "22"
	}
	if bc.PackageManager == "" && runtimeKind == "node" {
		bc.PackageManager = "npm"
	}
	if bc.MemoryMB <= 0 {
		bc.MemoryMB = p.Cfg.DefaultMemoryMB
	}
	if bc.CPUPercent <= 0 {
		bc.CPUPercent = p.Cfg.DefaultCPUPercent
	}
	cfgJSON, err := json.Marshal(bc)
	if err != nil {
		return nil, err
	}

	var port *int
	if runtimeKind != "static" {
		pn, err := projects.AllocatePort(ctx, p.Store, p.Cfg.PortRangeStart, p.Cfg.PortRangeEnd)
		if err != nil {
			return nil, apperr.ErrUnavailable.Wrap(err)
		}
		port = &pn
	}

	now := time.Now().UTC()
	pr := &store.Project{
		ID: crypto.NewULID(now), OwnerUserID: in.UserID, InstallationID: in.Installation.ID,
		Name: name, Slug: slug, RepoID: in.Repo.ID, RepoFullName: in.Repo.FullName, RepoPrivate: in.Repo.Private,
		DefaultBranch: in.Repo.DefaultBranch, ProductionBranch: branch,
		Framework: in.Framework, RuntimeKind: runtimeKind, BuildConfig: cfgJSON, Port: port,
		AutoPromote: in.AutoPromote, Status: "provisioning",
	}
	if err := p.Store.CreateProject(ctx, pr); err != nil {
		if store.IsDuplicate(err) {
			return nil, apperr.ErrConflict.WithDetails(map[string]any{"field": "slug"})
		}
		return nil, err
	}
	fail := func(err error) (*store.Project, error) {
		_ = p.Store.SetProjectStatus(ctx, pr.ID, "error")
		return pr, err
	}
	if err := p.Store.EnsureDomain(ctx, pr.ID, pr.Slug+"."+p.Cfg.AppsDomain); err != nil {
		return fail(err)
	}
	if err := p.Agent.Provision(ctx, pr.ID, agentProvision(pr)); err != nil {
		return fail(apperr.ErrUnavailable.Wrap(err))
	}
	if err := p.SetEnv(ctx, pr, in.Env, "runtime"); err != nil {
		return fail(err)
	}
	if err := p.pushEnv(ctx, pr); err != nil {
		return fail(err)
	}

	enabled, err := p.GH.ActionsEnabled(ctx, in.Token, owner, repoName)
	if err != nil {
		p.Log.Warn("actions permission check failed", "err", err)
	}
	if err == nil && !enabled {
		return fail(apperr.ErrBadRequest.Wrap(errors.New("GitHub Actions is disabled for this repository")))
	}

	pending, err := p.commitWorkflow(ctx, pr, in.Token)
	if err != nil {
		return fail(err)
	}
	if pending {
		_ = p.Store.SetProjectStatus(ctx, pr.ID, "pending_merge")
	} else {
		_ = p.Store.SetProjectStatus(ctx, pr.ID, "active")
	}
	pr, _ = p.Store.GetProject(ctx, pr.ID)
	p.publishProject(pr)
	return pr, nil
}

func agentProvision(pr *store.Project) agentclient.ProvisionRequest {
	port := 0
	if pr.Port != nil {
		port = *pr.Port
	}
	var bc BuildConfig
	_ = json.Unmarshal(pr.BuildConfig, &bc)
	return agentclient.ProvisionRequest{
		Slug: pr.Slug, RuntimeKind: pr.RuntimeKind, Port: port,
		Limits: limitsOf(bc),
	}
}

func limitsOf(bc BuildConfig) agentclient.Limits {
	return agentclient.Limits{MemoryMB: bc.MemoryMB, CPUPercent: bc.CPUPercent}
}

func (p *Pipeline) commitWorkflow(ctx context.Context, pr *store.Project, token string) (pending bool, err error) {
	owner, name, err := SplitRepo(pr.RepoFullName)
	if err != nil {
		return false, err
	}
	var bc BuildConfig
	_ = json.Unmarshal(pr.BuildConfig, &bc)
	content := RenderWorkflow(WorkflowParams{
		ProjectID: pr.ID, Branch: pr.ProductionBranch, Framework: pr.Framework,
		NodeVersion: bc.NodeVersion, PackageManager: bc.PackageManager,
		APIURL: "https://" + p.Cfg.DashboardDomain, WorkflowRepo: p.Cfg.WorkflowRepo,
		WorkflowFile: p.Cfg.WorkflowFile, WorkflowVersion: p.Cfg.WorkflowVersion,
		TargetArch:     p.Cfg.TargetArch,
		InstallCommand: bc.InstallCommand, BuildCommand: bc.BuildCommand, OutputDir: bc.OutputDir,
	})
	const wfPath = ".github/workflows/stranos.yml"
	_, existingSHA, err := p.GH.Content(ctx, token, owner, name, wfPath, pr.ProductionBranch)
	if err != nil && !github.IsNotFound(err) {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	newSHA, err := p.GH.PutFile(ctx, token, owner, name, pr.ProductionBranch,
		wfPath, "chore: add Stranos deploy workflow", content, existingSHA)
	if err == nil {
		_ = p.Store.SetProjectWorkflowSHA(ctx, pr.ID, newSHA)
		pr.WorkflowSHA = &newSHA
		return false, nil
	}
	if !github.IsConflict(err) {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	// Protected branch: open a PR from a setup branch.
	baseSHA, err := p.GH.BranchSHA(ctx, token, owner, name, pr.ProductionBranch)
	if err != nil {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	branch := "stranos/setup-" + strings.ToLower(pr.ID[:6])
	if err := p.GH.CreateBranch(ctx, token, owner, name, branch, baseSHA); err != nil && !github.IsConflict(err) {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	if _, err := p.GH.PutFile(ctx, token, owner, name, branch, wfPath,
		"chore: add Stranos deploy workflow", content, ""); err != nil {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	if _, _, err := p.GH.CreatePR(ctx, token, owner, name, "Add Stranos deploy workflow", branch,
		pr.ProductionBranch, "This workflow deploys the repository with Stranos. Merge to activate deployments."); err != nil && !github.IsConflict(err) {
		return false, apperr.ErrGitHub.Wrap(err)
	}
	return true, nil
}

func (p *Pipeline) publishProject(pr *store.Project) {
	if pr == nil {
		return
	}
	p.publish(events.Event{Name: "project.updated", ProjectID: pr.ID,
		Data: map[string]any{"id": pr.ID, "slug": pr.Slug, "status": pr.Status}})
}

// RewriteWorkflow refreshes the managed workflow file after settings change.
func (p *Pipeline) RewriteWorkflow(ctx context.Context, projectID string) error {
	pr, err := p.Store.GetProject(ctx, projectID)
	if err != nil || pr == nil {
		return apperr.ErrNotFound
	}
	inst, err := p.Store.GetInstallationByID(ctx, pr.InstallationID)
	if err != nil || inst == nil {
		return apperr.ErrNotFound
	}
	token, err := p.GH.InstallationToken(ctx, inst.GitHubInstallationID)
	if err != nil {
		return apperr.ErrGitHub.Wrap(err)
	}
	_, err = p.commitWorkflow(ctx, pr, token)
	return err
}

// DeleteProject tears down runtime and database state, then removes the workflow best effort.
func (p *Pipeline) DeleteProject(ctx context.Context, userID, projectID string) error {
	pr, err := p.Store.GetProjectForUser(ctx, projectID, userID)
	if err != nil {
		return err
	}
	if pr == nil {
		return apperr.ErrNotFound
	}
	_ = p.Store.SetProjectStatus(ctx, pr.ID, "deleting")
	if err := p.Agent.DeleteProject(ctx, pr.ID); err != nil {
		return apperr.ErrUnavailable.Wrap(err)
	}
	_ = p.Store.DeleteDomains(ctx, pr.ID)
	if err := p.Store.DeleteProject(ctx, pr.ID); err != nil {
		return err
	}
	p.publish(events.Event{Name: "project.updated", ProjectID: pr.ID, Data: map[string]any{"id": pr.ID, "deleted": true}})
	return nil
}

// Pause stops a project's service.
func (p *Pipeline) Pause(ctx context.Context, userID, projectID string) error {
	return p.setPaused(ctx, userID, projectID, true)
}

// Resume starts a project's service.
func (p *Pipeline) Resume(ctx context.Context, userID, projectID string) error {
	return p.setPaused(ctx, userID, projectID, false)
}

func (p *Pipeline) setPaused(ctx context.Context, userID, projectID string, paused bool) error {
	pr, err := p.Store.GetProjectForUser(ctx, projectID, userID)
	if err != nil || pr == nil {
		return apperr.ErrNotFound
	}
	var op func(context.Context, string) error
	if paused {
		op = p.Agent.Stop
	} else {
		op = p.Agent.Start
	}
	if err := op(ctx, pr.ID); err != nil {
		return apperr.ErrUnavailable.Wrap(err)
	}
	status := "active"
	if paused {
		status = "paused"
	}
	if err := p.Store.SetProjectStatus(ctx, pr.ID, status); err != nil {
		return err
	}
	pr.Status = status
	p.publishProject(pr)
	return nil
}

// Redeploy triggers a workflow_dispatch run.
func (p *Pipeline) Redeploy(ctx context.Context, userID, projectID string) error {
	pr, err := p.Store.GetProjectForUser(ctx, projectID, userID)
	if err != nil || pr == nil {
		return apperr.ErrNotFound
	}
	inst, err := p.Store.GetInstallationByID(ctx, pr.InstallationID)
	if err != nil || inst == nil {
		return apperr.ErrNotFound
	}
	token, err := p.GH.InstallationToken(ctx, inst.GitHubInstallationID)
	if err != nil {
		return apperr.ErrGitHub.Wrap(err)
	}
	owner, name, err := SplitRepo(pr.RepoFullName)
	if err != nil {
		return err
	}
	if err := p.GH.Dispatch(ctx, token, owner, name, "stranos.yml", pr.ProductionBranch); err != nil {
		return apperr.ErrGitHub.Wrap(err)
	}
	return nil
}
