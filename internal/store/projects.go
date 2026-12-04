package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Project is a deployed repository.
type Project struct {
	ID               string
	OwnerUserID      string
	InstallationID   string
	Name             string
	Slug             string
	RepoID           int64
	RepoFullName     string
	RepoPrivate      bool
	DefaultBranch    string
	ProductionBranch string
	Framework        string
	RuntimeKind      string
	BuildConfig      []byte
	Port             *int
	AutoPromote      bool
	Status           string
	ActiveReleaseID  *string
	WorkflowSHA      *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

const projectCols = `id, owner_user_id, installation_id, name, slug, repo_id, repo_full_name, repo_private,
	default_branch, production_branch, framework, runtime_kind, build_config, port, auto_promote, status,
	active_release_id, workflow_sha, created_at, updated_at`

func scanProject(r rowScanner) (*Project, error) {
	var p Project
	var cfg []byte
	var port sql.NullInt64
	var active, wfSHA sql.NullString
	if err := r.Scan(&p.ID, &p.OwnerUserID, &p.InstallationID, &p.Name, &p.Slug, &p.RepoID, &p.RepoFullName, &p.RepoPrivate,
		&p.DefaultBranch, &p.ProductionBranch, &p.Framework, &p.RuntimeKind, &cfg, &port, &p.AutoPromote, &p.Status,
		&active, &wfSHA, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.BuildConfig = cfg
	if port.Valid {
		v := int(port.Int64)
		p.Port = &v
	}
	p.ActiveReleaseID = nullStr(active)
	p.WorkflowSHA = nullStr(wfSHA)
	return &p, nil
}

// CreateProject inserts a project.
func (s *Store) CreateProject(ctx context.Context, p *Project) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO projects (id, owner_user_id, installation_id, name, slug, repo_id, repo_full_name, repo_private,
			default_branch, production_branch, framework, runtime_kind, build_config, port, auto_promote, status, workflow_sha)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.OwnerUserID, p.InstallationID, p.Name, p.Slug, p.RepoID, p.RepoFullName, p.RepoPrivate,
		p.DefaultBranch, p.ProductionBranch, p.Framework, p.RuntimeKind, p.BuildConfig, p.Port, p.AutoPromote, p.Status, p.WorkflowSHA)
	return err
}

// GetProject fetches a project by ID.
func (s *Store) GetProject(ctx context.Context, id string) (*Project, error) {
	p, err := scanProject(s.DB.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// GetProjectForUser fetches a project owned by userID.
func (s *Store) GetProjectForUser(ctx context.Context, id, userID string) (*Project, error) {
	p, err := scanProject(s.DB.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id=? AND owner_user_id=?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// GetProjectByRepoID finds a project by GitHub repository ID.
func (s *Store) GetProjectByRepoID(ctx context.Context, repoID int64) (*Project, error) {
	p, err := scanProject(s.DB.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE repo_id=?`, repoID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// GetProjectBySlug finds a project by slug.
func (s *Store) GetProjectBySlug(ctx context.Context, slug string) (*Project, error) {
	p, err := scanProject(s.DB.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE slug=?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// ListProjectsForUser lists a user's projects, newest first, with keyset pagination on ID.
func (s *Store) ListProjectsForUser(ctx context.Context, userID, query, cursor string, limit int) ([]*Project, error) {
	q := `SELECT ` + projectCols + ` FROM projects WHERE owner_user_id=?`
	args := []any{userID}
	if query != "" {
		q += ` AND (name LIKE ? OR slug LIKE ? OR repo_full_name LIKE ?)`
		like := "%" + query + "%"
		args = append(args, like, like, like)
	}
	if cursor != "" {
		q += ` AND id < ?`
		args = append(args, cursor)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListActiveProjects returns projects that should have a running service.
func (s *Store) ListActiveProjects(ctx context.Context) ([]*Project, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+projectCols+` FROM projects WHERE status IN ('active','paused','error')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountProjectsForUser counts a user's projects.
func (s *Store) CountProjectsForUser(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE owner_user_id=?`, userID).Scan(&n)
	return n, err
}

// UsedPorts returns all allocated ports in the range.
func (s *Store) UsedPorts(ctx context.Context, lo, hi int) (map[int]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT port FROM projects WHERE port BETWEEN ? AND ?`, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var p sql.NullInt64
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p.Valid {
			out[int(p.Int64)] = true
		}
	}
	return out, rows.Err()
}

// SetProjectStatus updates the lifecycle status.
func (s *Store) SetProjectStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE projects SET status=? WHERE id=?`, status, id)
	return err
}

// ProjectUpdate carries mutable project settings.
type ProjectUpdate struct {
	Name             string
	ProductionBranch string
	AutoPromote      bool
	Framework        string
	RuntimeKind      string
	BuildConfig      []byte
}

// UpdateProject applies mutable settings.
func (s *Store) UpdateProject(ctx context.Context, id string, u ProjectUpdate) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE projects SET name=?, production_branch=?, auto_promote=?, framework=?,
		runtime_kind=?, build_config=? WHERE id=?`,
		u.Name, u.ProductionBranch, u.AutoPromote, u.Framework, u.RuntimeKind, u.BuildConfig, id)
	return err
}

// SetProjectStatusByRepoID updates a project found by its GitHub repository ID.
func (s *Store) SetProjectStatusByRepoID(ctx context.Context, repoID int64, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE projects SET status=? WHERE repo_id=?`, status, repoID)
	return err
}

// SetProjectsStatusByInstallation updates every project of an installation.
func (s *Store) SetProjectsStatusByInstallation(ctx context.Context, installationID, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE projects SET status=? WHERE installation_id=?`, status, installationID)
	return err
}

// SetProjectWorkflowSHA records the hash of the committed workflow file.
func (s *Store) SetProjectWorkflowSHA(ctx context.Context, id, sha string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE projects SET workflow_sha=? WHERE id=?`, sha, id)
	return err
}

// SetActiveRelease points a project at a release and stamps activation atomically.
func (s *Store) SetActiveRelease(ctx context.Context, projectID, releaseID string, at time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE releases SET activated_at=? WHERE id=?`, at, releaseID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET active_release_id=? WHERE id=?`, releaseID, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProject removes a project row (releases cascade).
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, id)
	return err
}

// CountProjectsByStatus returns project counts grouped by status.
func (s *Store) CountProjectsByStatus(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM projects GROUP BY status`)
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
