// Package releases enforces the release state machine from docs/04.
package releases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stranos/stranos/internal/store"
)

// Statuses.
const (
	Queued    = "queued"
	Building  = "building"
	Uploading = "uploading"
	Deploying = "deploying"
	Ready     = "ready"
	Failed    = "failed"
	Canceled  = "canceled"
)

// Stages.
const (
	StageBuild    = "build"
	StageUpload   = "upload"
	StageValidate = "validate"
	StageDeploy   = "deploy"
)

var allowed = map[string]map[string]bool{
	Queued:    {Building: true, Canceled: true, Failed: true},
	Building:  {Uploading: true, Canceled: true, Failed: true},
	Uploading: {Ready: true, Deploying: true, Failed: true},
	Ready:     {Deploying: true},
	Deploying: {Ready: true, Failed: true},
	Failed:    {Deploying: true},
	Canceled:  {},
}

// CanTransition reports whether from -> to is legal.
func CanTransition(from, to string) bool {
	return allowed[from][to]
}

// ErrInvalidTransition is returned by Transition on illegal moves.
var ErrInvalidTransition = errors.New("invalid release transition")

// Transition performs a legal compare-and-swap state change.
func Transition(ctx context.Context, st *store.Store, id, from, to string, opts store.ReleaseTransitionOptions) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, from, to)
	}
	ok, err := st.TransitionRelease(ctx, id, from, to, opts)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s -> %s (concurrent update)", ErrInvalidTransition, from, to)
	}
	return nil
}

// MarkBuilding moves queued -> building.
func MarkBuilding(ctx context.Context, st *store.Store, id string) error {
	return Transition(ctx, st, id, Queued, Building, store.ReleaseTransitionOptions{})
}

// MarkUploading moves building -> uploading, tolerating repeat calls.
func MarkUploading(ctx context.Context, st *store.Store, id string) error {
	if err := Transition(ctx, st, id, Building, Uploading, store.ReleaseTransitionOptions{}); err != nil {
		if errors.Is(err, ErrInvalidTransition) {
			return nil // already uploading
		}
		return err
	}
	return nil
}

// MarkDeploying moves uploading/ready/failed(deploy) -> deploying.
func MarkDeploying(ctx context.Context, st *store.Store, id, from string) error {
	if from == Failed {
		rel, err := st.GetRelease(ctx, id)
		if err != nil {
			return err
		}
		if rel == nil || rel.FailureStage == nil || *rel.FailureStage != StageDeploy {
			return fmt.Errorf("%w: only deploy failures can be retried", ErrInvalidTransition)
		}
	}
	return Transition(ctx, st, id, from, Deploying, store.ReleaseTransitionOptions{})
}

// MarkActive moves deploying -> ready and stamps activation.
func MarkActive(ctx context.Context, st *store.Store, id string, at time.Time) error {
	return Transition(ctx, st, id, Deploying, Ready, store.ReleaseTransitionOptions{ActivatedAt: &at, FinishedAt: &at})
}

// MarkReady stores a staged release (no auto promote).
func MarkReady(ctx context.Context, st *store.Store, id string, from string, at time.Time) error {
	return Transition(ctx, st, id, from, Ready, store.ReleaseTransitionOptions{FinishedAt: &at})
}

// MarkFailed marks a release failed.
func MarkFailed(ctx context.Context, st *store.Store, id, stage, reason string) error {
	_, err := st.FailRelease(ctx, id, stage, reason, true)
	return err
}

// Promotable checks whether a release can be promoted.
func Promotable(rel *store.Release, liveID *string) error {
	if rel == nil {
		return errors.New("release not found")
	}
	if rel.PurgedAt != nil {
		return errors.New("artifact was purged")
	}
	if liveID != nil && *liveID == rel.ID && rel.Status == Ready {
		return errors.New("release is already live")
	}
	switch rel.Status {
	case Ready:
		return nil
	case Failed:
		if rel.FailureStage != nil && *rel.FailureStage == StageDeploy {
			return nil
		}
	}
	return fmt.Errorf("release status %s cannot be deployed", rel.Status)
}
