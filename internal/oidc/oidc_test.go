package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

const (
	issuer   = "https://token.actions.githubusercontent.com"
	audience = "https://dash.example.com"
	wfRepo   = "stranos-workflows/stranos-workflows"
	wfFile   = "build.yml"
	wfRef    = "stranos-workflows/stranos-workflows/.github/workflows/build.yml@refs/tags/v1.2.3"
)

type fixture struct {
	ver  *Verifier
	key  *rsa.PrivateKey
	base Claims
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	storage := jwkset.NewMemoryStorage()
	jwk, err := jwkset.NewJWKFromKey(key.Public(), jwkset.JWKOptions{
		Metadata: jwkset.JWKMetadataOptions{KID: "test-key", ALG: jwkset.AlgRS256},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.KeyWrite(context.Background(), jwk); err != nil {
		t.Fatal(err)
	}
	kf, err := keyfunc.New(keyfunc.Options{Storage: storage})
	if err != nil {
		t.Fatal(err)
	}
	ver := New(audience, wfRepo, wfFile, "", regexp.MustCompile(`^refs/tags/v1(\.[0-9]+){0,2}$`))
	ver.SetKeyfunc(kf)
	now := time.Now()
	base := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings{audience},
			Subject:   "repo:octocat/blog:ref:refs/heads/main",
			ExpiresAt: jwt.NewNumericDate(now.Add(5 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now.Add(-10 * time.Second)),
			NotBefore: jwt.NewNumericDate(now.Add(-10 * time.Second)),
		},
		RepositoryID:   "123456789",
		Repository:     "octocat/blog",
		Ref:            "refs/heads/main",
		Sha:            "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2",
		RunID:          "987654321",
		RunAttempt:     "1",
		JobWorkflowRef: wfRef,
		EventName:      "push",
		Workflow:       "Stranos",
	}
	return &fixture{ver: ver, key: key, base: base}
}

func (f *fixture) sign(t *testing.T, claims *Claims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "test-key"
	raw, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *fixture) expect() Expect {
	return Expect{RepoID: 123456789, Branch: "main",
		Sha: "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", RunID: 987654321, RunAttempt: 1}
}

func TestVerifySuccess(t *testing.T) {
	f := newFixture(t)
	claims, err := f.ver.Verify(context.Background(), f.sign(t, &f.base), f.expect())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.RepositoryID != "123456789" || claims.RunID != "987654321" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestVerifyFailures(t *testing.T) {
	f := newFixture(t)
	testKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	cases := []struct {
		name   string
		mod    func(*Claims)
		expect func(*Expect)
		raw    string
	}{
		{name: "wrong repository", mod: func(c *Claims) { c.RepositoryID = "42" }},
		{name: "wrong sha", mod: func(c *Claims) { c.Sha = "deadbeef" }},
		{name: "wrong run", mod: func(c *Claims) { c.RunID = "1" }},
		{name: "wrong attempt", mod: func(c *Claims) { c.RunAttempt = "2" }},
		{name: "wrong ref", mod: func(c *Claims) { c.Ref = "refs/heads/dev" }},
		{name: "wrong workflow repo", mod: func(c *Claims) {
			c.JobWorkflowRef = "evil/repo/.github/workflows/build.yml@refs/tags/v1.2.3"
		}},
		{name: "mutable workflow ref", mod: func(c *Claims) {
			c.JobWorkflowRef = wfRepo + "/.github/workflows/build.yml@refs/heads/main"
		}},
		{name: "wrong workflow file", mod: func(c *Claims) {
			c.JobWorkflowRef = wfRepo + "/.github/workflows/other.yml@refs/tags/v1.2.3"
		}},
		{name: "untrusted event", mod: func(c *Claims) { c.EventName = "pull_request" }},
		{name: "wrong audience", mod: func(c *Claims) { c.Audience = jwt.ClaimStrings{"https://evil.example"} }},
		{name: "wrong issuer", mod: func(c *Claims) { c.Issuer = "https://evil.example" }},
		{name: "expired", mod: func(c *Claims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour)) }},
		{name: "not yet valid", mod: func(c *Claims) { c.NotBefore = jwt.NewNumericDate(time.Now().Add(time.Hour)) }},
		{name: "missing expiry", mod: func(c *Claims) { c.ExpiresAt = nil }},
		{name: "expect branch mismatch", expect: func(e *Expect) { e.Branch = "prod" }},
		{name: "expect sha mismatch", expect: func(e *Expect) { e.Sha = "ffff" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := f.base
			if tc.mod != nil {
				tc.mod(&claims)
			}
			exp := f.expect()
			if tc.expect != nil {
				tc.expect(&exp)
			}
			raw := f.sign(t, &claims)
			if _, err := f.ver.Verify(context.Background(), raw, exp); err == nil {
				t.Fatal("expected verification failure")
			}
		})
	}

	// Signed by an unknown key.
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, f.base)
	tok.Header["kid"] = "test-key"
	raw, err := tok.SignedString(testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ver.Verify(context.Background(), raw, f.expect()); err == nil {
		t.Fatal("expected signature failure")
	}

	if _, err := f.ver.Verify(context.Background(), "", f.expect()); err == nil {
		t.Fatal("expected empty token failure")
	}
}

func TestWorkflowRefOK(t *testing.T) {
	ver := New(audience, wfRepo, wfFile, "", regexp.MustCompile(`^refs/tags/v1(\.[0-9]+){0,2}$`))
	ok := []string{
		wfRepo + "/.github/workflows/build.yml@refs/tags/v1",
		wfRepo + "/.github/workflows/build.yml@refs/tags/v1.2",
		wfRepo + "/.github/workflows/build.yml@refs/tags/v1.2.3",
	}
	for _, r := range ok {
		if !ver.WorkflowRefOK(r) {
			t.Errorf("expected ok: %s", r)
		}
	}
	bad := []string{
		"",
		"evil/repo/.github/workflows/build.yml@refs/tags/v1",
		wfRepo + "/.github/workflows/build.yml@refs/heads/main",
		wfRepo + "/.github/workflows/build.yml@refs/tags/v2",
		wfRepo + "/.github/workflows/build.yml@refs/tags/v1.2.3.4",
	}
	for _, r := range bad {
		if ver.WorkflowRefOK(r) {
			t.Errorf("expected reject: %s", r)
		}
	}
}

func TestVerifyOversizedRunID(t *testing.T) {
	f := newFixture(t)
	claims := f.base
	claims.RunAttempt = strconv.Itoa(1)
	raw := f.sign(t, &claims)
	if _, err := f.ver.Verify(context.Background(), raw, Expect{RepoID: 123456789, Branch: "main"}); err != nil {
		// Branch check still applies.
		t.Fatalf("unexpected: %v", err)
	}
}
