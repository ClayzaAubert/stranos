package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/archive"
	"github.com/stranos/stranos/internal/releases"
	"github.com/stranos/stranos/internal/store"
)

// ReceiveArtifact streams, verifies, extracts, and stores an uploaded artifact.
// It returns deploying=true when auto-promote queued a deploy.
func (p *Pipeline) ReceiveArtifact(ctx context.Context, releaseID string, body io.Reader, contentLength int64, shaHeader string) (*store.Release, bool, error) {
	rel, pr, err := p.projectRelease(ctx, releaseID)
	if err != nil {
		return nil, false, err
	}
	switch rel.Status {
	case releases.Building, releases.Queued, releases.Uploading:
	default:
		return nil, false, apperr.ErrConflict.Wrap(fmt.Errorf("release is already %s", rel.Status))
	}
	maxBytes := p.Cfg.MaxArtifactMB * 1024 * 1024
	if contentLength > maxBytes {
		return nil, false, apperr.ErrTooLarge
	}
	if strings.TrimSpace(shaHeader) == "" {
		return nil, false, apperr.ErrBadRequest.Wrap(fmt.Errorf("X-Artifact-Sha256 is required"))
	}
	if rel.Status == releases.Queued {
		_ = releases.MarkBuilding(ctx, p.Store, rel.ID)
	}
	if err := releases.MarkUploading(ctx, p.Store, rel.ID); err != nil && rel.Status != releases.Uploading {
		return nil, false, err
	}
	stagingRoot := p.Cfg.StagingDir
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return nil, false, err
	}
	tarPath := filepath.Join(stagingRoot, rel.ID+".tar.gz")
	extractDir := filepath.Join(stagingRoot, rel.ID)
	_ = os.Remove(tarPath)
	_ = os.RemoveAll(extractDir)
	cleanup := func() {
		_ = os.Remove(tarPath)
		_ = os.RemoveAll(extractDir)
	}

	f, err := os.OpenFile(tarPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return nil, false, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageUpload, "upload failed")
	}
	if n > maxBytes {
		cleanup()
		return nil, false, apperr.ErrTooLarge
	}
	if contentLength >= 0 && n != contentLength {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageUpload, "upload truncated")
	}
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotSHA, strings.TrimSpace(shaHeader)) {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageUpload, "artifact checksum mismatch")
	}

	lim := archive.DefaultLimits(p.Cfg.MaxExtractedMB)
	lim.MaxFiles = p.Cfg.MaxFiles
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		cleanup()
		return nil, false, err
	}
	if _, err := archive.Extract(tarPath, extractDir, lim); err != nil {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageValidate, "invalid archive: "+err.Error())
	}
	_ = os.Remove(tarPath)
	manifest, raw, err := archive.ReadManifest(extractDir, p.Cfg.TargetArch, lim.MaxManifestBytes)
	if err != nil {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageValidate, err.Error())
	}
	if err := validateReleaseTree(extractDir, manifest); err != nil {
		cleanup()
		return nil, false, p.failArtifact(ctx, rel, releases.StageValidate, err.Error())
	}
	if err := p.Store.SetArtifact(ctx, rel.ID, n, gotSHA); err != nil {
		cleanup()
		return nil, false, err
	}
	if err := p.Store.SetManifest(ctx, rel.ID, raw); err != nil {
		cleanup()
		return nil, false, err
	}
	now := time.Now().UTC()
	if err := releases.MarkReady(ctx, p.Store, rel.ID, releases.Uploading, now); err != nil {
		cleanup()
		return nil, false, err
	}
	rel, _ = p.Store.GetRelease(ctx, rel.ID)
	p.event(ctx, rel, releases.StageUpload, "info", "Artifact received")
	p.publishRelease(rel)

	if pr.AutoPromote {
		projectID, rid := pr.ID, rel.ID
		p.Enqueue(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if err := p.DeployNow(ctx, projectID, rid, true); err != nil {
				p.Log.Error("auto deploy failed", "project_id", projectID, "release_id", rid, "err", err)
			}
		})
		return rel, true, nil
	}
	return rel, false, nil
}

func (p *Pipeline) failArtifact(ctx context.Context, rel *store.Release, stage, reason string) error {
	if err := releases.MarkFailed(ctx, p.Store, rel.ID, stage, reason); err != nil {
		return err
	}
	rel, _ = p.Store.GetRelease(ctx, rel.ID)
	p.event(ctx, rel, stage, "error", reason)
	p.publishRelease(rel)
	if stage == releases.StageUpload {
		return apperr.ErrArtifact.Wrap(fmt.Errorf("%s", reason))
	}
	return apperr.ErrArtifact.Wrap(fmt.Errorf("%s", reason))
}

func validateReleaseTree(dir string, m *archive.Manifest) error {
	check := func(p string) error {
		clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(p), "./"))
		if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
			return fmt.Errorf("path %q escapes release", p)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(clean))); err != nil {
			return fmt.Errorf("file %q missing from artifact", p)
		}
		return nil
	}
	switch m.Runtime.Kind {
	case "node", "binary":
		if len(m.Runtime.Cmd) == 0 {
			return fmt.Errorf("cmd missing")
		}
		for i, arg := range m.Runtime.Cmd {
			if i == 0 && (arg == "node" || m.Runtime.Kind == "binary") {
				if arg == "node" {
					continue
				}
				if err := check(arg); err != nil {
					return err
				}
				continue
			}
			if strings.HasPrefix(arg, "-") {
				continue
			}
			if err := check(strings.TrimPrefix(arg, "./")); err != nil {
				return err
			}
		}
	case "static":
		sc := m.StaticConfigOf()
		if sc == nil {
			return fmt.Errorf("static config missing")
		}
		d := sc.Dir
		if d == "" {
			d = "."
		}
		fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(d)))
		if err != nil || !fi.IsDir() {
			return fmt.Errorf("static dir %q missing", d)
		}
		if sc.SPA {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(d), "index.html")); err != nil {
				return fmt.Errorf("index.html missing for SPA")
			}
		}
	}
	return nil
}
