// Package pipeline orchestrates builds, artifacts, releases, and deploys.
package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/archive"
	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/events"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/store"
)

// Pipeline coordinates the deploy lifecycle.
type Pipeline struct {
	Cfg     *config.Config
	Store   *store.Store
	GH      *github.Client
	Agent   agentclient.Agent
	Bus     *events.Bus
	Key     crypto.Key
	PrevKey *crypto.Key
	Log     *slog.Logger

	jobs   chan func()
	wg     sync.WaitGroup
	closed chan struct{}
	once   sync.Once
}

// New creates a pipeline and starts its deploy worker.
func New(cfg *config.Config, st *store.Store, gh *github.Client, ag agentclient.Agent, bus *events.Bus) (*Pipeline, error) {
	key, err := crypto.ParseKey(cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	p := &Pipeline{
		Cfg: cfg, Store: st, GH: gh, Agent: ag, Bus: bus, Key: key,
		Log: slog.Default(), jobs: make(chan func(), 64), closed: make(chan struct{}),
	}
	if cfg.EncryptionKeyPrev != "" {
		if prev, err := crypto.ParseKey(cfg.EncryptionKeyPrev); err == nil {
			p.PrevKey = &prev
		}
	}
	p.wg.Add(1)
	go p.worker()
	return p, nil
}

func (p *Pipeline) worker() {
	defer p.wg.Done()
	for {
		select {
		case <-p.closed:
			return
		case job := <-p.jobs:
			job()
		}
	}
}

// Close stops the worker after queued jobs drain.
func (p *Pipeline) Close() {
	p.once.Do(func() { close(p.closed) })
	p.wg.Wait()
}

// Enqueue schedules background work.
func (p *Pipeline) Enqueue(fn func()) {
	select {
	case p.jobs <- fn:
	default:
		p.Log.Warn("pipeline queue full; running inline")
		go fn()
	}
}

func (p *Pipeline) publish(ev events.Event) {
	if p.Bus != nil {
		p.Bus.Publish(ev)
	}
}

func (p *Pipeline) event(ctx context.Context, rel *store.Release, stage, level, msg string) {
	id, err := p.Store.InsertEvent(ctx, rel.ID, stage, level, msg, nil)
	if err != nil {
		p.Log.Warn("insert event", "err", err)
		return
	}
	p.publish(events.Event{ID: id, Name: "release.event", ProjectID: rel.ProjectID, ReleaseID: rel.ID,
		Data: map[string]any{"id": id, "release_id": rel.ID, "stage": stage, "level": level, "message": msg, "created_at": time.Now().UTC()}})
}

// RepoAccess is a resolved repository plus the token that can read it.
type RepoAccess struct {
	Installation *store.Installation
	Repo         github.Repo
	Token        string
}

// SplitRepo turns owner/name into parts.
func SplitRepo(full string) (string, string, error) {
	owner, name, ok := strings.Cut(full, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("invalid repo name %q", full)
	}
	return owner, name, nil
}

// BuildConfig is stored in projects.build_config.
type BuildConfig struct {
	InstallCommand string `json:"install_command,omitempty"`
	BuildCommand   string `json:"build_command,omitempty"`
	OutputDir      string `json:"output_dir,omitempty"`
	NodeVersion    string `json:"node_version,omitempty"`
	PackageManager string `json:"package_manager,omitempty"`
	RootDirectory  string `json:"root_directory,omitempty"`
	MemoryMB       int    `json:"memory_mb,omitempty"`
	CPUPercent     int    `json:"cpu_percent,omitempty"`
}

func (p *Pipeline) loadProject(ctx context.Context, id string) (*store.Project, error) {
	pr, err := p.Store.GetProject(ctx, id)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		return nil, apperr.ErrNotFound
	}
	return pr, nil
}

// projectRelease loads a release and its project.
func (p *Pipeline) projectRelease(ctx context.Context, releaseID string) (*store.Release, *store.Project, error) {
	rel, err := p.Store.GetRelease(ctx, releaseID)
	if err != nil {
		return nil, nil, err
	}
	if rel == nil {
		return nil, nil, apperr.ErrNotFound
	}
	pr, err := p.Store.GetProject(ctx, rel.ProjectID)
	if err != nil || pr == nil {
		return nil, nil, apperr.ErrNotFound
	}
	return rel, pr, nil
}

func (p *Pipeline) projectLock(ctx context.Context, projectID string) (func(), error) {
	return p.Store.Lock(ctx, "deploy:"+projectID, 0)
}

// HealthOf maps manifest health to the agent request.
func HealthOf(m archive.Manifest) archive.Health {
	if m.Health.Path == "" {
		m.Health.Path = "/"
	}
	return m.Health
}
