package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/archive"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/releases"
	"github.com/stranos/stranos/internal/store"
)

// DeployNow installs (optionally) and activates a release, updating all state.
func (p *Pipeline) DeployNow(ctx context.Context, projectID, releaseID string, install bool) error {
	unlock, err := p.projectLock(ctx, projectID)
	if err != nil {
		return apperr.ErrConflict.Wrap(err)
	}
	defer unlock()

	pr, err := p.loadProject(ctx, projectID)
	if err != nil {
		return err
	}
	rel, err := p.Store.GetRelease(ctx, releaseID)
	if err != nil || rel == nil || rel.ProjectID != projectID {
		return apperr.ErrNotFound
	}
	from := rel.Status
	switch {
	case from == releases.Ready:
	case from == releases.Failed && rel.FailureStage != nil && *rel.FailureStage == releases.StageDeploy:
	default:
		return apperr.ErrNotDeployable.Wrap(fmt.Errorf("status %s", from))
	}
	if len(rel.Manifest) == 0 {
		return apperr.ErrArtifact.Wrap(errors.New("manifest missing"))
	}
	var manifest archive.Manifest
	if err := json.Unmarshal(rel.Manifest, &manifest); err != nil {
		return apperr.ErrArtifact.Wrap(err)
	}
	if err := releases.Transition(ctx, p.Store, rel.ID, from, releases.Deploying, store.ReleaseTransitionOptions{}); err != nil {
		return apperr.ErrNotDeployable.Wrap(err)
	}
	rel, _ = p.Store.GetRelease(ctx, rel.ID)
	p.event(ctx, rel, releases.StageDeploy, "info", fmt.Sprintf("Deploying release #%d", rel.Number))
	p.publishRelease(rel)

	fail := func(reason string) error {
		_ = releases.MarkFailed(ctx, p.Store, rel.ID, releases.StageDeploy, reason)
		rel, _ = p.Store.GetRelease(ctx, rel.ID)
		p.event(ctx, rel, releases.StageDeploy, "error", reason)
		p.publishRelease(rel)
		return apperr.ErrUnavailable.Wrap(errors.New(reason))
	}

	if manifest.Runtime.Kind == "node" && manifest.Runtime.Node != "" {
		if err := p.Agent.EnsureNode(ctx, manifest.Runtime.Node); err != nil {
			return fail("node runtime unavailable: " + err.Error())
		}
	}
	if install {
		staging := filepath.Join(p.Cfg.StagingDir, rel.ID)
		if fi, err := os.Stat(staging); err == nil && fi.IsDir() {
			if err := p.Agent.InstallRelease(ctx, pr.ID, rel.ID, staging); err != nil {
				return fail("install release: " + err.Error())
			}
			_ = os.RemoveAll(staging)
		} else {
			// Promote can target a release that was already installed by an
			// earlier deploy. Only reject when the agent does not have it.
			st, err := p.Agent.Status(ctx, pr.ID)
			if err != nil || st == nil || st.ReleaseID != rel.ID {
				return fail("staging tree missing")
			}
		}
	}
	if err := p.pushEnv(ctx, pr); err != nil {
		return fail("write env: " + err.Error())
	}
	resp, err := p.Agent.Activate(ctx, pr.ID, agentclient.ActivateRequest{
		ReleaseID: rel.ID, Manifest: manifest, Health: HealthOf(manifest),
	})
	if err != nil {
		return fail("activate: " + err.Error())
	}
	if resp == nil || !resp.OK {
		reason := "health check failed"
		if resp != nil && resp.Reason != "" {
			reason = resp.Reason
		}
		return fail(reason)
	}
	now := time.Now().UTC()
	if err := releases.MarkActive(ctx, p.Store, rel.ID, now); err != nil {
		return err
	}
	if err := p.Store.SetActiveRelease(ctx, pr.ID, rel.ID, now); err != nil {
		return err
	}
	if err := p.Store.SetProjectStatus(ctx, pr.ID, "active"); err != nil {
		return err
	}
	rel, _ = p.Store.GetRelease(ctx, rel.ID)
	pr, _ = p.Store.GetProject(ctx, pr.ID)
	p.event(ctx, rel, releases.StageDeploy, "info", "Release is live")
	p.publishRelease(rel)
	p.publishProject(pr)
	p.retain(ctx, pr.ID)
	return nil
}

// Promote validates and queues a promotion or rollback.
func (p *Pipeline) Promote(ctx context.Context, userID, projectID, releaseID string) (*store.Release, error) {
	pr, err := p.Store.GetProjectForUser(ctx, projectID, userID)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, apperr.ErrNotFound
	}
	rel, err := p.Store.GetRelease(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	if rel == nil || rel.ProjectID != projectID {
		return nil, apperr.ErrNotFound
	}
	if err := releases.Promotable(rel, pr.ActiveReleaseID); err != nil {
		return nil, apperr.ErrNotDeployable.Wrap(err)
	}
	projectID, rid := pr.ID, rel.ID
	p.Enqueue(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := p.DeployNow(ctx, projectID, rid, true); err != nil {
			p.Log.Error("promote failed", "project_id", projectID, "release_id", rid, "err", err)
		}
	})
	out := *rel
	out.Status = releases.Deploying
	return &out, nil
}

// Cancel cancels a queued or building release and its GitHub run.
func (p *Pipeline) Cancel(ctx context.Context, userID, releaseID string) error {
	rel, err := p.Store.GetReleaseForUser(ctx, releaseID, userID)
	if err != nil {
		return err
	}
	if rel == nil {
		return apperr.ErrNotFound
	}
	if rel.Status != releases.Queued && rel.Status != releases.Building {
		return apperr.ErrConflict.Wrap(errors.New("release is not cancelable"))
	}
	pr, err := p.Store.GetProject(ctx, rel.ProjectID)
	if err != nil || pr == nil {
		return apperr.ErrNotFound
	}
	if inst, err := p.Store.GetInstallationByID(ctx, pr.InstallationID); err == nil && inst != nil {
		if token, err := p.GH.InstallationToken(ctx, inst.GitHubInstallationID); err == nil {
			if owner, name, err := SplitRepo(pr.RepoFullName); err == nil {
				_ = p.GH.CancelRun(ctx, token, owner, name, rel.GHRunID)
			}
		}
	}
	from := rel.Status
	if err := releases.Transition(ctx, p.Store, rel.ID, from, releases.Canceled, store.ReleaseTransitionOptions{}); err != nil {
		return apperr.ErrConflict.Wrap(err)
	}
	rel, _ = p.Store.GetRelease(ctx, rel.ID)
	p.event(ctx, rel, "system", "info", "Release canceled")
	p.publishRelease(rel)
	return nil
}

func (p *Pipeline) retain(ctx context.Context, projectID string) {
	rels, err := p.Store.ListUnpurgedReleases(ctx, projectID)
	if err != nil {
		return
	}
	pr, _ := p.Store.GetProject(ctx, projectID)
	if pr == nil {
		return
	}
	keep := p.Cfg.ReleasesToKeep
	if keep <= 0 {
		keep = 5
	}
	for i, rel := range rels {
		if i < keep {
			continue
		}
		if pr.ActiveReleaseID != nil && *pr.ActiveReleaseID == rel.ID {
			continue
		}
		switch rel.Status {
		case releases.Ready, releases.Failed, releases.Canceled:
		default:
			continue
		}
		if err := p.Agent.DeleteRelease(ctx, projectID, rel.ID); err != nil {
			p.Log.Warn("delete release", "release_id", rel.ID, "err", err)
			continue
		}
		_ = p.Store.MarkPurged(ctx, rel.ID)
		_ = os.Remove(filepath.Join(p.Cfg.BuildLogDir, rel.ID+".log"))
		_ = os.Remove(filepath.Join(p.Cfg.BuildLogDir, rel.ID+".log.gz"))
	}
}

// Reconcile compares DB and agent state at startup.
func (p *Pipeline) Reconcile(ctx context.Context) {
	cutoff := time.Now().UTC().Add(-10 * time.Minute)
	stale, err := p.Store.StaleDeploying(ctx, cutoff)
	if err != nil {
		p.Log.Warn("reconcile: list stale", "err", err)
		return
	}
	for _, rel := range stale {
		st, err := p.Agent.Status(ctx, rel.ProjectID)
		if err == nil && st != nil && st.ReleaseID == rel.ID && st.ActiveState == "active" {
			now := time.Now().UTC()
			_ = releases.MarkActive(ctx, p.Store, rel.ID, now)
			_ = p.Store.SetActiveRelease(ctx, rel.ProjectID, rel.ID, now)
			continue
		}
		_ = releases.MarkFailed(ctx, p.Store, rel.ID, releases.StageDeploy, "reconciled: deploy did not finish")
	}
	if p.Cfg.Reconcile == "off" {
		return
	}
	prs, err := p.Store.ListActiveProjects(ctx)
	if err != nil {
		return
	}
	for _, pr := range prs {
		st, err := p.Agent.Status(ctx, pr.ID)
		if err != nil || st == nil {
			continue
		}
		if pr.ActiveReleaseID != nil && st.ReleaseID != *pr.ActiveReleaseID && pr.Status == "active" {
			p.Log.Warn("reconcile: current symlink differs from active release",
				"project_id", pr.ID, "db", *pr.ActiveReleaseID, "agent", st.ReleaseID)
		}
	}
}

// PauseAgentEvents is unused; kept for interface symmetry.
var _ = events.Event{}
