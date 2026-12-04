package pipeline

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	"github.com/stranos/stranos/internal/store"
)

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func envAAD(projectID, key, target string) []byte {
	return []byte(projectID + "\x00" + key + "\x00" + target)
}

func validateEnv(key, value, target string) error {
	if !envKeyRe.MatchString(key) || len(key) > 255 {
		return apperr.ErrValidation.WithDetails(map[string]any{"field": "key"})
	}
	if key == "PORT" || key == "HOST" || key == "HOSTNAME" || key == "NODE_ENV" || strings.HasPrefix(key, "STRANOS_") {
		return apperr.ErrValidation.WithDetails(map[string]any{"field": "key", "reason": "reserved"})
	}
	if len(value) > 8192 || strings.ContainsAny(value, "\x00\r\n") {
		return apperr.ErrValidation.WithDetails(map[string]any{"field": "value"})
	}
	if target != "runtime" && target != "build" {
		return apperr.ErrValidation.WithDetails(map[string]any{"field": "target"})
	}
	return nil
}

func (p *Pipeline) encryptEnv(projectID, key, value, target string) ([]byte, error) {
	enc, err := p.Key.Encrypt([]byte(value), envAAD(projectID, key, target))
	if err != nil {
		return nil, fmt.Errorf("encrypt env: %w", err)
	}
	return enc, nil
}

func (p *Pipeline) decryptEnv(projectID, key, target string, enc []byte) (string, error) {
	raw, err := p.Key.Decrypt(enc, envAAD(projectID, key, target))
	if err != nil && p.PrevKey != nil {
		raw, err = p.PrevKey.Decrypt(enc, envAAD(projectID, key, target))
	}
	if err != nil {
		return "", fmt.Errorf("decrypt env %s: %w", key, err)
	}
	return string(raw), nil
}

// SetEnv upserts env vars encrypted at rest.
func (p *Pipeline) SetEnv(ctx context.Context, pr *store.Project, vars []EnvInput, defaultTarget string) error {
	if len(vars) == 0 {
		return nil
	}
	var set []store.EnvVar
	for _, v := range vars {
		target := v.Target
		if target == "" {
			target = defaultTarget
		}
		if err := validateEnv(v.Key, v.Value, target); err != nil {
			return err
		}
		enc, err := p.encryptEnv(pr.ID, v.Key, v.Value, target)
		if err != nil {
			return err
		}
		set = append(set, store.EnvVar{Key: v.Key, Target: target, ValueEnc: enc})
	}
	return p.Store.SetEnv(ctx, pr.ID, set, nil)
}

// UpdateEnv replaces/deletes vars and pushes them to the agent.
func (p *Pipeline) UpdateEnv(ctx context.Context, pr *store.Project, setVars []EnvInput, del []string, target string, apply bool) error {
	if target == "" {
		target = "runtime"
	}
	var set []store.EnvVar
	for _, v := range setVars {
		t := v.Target
		if t == "" {
			t = target
		}
		if err := validateEnv(v.Key, v.Value, t); err != nil {
			return err
		}
		enc, err := p.encryptEnv(pr.ID, v.Key, v.Value, t)
		if err != nil {
			return err
		}
		set = append(set, store.EnvVar{Key: v.Key, Target: t, ValueEnc: enc})
	}
	for _, k := range del {
		if !envKeyRe.MatchString(k) {
			return apperr.ErrValidation.WithDetails(map[string]any{"field": "delete"})
		}
	}
	if err := p.Store.SetEnv(ctx, pr.ID, set, del); err != nil {
		return err
	}
	if err := p.pushEnv(ctx, pr); err != nil {
		return apperr.ErrUnavailable.Wrap(err)
	}
	if apply && pr.RuntimeKind != "static" {
		if err := p.Agent.Restart(ctx, pr.ID); err != nil {
			return apperr.ErrUnavailable.Wrap(err)
		}
	}
	return nil
}

// pushEnv decrypts runtime vars and writes them to the agent.
func (p *Pipeline) pushEnv(ctx context.Context, pr *store.Project) error {
	vars, err := p.Store.ListEnv(ctx, pr.ID, "runtime")
	if err != nil {
		return err
	}
	out := make(map[string]string, len(vars))
	for _, v := range vars {
		val, err := p.decryptEnv(pr.ID, v.Key, v.Target, v.ValueEnc)
		if err != nil {
			return err
		}
		out[v.Key] = val
	}
	return p.Agent.PutEnv(ctx, pr.ID, out)
}

// EnvMeta is a non-secret view of an env var.
type EnvMeta struct {
	Key       string
	Target    string
	Preview   string
	UpdatedAt time.Time
}

// ListEnv returns masked env metadata.
func (p *Pipeline) ListEnv(ctx context.Context, pr *store.Project, target string) ([]EnvMeta, error) {
	vars, err := p.Store.ListEnv(ctx, pr.ID, target)
	if err != nil {
		return nil, err
	}
	out := make([]EnvMeta, 0, len(vars))
	for _, v := range vars {
		val, err := p.decryptEnv(pr.ID, v.Key, v.Target, v.ValueEnc)
		if err != nil {
			return nil, err
		}
		out = append(out, EnvMeta{Key: v.Key, Target: v.Target, Preview: mask(val), UpdatedAt: v.UpdatedAt})
	}
	return out, nil
}

// RevealEnv returns one decrypted value.
func (p *Pipeline) RevealEnv(ctx context.Context, pr *store.Project, key, target string) (string, error) {
	if target == "" {
		target = "runtime"
	}
	v, err := p.Store.GetEnv(ctx, pr.ID, key, target)
	if err != nil {
		return "", err
	}
	if v == nil {
		return "", apperr.ErrNotFound
	}
	return p.decryptEnv(pr.ID, v.Key, v.Target, v.ValueEnc)
}

func mask(v string) string {
	if v == "" {
		return ""
	}
	if len(v) <= 8 {
		return strings.Repeat("•", len(v))
	}
	return v[:4] + "••••"
}
