package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrReleaseExists indicates a unique-key conflict on create.
var ErrReleaseExists = errors.New("release already exists")

// Release is an immutable deployable artifact.
type Release struct {
	ID             string
	ProjectID      string
	Number         int
	GHRunID        int64
	GHRunAttempt   int
	GHRunURL       *string
	CommitSHA      string
	CommitMessage  *string
	CommitAuthor   *string
	Ref            string
	Status         string
	FailureStage   *string
	FailureReason  *string
	ArtifactSize   *int64
	ArtifactSHA256 *string
	Manifest       []byte
	PurgedAt       *time.Time
	CreatedAt      time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
	ActivatedAt    *time.Time
}

const releaseCols = `id, project_id, number, gh_run_id, gh_run_attempt, gh_run_url, commit_sha, commit_message,
	commit_author, ref, status, failure_stage, failure_reason, artifact_size, artifact_sha256, manifest,
	purged_at, created_at, started_at, finished_at, activated_at`

func scanRelease(r rowScanner) (*Release, error) {
	var rel Release
	var url, msg, author, stage, reason, sha sql.NullString
	var size sql.NullInt64
	var manifest []byte
	var purged, started, finished, activated sql.NullTime
	if err := r.Scan(&rel.ID, &rel.ProjectID, &rel.Number, &rel.GHRunID, &rel.GHRunAttempt, &url, &rel.CommitSHA, &msg,
		&author, &rel.Ref, &rel.Status, &stage, &reason, &size, &sha, &manifest,
		&purged, &rel.CreatedAt, &started, &finished, &activated); err != nil {
		return nil, err
	}
	rel.GHRunURL = nullStr(url)
	rel.CommitMessage = nullStr(msg)
	rel.CommitAuthor = nullStr(author)
	rel.FailureStage = nullStr(stage)
	rel.FailureReason = nullStr(reason)
	rel.ArtifactSize = nullInt64(size)
	rel.ArtifactSHA256 = nullStr(sha)
	rel.Manifest = manifest
	rel.PurgedAt = nullTime(purged)
	rel.StartedAt = nullTime(started)
	rel.FinishedAt = nullTime(finished)
	rel.ActivatedAt = nullTime(activated)
	return &rel, nil
}

// CreateRelease allocates the next number for the project and inserts the row.
func (s *Store) CreateRelease(ctx context.Context, r *Release) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM projects WHERE id=? FOR UPDATE`, r.ProjectID).Scan(&id); err != nil {
		return err
	}
	var num int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number),0)+1 FROM releases WHERE project_id=?`, r.ProjectID).Scan(&num); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO releases (id, project_id, number, gh_run_id, gh_run_attempt, gh_run_url, commit_sha,
			commit_message, commit_author, ref, status, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, num, r.GHRunID, r.GHRunAttempt, r.GHRunURL, r.CommitSHA,
		r.CommitMessage, r.CommitAuthor, r.Ref, r.Status, r.StartedAt)
	if err != nil {
		if IsDuplicate(err) {
			return ErrReleaseExists
		}
		return err
	}
	r.Number = num
	return tx.Commit()
}

// GetReleaseByRun finds a release by GitHub run identity.
func (s *Store) GetReleaseByRun(ctx context.Context, projectID string, runID int64, attempt int) (*Release, error) {
	r, err := scanRelease(s.DB.QueryRowContext(ctx, `SELECT `+releaseCols+` FROM releases
		WHERE project_id=? AND gh_run_id=? AND gh_run_attempt=?`, projectID, runID, attempt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// GetRelease fetches a release by ID.
func (s *Store) GetRelease(ctx context.Context, id string) (*Release, error) {
	r, err := scanRelease(s.DB.QueryRowContext(ctx, `SELECT `+releaseCols+` FROM releases WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// GetReleaseForUser fetches a release owned by userID.
func (s *Store) GetReleaseForUser(ctx context.Context, id, userID string) (*Release, error) {
	r, err := scanRelease(s.DB.QueryRowContext(ctx, `SELECT r.id, r.project_id, r.number, r.gh_run_id, r.gh_run_attempt,
		r.gh_run_url, r.commit_sha, r.commit_message, r.commit_author, r.ref, r.status, r.failure_stage, r.failure_reason,
		r.artifact_size, r.artifact_sha256, r.manifest, r.purged_at, r.created_at, r.started_at, r.finished_at, r.activated_at
		FROM releases r JOIN projects p ON p.id=r.project_id WHERE r.id=? AND p.owner_user_id=?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// UpdateReleaseCI refreshes CI-provided fields and advances queued -> building.
func (s *Store) UpdateReleaseCI(ctx context.Context, id string, r *Release) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE releases SET gh_run_url=COALESCE(?, gh_run_url), commit_message=COALESCE(?, commit_message),
		commit_author=COALESCE(?, commit_author),
		status=IF(status='queued','building',status),
		started_at=COALESCE(started_at, UTC_TIMESTAMP(3))
		WHERE id=?`, r.GHRunURL, r.CommitMessage, r.CommitAuthor, id)
	return err
}

// ListReleases lists releases newest-first with number keyset pagination.
func (s *Store) ListReleases(ctx context.Context, projectID, status string, beforeNumber int, limit int) ([]*Release, error) {
	q := `SELECT ` + releaseCols + ` FROM releases WHERE project_id=?`
	args := []any{projectID}
	if status != "" {
		q += ` AND status=?`
		args = append(args, status)
	}
	if beforeNumber > 0 {
		q += ` AND number < ?`
		args = append(args, beforeNumber)
	}
	q += ` ORDER BY number DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Release
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReleaseTransitionOptions controls a status transition.
type ReleaseTransitionOptions struct {
	StartedAt     *time.Time
	FinishedAt    *time.Time
	ActivatedAt   *time.Time
	FailureStage  *string
	FailureReason *string
}

// TransitionRelease performs a compare-and-swap status change.
func (s *Store) TransitionRelease(ctx context.Context, id, from, to string, o ReleaseTransitionOptions) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE releases SET status=?,
		started_at=CASE WHEN ? IS NULL THEN started_at ELSE ? END,
		finished_at=CASE WHEN ? IS NULL THEN finished_at ELSE ? END,
		activated_at=CASE WHEN ? IS NULL THEN activated_at ELSE ? END,
		failure_stage=CASE WHEN ? IS NULL THEN failure_stage ELSE ? END,
		failure_reason=CASE WHEN ? IS NULL THEN failure_reason ELSE ? END
		WHERE id=? AND status=?`,
		to,
		o.StartedAt, o.StartedAt,
		o.FinishedAt, o.FinishedAt,
		o.ActivatedAt, o.ActivatedAt,
		o.FailureStage, o.FailureStage,
		o.FailureReason, o.FailureReason,
		id, from)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// FailRelease marks a non-final release failed at a stage.
func (s *Store) FailRelease(ctx context.Context, id, stage, reason string, final bool) (bool, error) {
	status := "failed"
	if stage == "upload" || stage == "validate" {
		status = "failed"
	}
	_ = final
	res, err := s.DB.ExecContext(ctx, `UPDATE releases SET status=?, failure_stage=?, failure_reason=?,
		finished_at=COALESCE(finished_at, UTC_TIMESTAMP(3))
		WHERE id=? AND status NOT IN ('ready','failed','canceled')`, status, stage, reason, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetArtifact records artifact metadata.
func (s *Store) SetArtifact(ctx context.Context, id string, size int64, sha string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE releases SET artifact_size=?, artifact_sha256=? WHERE id=?`, size, sha, id)
	return err
}

// SetManifest stores the parsed manifest JSON.
func (s *Store) SetManifest(ctx context.Context, id string, manifest []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE releases SET manifest=? WHERE id=?`, manifest, id)
	return err
}

// MarkPurged flags a release artifact as deleted.
func (s *Store) MarkPurged(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE releases SET purged_at=UTC_TIMESTAMP(3) WHERE id=?`, id)
	return err
}

// ListUnpurgedReleases lists non-purged releases newest first.
func (s *Store) ListUnpurgedReleases(ctx context.Context, projectID string) ([]*Release, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+releaseCols+` FROM releases
		WHERE project_id=? AND purged_at IS NULL ORDER BY number DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Release
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StaleDeploying lists releases stuck deploying before cutoff.
func (s *Store) StaleDeploying(ctx context.Context, cutoff time.Time) ([]*Release, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+releaseCols+` FROM releases
		WHERE status='deploying' AND created_at < ?`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Release
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountReleasesByStatus returns release counts grouped by status.
func (s *Store) CountReleasesByStatus(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM releases GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}
