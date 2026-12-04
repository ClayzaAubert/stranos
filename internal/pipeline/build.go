package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/releases"
	"github.com/stranos/stranos/internal/store"
)

// BuildInfo is reported by CI when registering a build.
type BuildInfo struct {
	RunID         int64
	RunAttempt    int
	RunURL        string
	SHA           string
	Ref           string
	CommitMessage string
	CommitAuthor  string
}

// ReleaseConfig tells the workflow what to build.
type ReleaseConfig struct {
	Framework   string `json:"framework"`
	NodeVersion string `json:"node_version"`
	TargetArch  string `json:"target_arch"`
}

// RegisterBuild creates or refreshes a release for a CI run.
func (p *Pipeline) RegisterBuild(ctx context.Context, pr *store.Project, in BuildInfo) (*store.Release, ReleaseConfig, error) {
	if in.Ref != "refs/heads/"+pr.ProductionBranch {
		return nil, ReleaseConfig{}, apperr.ErrForbidden.Wrap(fmt.Errorf("ref is not the production branch"))
	}
	if len(in.SHA) != 40 {
		return nil, ReleaseConfig{}, apperr.ErrBadRequest
	}
	var bc BuildConfig
	_ = json.Unmarshal(pr.BuildConfig, &bc)
	out := ReleaseConfig{Framework: pr.Framework, NodeVersion: bc.NodeVersion, TargetArch: p.Cfg.TargetArch}

	rel, err := p.Store.GetReleaseByRun(ctx, pr.ID, in.RunID, in.RunAttempt)
	if err != nil {
		return nil, out, err
	}
	if rel == nil {
		rel = &store.Release{
			ID: crypto.NewULID(time.Now().UTC()), ProjectID: pr.ID, GHRunID: in.RunID, GHRunAttempt: in.RunAttempt,
			CommitSHA: in.SHA, Ref: in.Ref, Status: releases.Queued,
		}
		if in.RunURL != "" {
			rel.GHRunURL = &in.RunURL
		}
		if in.CommitMessage != "" {
			rel.CommitMessage = &in.CommitMessage
		}
		if in.CommitAuthor != "" {
			rel.CommitAuthor = &in.CommitAuthor
		}
		if err := p.Store.CreateRelease(ctx, rel); err != nil {
			if err != store.ErrReleaseExists {
				return nil, out, err
			}
			rel, err = p.Store.GetReleaseByRun(ctx, pr.ID, in.RunID, in.RunAttempt)
			if err != nil || rel == nil {
				return nil, out, err
			}
		}
	}
	if err := p.Store.UpdateReleaseCI(ctx, rel.ID, rel); err != nil {
		return nil, out, err
	}
	rel, err = p.Store.GetRelease(ctx, rel.ID)
	if err != nil {
		return nil, out, err
	}
	p.event(ctx, rel, releases.StageBuild, "info", "Build registered")
	p.publishRelease(rel)
	return rel, out, nil
}

// AppendCIEvent records a CI event and handles fatal events.
func (p *Pipeline) AppendCIEvent(ctx context.Context, releaseID, stage, level, message string, fatal bool) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	rel, _, err := p.projectRelease(ctx, releaseID)
	if err != nil {
		return err
	}
	switch stage {
	case releases.StageBuild, releases.StageUpload, releases.StageValidate, "system":
	default:
		return apperr.ErrBadRequest
	}
	if level != "info" && level != "warn" && level != "error" {
		level = "info"
	}
	p.event(ctx, rel, stage, level, message)
	if fatal {
		if err := releases.MarkFailed(ctx, p.Store, rel.ID, stage, message); err != nil {
			return err
		}
		rel, _ = p.Store.GetRelease(ctx, rel.ID)
		p.event(ctx, rel, stage, "error", "Build failed: "+message)
		p.publishRelease(rel)
	}
	return nil
}

// AppendLogs appends workflow log lines to the build log file.
func (p *Pipeline) AppendLogs(ctx context.Context, releaseID string, lines []string) (int64, error) {
	if len(lines) == 0 {
		return 0, nil
	}
	if len(lines) > 1000 {
		return 0, apperr.ErrTooLarge
	}
	total := 0
	for _, l := range lines {
		total += len(l) + 1
	}
	if total > 256*1024 {
		return 0, apperr.ErrTooLarge
	}
	rel, _, err := p.projectRelease(ctx, releaseID)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(p.Cfg.BuildLogDir, 0o755); err != nil {
		return 0, err
	}
	path := filepath.Join(p.Cfg.BuildLogDir, rel.ID+".log")
	fi, _ := os.Stat(path)
	if fi != nil && fi.Size() > 50<<20 {
		return fi.Size(), nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	payload := strings.Join(lines, "\n") + "\n"
	if _, err := f.WriteString(payload); err != nil {
		_ = f.Close()
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	fi, err = os.Stat(path)
	if err != nil {
		return 0, err
	}
	p.publish(events.Event{Name: "log", ProjectID: rel.ProjectID, ReleaseID: rel.ID,
		Data: map[string]any{"offset": fi.Size(), "lines": lines}})
	return fi.Size(), nil
}

// ReadLogs reads a build log from offset.
func (p *Pipeline) ReadLogs(ctx context.Context, releaseID string, offset int64) ([]byte, error) {
	if offset < 0 {
		offset = 0
	}
	path := filepath.Join(p.Cfg.BuildLogDir, releaseID+".log")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, 0); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(f, 8<<20))
}

func (p *Pipeline) publishRelease(rel *store.Release) {
	if rel == nil {
		return
	}
	p.publish(events.Event{Name: "release.updated", ProjectID: rel.ProjectID, ReleaseID: rel.ID,
		Data: map[string]any{"id": rel.ID, "status": rel.Status}})
}
