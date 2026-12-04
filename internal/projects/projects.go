// Package projects holds project creation rules: slugs and ports.
package projects

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"crypto/rand"
	"encoding/binary"

	"github.com/stranos/stranos/internal/store"
)

// SlugRe is the allowed slug shape.
var SlugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// DefaultReserved is the built-in reserved slug list from docs/09.
var DefaultReserved = []string{
	"www", "api", "app", "apps", "dash", "dashboard", "admin", "root", "mail", "smtp", "imap", "pop",
	"ns", "ns1", "ns2", "ftp", "status", "docs", "blog-admin", "cdn", "static", "assets", "git",
	"stranos", "console", "login", "auth", "oauth", "webhook", "webhooks", "internal", "test", "localhost",
}

// Reason describes why a slug is unavailable.
type Reason string

const (
	ReasonOK       Reason = ""
	ReasonTaken    Reason = "taken"
	ReasonReserved Reason = "reserved"
	ReasonInvalid  Reason = "invalid"
)

// ValidateSlug checks shape, reserved words, and duplicates.
func ValidateSlug(ctx context.Context, s *store.Store, slug string, extraReserved []string) (Reason, error) {
	if !SlugRe.MatchString(slug) || strings.Contains(slug, "--") {
		return ReasonInvalid, nil
	}
	for _, r := range DefaultReserved {
		if slug == r {
			return ReasonReserved, nil
		}
	}
	for _, r := range extraReserved {
		if slug == strings.ToLower(strings.TrimSpace(r)) {
			return ReasonReserved, nil
		}
	}
	p, err := s.GetProjectBySlug(ctx, slug)
	if err != nil {
		return "", err
	}
	if p != nil {
		return ReasonTaken, nil
	}
	return ReasonOK, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Suggest derives a slug from a repository name.
func Suggest(repoName string) string {
	n := strings.ToLower(repoName)
	n = nonSlug.ReplaceAllString(n, "-")
	n = strings.Trim(n, "-")
	for strings.Contains(n, "--") {
		n = strings.ReplaceAll(n, "--", "-")
	}
	if len(n) > 40 {
		n = strings.Trim(n[:40], "-")
	}
	if n == "" {
		n = "app"
	}
	for _, r := range DefaultReserved {
		if n == r {
			return n + "-" + randomSuffix()
		}
	}
	return n
}

// WithSuffix appends a short random suffix to a slug.
func WithSuffix(slug string) string {
	base := slug
	if len(base) > 35 {
		base = strings.Trim(base[:35], "-")
	}
	return base + "-" + randomSuffix()
}

func randomSuffix() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "x4k2"
	}
	var v uint32 = binary.BigEndian.Uint32(b[:])
	out := make([]byte, 4)
	for i := 0; i < 4; i++ {
		out[i] = alphabet[v%32]
		v /= 32
	}
	return string(out)
}

// ErrNoPort means the port range is exhausted.
var ErrNoPort = errors.New("no free port in range")

// AllocatePort finds the lowest free port that is also free on the host.
func AllocatePort(ctx context.Context, s *store.Store, lo, hi int) (int, error) {
	used, err := s.UsedPorts(ctx, lo, hi)
	if err != nil {
		return 0, fmt.Errorf("used ports: %w", err)
	}
	for p := lo; p <= hi; p++ {
		if used[p] {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		_ = ln.Close()
		return p, nil
	}
	return 0, ErrNoPort
}

// HealthPathDefault is used when a manifest omits a health check.
const HealthPathDefault = "/"

// StaticFramework reports whether the framework serves via Caddy only.
func StaticFramework(framework string) bool {
	return framework == "static"
}

// RuntimeForFramework maps framework to runtime kind.
func RuntimeForFramework(framework string) string {
	switch framework {
	case "go":
		return "binary"
	case "static":
		return "static"
	default:
		return "node"
	}
}

// RetryDelay is the backoff between agent retries during deploy.
func RetryDelay(attempt int) time.Duration {
	d := time.Duration(attempt) * 2 * time.Second
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}
