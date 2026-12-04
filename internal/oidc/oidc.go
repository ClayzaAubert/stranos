// Package oidc verifies GitHub Actions OIDC tokens for CI uploads.
package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/stranos/stranos/internal/apperr"
)

// Claims are the GitHub Actions token claims Stranos relies on.
type Claims struct {
	jwt.RegisteredClaims
	RepositoryID   string `json:"repository_id"`
	Repository     string `json:"repository"`
	Ref            string `json:"ref"`
	Sha            string `json:"sha"`
	RunID          string `json:"run_id"`
	RunAttempt     string `json:"run_attempt"`
	JobWorkflowRef string `json:"job_workflow_ref"`
	EventName      string `json:"event_name"`
	Workflow       string `json:"workflow"`
}

// Expect is what the request claims the token should describe.
type Expect struct {
	RepoID     int64
	Branch     string
	Sha        string
	RunID      int64
	RunAttempt int
}

// Verifier validates OIDC tokens against GitHub's JWKS.
type Verifier struct {
	audience     string
	workflowRepo string
	workflowFile string
	allowedRefs  *regexp.Regexp
	jwksURL      string
	httpClient   *http.Client

	mu sync.Mutex
	kf keyfunc.Keyfunc
}

// New builds a verifier. JWKS is fetched lazily so startup survives a brief GitHub outage.
func New(audience, workflowRepo, workflowFile, jwksURL string, allowedRefs *regexp.Regexp) *Verifier {
	if jwksURL == "" {
		jwksURL = "https://token.actions.githubusercontent.com/.well-known/jwks"
	}
	return &Verifier{
		audience:     audience,
		workflowRepo: workflowRepo,
		workflowFile: workflowFile,
		allowedRefs:  allowedRefs,
		jwksURL:      jwksURL,
		httpClient:   &http.Client{Timeout: 10 * time.Second},
	}
}

// SetKeyfunc injects a key set, used by tests.
func (v *Verifier) SetKeyfunc(kf keyfunc.Keyfunc) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.kf = kf
}

func (v *Verifier) keys(ctx context.Context) (keyfunc.Keyfunc, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.kf != nil {
		return v.kf, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	kf, err := keyfunc.NewDefaultCtx(ctx, []string{v.jwksURL})
	if err != nil {
		return nil, fmt.Errorf("load jwks: %w", err)
	}
	v.kf = kf
	return kf, nil
}

// Verify parses and validates a raw OIDC token.
func (v *Verifier) Verify(ctx context.Context, raw string, want Expect) (*Claims, error) {
	kf, err := v.keys(ctx)
	if err != nil {
		return nil, apperr.ErrOIDCInvalid.Wrap(err)
	}
	claims := &Claims{}
	tok, err := jwt.ParseWithClaims(strings.TrimSpace(raw), claims,
		func(t *jwt.Token) (any, error) { return kf.Keyfunc(t) },
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer("https://token.actions.githubusercontent.com"),
		jwt.WithAudience(v.audience),
		jwt.WithLeeway(30*time.Second),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !tok.Valid {
		if err == nil {
			err = errors.New("token invalid")
		}
		return nil, apperr.ErrOIDCInvalid.Wrap(err)
	}
	if claims.RepositoryID != strconv.FormatInt(want.RepoID, 10) {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("repository_id mismatch"))
	}
	if want.Branch != "" && claims.Ref != "refs/heads/"+want.Branch {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("ref mismatch"))
	}
	if want.Sha != "" && !strings.EqualFold(claims.Sha, want.Sha) {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("sha mismatch"))
	}
	if want.RunID != 0 && claims.RunID != strconv.FormatInt(want.RunID, 10) {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("run_id mismatch"))
	}
	if want.RunAttempt != 0 && claims.RunAttempt != strconv.Itoa(want.RunAttempt) {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("run_attempt mismatch"))
	}
	if !v.WorkflowRefOK(claims.JobWorkflowRef) {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("job_workflow_ref not allowed"))
	}
	if claims.EventName != "push" && claims.EventName != "workflow_dispatch" {
		return nil, apperr.ErrOIDCInvalid.Wrap(errors.New("event_name not allowed"))
	}
	return claims, nil
}

// WorkflowRefOK checks that the job comes from the official reusable workflow
// at an allowed ref.
func (v *Verifier) WorkflowRefOK(ref string) bool {
	prefix := v.workflowRepo + "/.github/workflows/" + v.workflowFile + "@"
	if !strings.HasPrefix(ref, prefix) {
		return false
	}
	refPart := strings.TrimPrefix(ref, prefix)
	if v.allowedRefs == nil {
		return refPart != ""
	}
	return v.allowedRefs.MatchString(refPart)
}
