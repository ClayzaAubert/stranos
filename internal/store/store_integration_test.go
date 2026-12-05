package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stranos/stranos/internal/crypto"
)

// openTestStore connects to TEST_DB_DSN and applies migrations once per call.
// The integration suite is skipped unless a disposable MariaDB database is set,
// so `go test ./...` stays green on developer machines without a database.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN is not set")
	}
	st, err := Open(context.Background(), dsn, 8, 4)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		_ = st.Close()
		t.Fatalf("migrate test db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func newProjectFixture(t *testing.T) (*Store, *Project, *User, *User) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	uid := func() string { return crypto.NewULID(now) }
	ghID := func() int64 { return time.Now().UnixNano() & 0x1fffffffffffffff }

	owner, err := st.UpsertUser(ctx, &User{ID: uid(), GitHubUserID: ghID(), Login: "owner-" + uid()[20:]}, "admin")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	other, err := st.UpsertUser(ctx, &User{ID: uid(), GitHubUserID: ghID(), Login: "other-" + uid()[20:]}, "member")
	if err != nil {
		t.Fatalf("create other: %v", err)
	}
	instID := uid()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO installations
		(id, github_installation_id, account_id, account_login, account_type)
		VALUES (?, ?, ?, ?, 'User')`, instID, ghID(), ghID(), "owner"); err != nil {
		t.Fatalf("create installation: %v", err)
	}

	p := &Project{
		ID: uid(), OwnerUserID: owner.ID, InstallationID: instID,
		Name: "Fixture", Slug: "fixture-" + strings.ToLower(uid()[20:]),
		RepoID: ghID(), RepoFullName: "owner/fixture", DefaultBranch: "main", ProductionBranch: "main",
		Framework: "static", RuntimeKind: "static", BuildConfig: []byte(`{"output_dir":"dist"}`),
		AutoPromote: true, Status: "pending_merge",
	}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatalf("create project: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, p.ID)
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM installations WHERE id=?`, instID)
		_, _ = st.DB.ExecContext(ctx, `DELETE FROM users WHERE id IN (?, ?)`, owner.ID, other.ID)
	})
	return st, p, owner, other
}

func TestStoreProjectLifecycle(t *testing.T) {
	st, p, owner, other := newProjectFixture(t)
	ctx := context.Background()

	got, err := st.GetProject(ctx, p.ID)
	if err != nil || got == nil {
		t.Fatalf("get project: %v %v", got, err)
	}
	if got.Slug != p.Slug || got.RepoID != p.RepoID || !got.AutoPromote {
		t.Fatalf("project mismatch: %+v", got)
	}
	if got.Port != nil {
		t.Fatalf("expected nil port, got %v", *got.Port)
	}

	if got, _ := st.GetProjectForUser(ctx, p.ID, other.ID); got != nil {
		t.Fatal("other user must not read the project")
	}
	if got, _ := st.GetProjectForUser(ctx, p.ID, owner.ID); got == nil {
		t.Fatal("owner must read the project")
	}

	if got, _ := st.GetProjectBySlug(ctx, p.Slug); got == nil || got.ID != p.ID {
		t.Fatalf("by slug = %+v", got)
	}
	if got, _ := st.GetProjectByRepoID(ctx, p.RepoID); got == nil || got.ID != p.ID {
		t.Fatalf("by repo = %+v", got)
	}

	if n, err := st.CountProjectsForUser(ctx, owner.ID); err != nil || n < 1 {
		t.Fatalf("count = %d, %v", n, err)
	}
	rows, err := st.ListProjectsForUser(ctx, owner.ID, "fixture", "", 20)
	if err != nil || len(rows) != 1 || rows[0].ID != p.ID {
		t.Fatalf("list = %+v, %v", rows, err)
	}
	if rows, _ := st.ListProjectsForUser(ctx, other.ID, "fixture", "", 20); len(rows) != 0 {
		t.Fatalf("other user listed projects: %+v", rows)
	}

	upd := ProjectUpdate{
		Name: "Renamed", ProductionBranch: "release", AutoPromote: false,
		Framework: "nuxt", RuntimeKind: "node", BuildConfig: []byte(`{"output_dir":".output/public"}`),
	}
	if err := st.UpdateProject(ctx, p.ID, upd); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = st.GetProject(ctx, p.ID)
	if got.Name != "Renamed" || got.ProductionBranch != "release" || got.AutoPromote || got.Framework != "nuxt" {
		t.Fatalf("after update: %+v", got)
	}

	if err := st.SetProjectStatus(ctx, p.ID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectWorkflowSHA(ctx, p.ID, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetProject(ctx, p.ID)
	if got.Status != "active" || got.WorkflowSHA == nil || *got.WorkflowSHA != strings.Repeat("a", 40) {
		t.Fatalf("after status/workflow: %+v", got)
	}

	active, err := st.ListActiveProjects(ctx)
	if err != nil || !containsProject(active, p.ID) {
		t.Fatalf("active projects = %+v, %v", active, err)
	}

	if err := st.SetProjectStatusByRepoID(ctx, p.RepoID, "paused"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetProject(ctx, p.ID)
	if got.Status != "paused" {
		t.Fatalf("status = %q", got.Status)
	}

	if err := st.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetProject(ctx, p.ID); got != nil {
		t.Fatal("project still readable after delete")
	}
}

func containsProject(rows []*Project, id string) bool {
	for _, p := range rows {
		if p.ID == id {
			return true
		}
	}
	return false
}

func TestStoreUserUpsertPreservesRole(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	u := &User{ID: crypto.NewULID(now), GitHubUserID: now.UnixNano() & 0x1fffffffffffffff, Login: "role-test"}
	created, err := st.UpsertUser(ctx, u, "admin")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _, _ = st.DB.ExecContext(context.Background(), `DELETE FROM users WHERE id=?`, created.ID) })
	if created.Role != "admin" {
		t.Fatalf("role = %q", created.Role)
	}

	u.Login = "role-renamed"
	updated, err := st.UpsertUser(ctx, u, "member")
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if updated.ID != created.ID || updated.Login != "role-renamed" {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Role != "admin" {
		t.Fatalf("role downgraded on login: %q", updated.Role)
	}
}

func TestStoreReleaseLifecycle(t *testing.T) {
	st, p, _, other := newProjectFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	sha := strings.Repeat("b", 40)

	newRelease := func(run int64) *Release {
		return &Release{
			ID: crypto.NewULID(now), ProjectID: p.ID, GHRunID: run, GHRunAttempt: 1,
			CommitSHA: sha, Ref: "refs/heads/main", Status: "queued",
		}
	}
	r1 := newRelease(101)
	if err := st.CreateRelease(ctx, r1); err != nil {
		t.Fatalf("create r1: %v", err)
	}
	if r1.Number != 1 {
		t.Fatalf("number = %d, want 1", r1.Number)
	}
	r2 := newRelease(102)
	if err := st.CreateRelease(ctx, r2); err != nil {
		t.Fatalf("create r2: %v", err)
	}
	if r2.Number != 2 {
		t.Fatalf("number = %d, want 2", r2.Number)
	}
	if err := st.CreateRelease(ctx, newRelease(101)); !errors.Is(err, ErrReleaseExists) {
		t.Fatalf("duplicate run error = %v", err)
	}

	if got, _ := st.GetReleaseByRun(ctx, p.ID, 101, 1); got == nil || got.ID != r1.ID {
		t.Fatalf("by run = %+v", got)
	}
	if got, _ := st.GetReleaseForUser(ctx, r1.ID, other.ID); got != nil {
		t.Fatal("other user must not read the release")
	}

	started := now.Add(time.Second)
	ok, err := st.TransitionRelease(ctx, r1.ID, "queued", "building", ReleaseTransitionOptions{StartedAt: &started})
	if err != nil || !ok {
		t.Fatalf("transition = %v, %v", ok, err)
	}
	ok, _ = st.TransitionRelease(ctx, r1.ID, "queued", "building", ReleaseTransitionOptions{})
	if ok {
		t.Fatal("stale compare-and-swap must not apply")
	}

	evID, err := st.InsertEvent(ctx, r1.ID, "build", "info", "installing dependencies", []byte(`{"n":1}`))
	if err != nil || evID == 0 {
		t.Fatalf("insert event: %d, %v", evID, err)
	}
	evs, err := st.ListEvents(ctx, r1.ID, 0, 10)
	if err != nil || len(evs) != 1 || evs[0].Message != "installing dependencies" {
		t.Fatalf("events = %+v, %v", evs, err)
	}
	if later, _ := st.ListEvents(ctx, r1.ID, evID, 10); len(later) != 0 {
		t.Fatalf("events after cursor = %+v", later)
	}

	if err := st.SetArtifact(ctx, r1.ID, 1234, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetManifest(ctx, r1.ID, []byte(`{"entry":"index.html","files":1}`)); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetRelease(ctx, r1.ID)
	if got.ArtifactSize == nil || *got.ArtifactSize != 1234 || got.ArtifactSHA256 == nil || got.Manifest == nil {
		t.Fatalf("release metadata = %+v", got)
	}

	failed, err := st.FailRelease(ctx, r2.ID, "build", "exit code 1", true)
	if err != nil || !failed {
		t.Fatalf("fail = %v, %v", failed, err)
	}
	got2, _ := st.GetRelease(ctx, r2.ID)
	if got2.Status != "failed" || got2.FailureStage == nil || *got2.FailureStage != "build" || got2.FinishedAt == nil {
		t.Fatalf("failed release = %+v", got2)
	}
	if failed, _ := st.FailRelease(ctx, r2.ID, "build", "again", false); failed {
		t.Fatal("final release failed twice")
	}

	rows, err := st.ListReleases(ctx, p.ID, "", 0, 10)
	if err != nil || len(rows) != 2 || rows[0].Number != 2 {
		t.Fatalf("list = %+v, %v", rows, err)
	}
	failedRows, _ := st.ListReleases(ctx, p.ID, "failed", 0, 10)
	if len(failedRows) != 1 || failedRows[0].ID != r2.ID {
		t.Fatalf("failed list = %+v", failedRows)
	}
	page, _ := st.ListReleases(ctx, p.ID, "", 2, 10)
	if len(page) != 1 || page[0].ID != r1.ID {
		t.Fatalf("keyset page = %+v", page)
	}

	purged, err := st.ListUnpurgedReleases(ctx, p.ID)
	if err != nil || len(purged) != 2 {
		t.Fatalf("unpurged = %+v, %v", purged, err)
	}
	if err := st.MarkPurged(ctx, r1.ID); err != nil {
		t.Fatal(err)
	}
	purged, _ = st.ListUnpurgedReleases(ctx, p.ID)
	if len(purged) != 1 || purged[0].ID != r2.ID {
		t.Fatalf("unpurged after mark = %+v", purged)
	}
}

func TestStoreEnvDomainsAndDeliveries(t *testing.T) {
	st, p, owner, _ := newProjectFixture(t)
	ctx := context.Background()

	if err := st.SetEnv(ctx, p.ID, []EnvVar{
		{Key: "API_URL", Target: "runtime", ValueEnc: []byte("enc-1")},
		{Key: "BUILD_TOKEN", Target: "build", ValueEnc: []byte("enc-2")},
	}, nil); err != nil {
		t.Fatalf("set env: %v", err)
	}
	got, err := st.GetEnv(ctx, p.ID, "API_URL", "runtime")
	if err != nil || got == nil || string(got.ValueEnc) != "enc-1" {
		t.Fatalf("get env = %+v, %v", got, err)
	}
	if got, _ := st.GetEnv(ctx, p.ID, "API_URL", "build"); got != nil {
		t.Fatal("target isolation broken")
	}
	rows, err := st.ListEnv(ctx, p.ID, "build")
	if err != nil || len(rows) != 1 || rows[0].Key != "BUILD_TOKEN" {
		t.Fatalf("list env = %+v, %v", rows, err)
	}

	if err := st.SetEnv(ctx, p.ID, []EnvVar{{Key: "API_URL", Target: "runtime", ValueEnc: []byte("enc-3")}}, []string{"BUILD_TOKEN"}); err != nil {
		t.Fatalf("update env: %v", err)
	}
	rows, _ = st.ListEnv(ctx, p.ID, "")
	if len(rows) != 1 || string(rows[0].ValueEnc) != "enc-3" {
		t.Fatalf("after update = %+v", rows)
	}

	host := "fixture-" + strings.ToLower(crypto.NewULID(time.Now().UTC())[20:]) + ".apps.test"
	if err := st.EnsureDomain(ctx, p.ID, host); err != nil {
		t.Fatalf("ensure domain: %v", err)
	}
	if err := st.EnsureDomain(ctx, p.ID, host); err != nil {
		t.Fatalf("ensure domain twice: %v", err)
	}
	if ok, err := st.DomainExists(ctx, host); err != nil || !ok {
		t.Fatalf("domain exists = %v, %v", ok, err)
	}
	if err := st.DeleteDomains(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.DomainExists(ctx, host); ok {
		t.Fatal("domain still exists after delete")
	}

	delivery := crypto.NewULID(time.Now().UTC()) + "-wh"
	fresh, err := st.InsertDelivery(ctx, delivery, "push")
	if err != nil || !fresh {
		t.Fatalf("insert delivery = %v, %v", fresh, err)
	}
	fresh, err = st.InsertDelivery(ctx, delivery, "push")
	if err != nil || fresh {
		t.Fatalf("duplicate delivery = %v, %v", fresh, err)
	}
	if err := st.MarkDeliveryProcessed(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = st.DB.ExecContext(context.Background(), `DELETE FROM webhook_deliveries WHERE delivery_id=?`, delivery)
	})
	// All deliveries are older than a future cutoff, so this sweeps them all.
	if n, err := st.DeleteOldDeliveries(ctx, time.Now().UTC().Add(time.Hour)); err != nil || n == 0 {
		t.Fatalf("delete old deliveries = %d, %v", n, err)
	}

	if err := st.InsertAudit(ctx, &owner.ID, &p.ID, "project.create", "127.0.0.1", []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("insert audit: %v", err)
	}
	var audits int
	if err := st.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE project_id=?`, p.ID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audit rows = %d", audits)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestStoreNullHelpers(t *testing.T) {
	if got := nullStr(sql.NullString{}); got != nil {
		t.Fatalf("nullStr invalid = %v", got)
	}
	if got := nullStr(sql.NullString{String: "x", Valid: true}); got == nil || *got != "x" {
		t.Fatalf("nullStr valid = %v", got)
	}
	if got := nullInt64(sql.NullInt64{Int64: 7, Valid: true}); got == nil || *got != 7 {
		t.Fatalf("nullInt64 = %v", got)
	}
	if got := nullTime(sql.NullTime{}); got != nil {
		t.Fatalf("nullTime invalid = %v", got)
	}
}
