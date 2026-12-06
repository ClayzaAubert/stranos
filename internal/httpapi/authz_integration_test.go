package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stranos/stranos/internal/auth"
	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/store"
)

func randomBase64(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

type authzFixture struct {
	handler             http.Handler
	owner               *store.User
	other               *store.User
	project             *store.Project
	release             *store.Release
	ownerTok, ownerCSRF string
	otherTok, otherCSRF string
}

// newAuthzFixture builds a real server against a disposable MariaDB database.
// The cross-user tests assert that resources belonging to another account are
// indistinguishable from missing resources (404, never 403 or a partial payload).
func newAuthzFixture(t *testing.T) *authzFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn, 8, 4)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := &config.Config{
		Env:           "test",
		AppsDomain:    "apps.test",
		SessionTTL:    time.Hour,
		SessionSecret: randomBase64(t),
		EncryptionKey: randomBase64(t),
	}
	au, err := auth.New(cfg, st, nil)
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	srv := New(cfg, st, au, nil, nil, nil, nil, nil, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)), "test")

	now := time.Now().UTC()
	uid := func() string { return crypto.NewULID(now) }
	ghID := func() int64 { return time.Now().UnixNano() & 0x1fffffffffffffff }
	owner, err := st.UpsertUser(ctx, &store.User{ID: uid(), GitHubUserID: ghID(), Login: "authz-owner"}, "admin")
	if err != nil {
		t.Fatalf("owner: %v", err)
	}
	other, err := st.UpsertUser(ctx, &store.User{ID: uid(), GitHubUserID: ghID(), Login: "authz-other"}, "member")
	if err != nil {
		t.Fatalf("other: %v", err)
	}
	instID := uid()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO installations
		(id, github_installation_id, account_id, account_login, account_type)
		VALUES (?, ?, ?, 'authz-owner', 'User')`, instID, ghID(), ghID()); err != nil {
		t.Fatalf("installation: %v", err)
	}
	project := &store.Project{
		ID: uid(), OwnerUserID: owner.ID, InstallationID: instID,
		Name: "Private App", Slug: "private-" + strings.ToLower(uid()[20:]),
		RepoID: ghID(), RepoFullName: "authz-owner/private", DefaultBranch: "main", ProductionBranch: "main",
		Framework: "static", RuntimeKind: "static", BuildConfig: []byte(`{"output_dir":"dist"}`),
		AutoPromote: true, Status: "active",
	}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatalf("project: %v", err)
	}
	release := &store.Release{
		ID: uid(), ProjectID: project.ID, GHRunID: ghID(), GHRunAttempt: 1,
		CommitSHA: strings.Repeat("d", 40), Ref: "refs/heads/main", Status: "ready",
	}
	if err := st.CreateRelease(ctx, release); err != nil {
		t.Fatalf("release: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, project.ID)
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM installations WHERE id=?`, instID)
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM users WHERE id IN (?, ?)`, owner.ID, other.ID)
	})

	ownerTok, ownerSess, err := au.CreateLocalSession(ctx, owner, "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("owner session: %v", err)
	}
	otherTok, otherSess, err := au.CreateLocalSession(ctx, other, "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("other session: %v", err)
	}

	return &authzFixture{
		handler: srv.Handler(), owner: owner, other: other,
		project: project, release: release,
		ownerTok: ownerTok, ownerCSRF: ownerSess.CSRFToken,
		otherTok: otherTok, otherCSRF: otherSess.CSRFToken,
	}
}

func doRequest(h http.Handler, method, path, token, csrf, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func requireErrorEnvelope(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != code || body.Error.Message == "" || body.Error.RequestID == "" {
		t.Fatalf("envelope = %+v", body.Error)
	}
}

func TestCrossUserResourcesAreNotFound(t *testing.T) {
	f := newAuthzFixture(t)
	base := "/api/v1"
	project := base + "/projects/" + f.project.ID
	release := base + "/releases/" + f.release.ID

	// Sanity: the owner can read the project and its release.
	if rec := doRequest(f.handler, http.MethodGet, project, f.ownerTok, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("owner get project = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(f.handler, http.MethodGet, release, f.ownerTok, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("owner get release = %d %s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"get project", http.MethodGet, project, ""},
		{"patch project", http.MethodPatch, project, `{"name":"stolen"}`},
		{"delete project", http.MethodDelete, project, `{"confirm":"private"}`},
		{"deploy project", http.MethodPost, project + "/deploy", ""},
		{"pause project", http.MethodPost, project + "/pause", ""},
		{"resume project", http.MethodPost, project + "/resume", ""},
		{"list releases", http.MethodGet, project + "/releases", ""},
		{"list env", http.MethodGet, project + "/env", ""},
		{"put env", http.MethodPut, project + "/env", `{"set":[{"key":"A","value":"b","target":"runtime"}]}`},
		{"promote release", http.MethodPost, project + "/releases/" + f.release.ID + "/promote", ""},
		{"get release", http.MethodGet, release, ""},
		{"release events", http.MethodGet, release + "/events", ""},
		{"release logs", http.MethodGet, release + "/logs", ""},
		{"cancel release", http.MethodPost, release + "/cancel", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(f.handler, tc.method, tc.path, f.otherTok, f.otherCSRF, tc.body)
			requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")
		})
	}
}

func TestProjectListScopedToOwner(t *testing.T) {
	f := newAuthzFixture(t)
	rec := doRequest(f.handler, http.MethodGet, "/api/v1/projects", f.otherTok, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, p := range body.Data {
		if p.ID == f.project.ID {
			t.Fatalf("other user can list owner project %s", p.ID)
		}
	}

	rec = doRequest(f.handler, http.MethodGet, "/api/v1/projects", f.ownerTok, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("owner status = %d", rec.Code)
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode owner: %v", err)
	}
	found := false
	for _, p := range body.Data {
		if p.ID == f.project.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("owner project missing from list")
	}
}

func TestUnauthenticatedAPIRejected(t *testing.T) {
	f := newAuthzFixture(t)
	rec := doRequest(f.handler, http.MethodGet, "/api/v1/projects", "", "", "")
	requireErrorEnvelope(t, rec, http.StatusUnauthorized, "unauthorized")
}

func TestCSRFRequiredForWrites(t *testing.T) {
	f := newAuthzFixture(t)
	path := "/api/v1/projects/" + f.project.ID
	rec := doRequest(f.handler, http.MethodPatch, path, f.ownerTok, "", `{"name":"x"}`)
	requireErrorEnvelope(t, rec, http.StatusForbidden, "forbidden")

	// A token from another session must not authorize this one.
	rec = doRequest(f.handler, http.MethodPatch, path, f.ownerTok, f.otherCSRF, `{"name":"x"}`)
	requireErrorEnvelope(t, rec, http.StatusForbidden, "forbidden")
}

func TestSessionCookieIsHttpOnly(t *testing.T) {
	// The auth service is exercised end to end by the dev-login handler, but the
	// cookie flags themselves are set by setSessionCookies.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/auth/github/callback", nil)
	srv := &Server{Cfg: &config.Config{Env: "test"}}
	srv.setSessionCookies(rec, req, "tok", "csrf", time.Hour)
	cookies := rec.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("cookies = %+v", cookies)
	}
	for _, c := range cookies {
		if c.Name == sessionCookie && !c.HttpOnly {
			t.Fatal("session cookie must be HttpOnly")
		}
		if c.Name == csrfCookie && c.HttpOnly {
			t.Fatal("csrf cookie must be readable by the SPA")
		}
		if !c.Secure {
			t.Fatalf("cookie %s must be Secure outside development", c.Name)
		}
	}
}
