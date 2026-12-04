package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Event is a deploy timeline entry.
type Event struct {
	ID        int64
	ReleaseID string
	Stage     string
	Level     string
	Message   string
	Meta      []byte
	CreatedAt time.Time
}

// InsertEvent appends a deploy event and returns its ID.
func (s *Store) InsertEvent(ctx context.Context, releaseID, stage, level, message string, meta []byte) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO deploy_events (release_id, stage, level, message, meta) VALUES (?, ?, ?, ?, ?)`,
		releaseID, stage, level, message, meta)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListEvents returns events after the given ID, oldest first.
func (s *Store) ListEvents(ctx context.Context, releaseID string, after int64, limit int) ([]*Event, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, release_id, stage, level, message, meta, created_at
		FROM deploy_events WHERE release_id=? AND id>? ORDER BY id LIMIT ?`, releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Event
	for rows.Next() {
		var e Event
		var meta []byte
		if err := rows.Scan(&e.ID, &e.ReleaseID, &e.Stage, &e.Level, &e.Message, &meta, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Meta = meta
		out = append(out, &e)
	}
	return out, rows.Err()
}

// EnvVar is an encrypted environment variable.
type EnvVar struct {
	Key       string
	Target    string
	ValueEnc  []byte
	UpdatedAt time.Time
}

// SetEnv upserts and deletes env vars in one transaction.
func (s *Store) SetEnv(ctx context.Context, projectID string, set []EnvVar, del []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, v := range set {
		if _, err := tx.ExecContext(ctx, `INSERT INTO env_vars (project_id, key_name, value_enc, target)
			VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE value_enc=VALUES(value_enc)`,
			projectID, v.Key, v.ValueEnc, v.Target); err != nil {
			return err
		}
	}
	for _, k := range del {
		if _, err := tx.ExecContext(ctx, `DELETE FROM env_vars WHERE project_id=? AND key_name=?`, projectID, k); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListEnv lists env vars for a project, optional target filter.
func (s *Store) ListEnv(ctx context.Context, projectID, target string) ([]*EnvVar, error) {
	q := `SELECT key_name, target, value_enc, updated_at FROM env_vars WHERE project_id=?`
	args := []any{projectID}
	if target != "" {
		q += ` AND target=?`
		args = append(args, target)
	}
	q += ` ORDER BY key_name`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*EnvVar
	for rows.Next() {
		var v EnvVar
		if err := rows.Scan(&v.Key, &v.Target, &v.ValueEnc, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &v)
	}
	return out, rows.Err()
}

// GetEnv returns one encrypted env var.
func (s *Store) GetEnv(ctx context.Context, projectID, key, target string) (*EnvVar, error) {
	var v EnvVar
	err := s.DB.QueryRowContext(ctx, `SELECT key_name, target, value_enc, updated_at FROM env_vars
		WHERE project_id=? AND key_name=? AND target=?`, projectID, key, target).Scan(&v.Key, &v.Target, &v.ValueEnc, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// EnsureDomain inserts an automatic domain if absent.
func (s *Store) EnsureDomain(ctx context.Context, projectID, host string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT IGNORE INTO domains (project_id, host, kind) VALUES (?, ?, 'auto')`, projectID, host)
	return err
}

// DomainExists reports whether a host is a known project domain.
func (s *Store) DomainExists(ctx context.Context, host string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM domains WHERE host=?`, host).Scan(&n)
	return n > 0, err
}

// DeleteDomains removes all domains of a project.
func (s *Store) DeleteDomains(ctx context.Context, projectID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM domains WHERE project_id=?`, projectID)
	return err
}

// InsertDelivery records a webhook delivery; returns false when already seen.
func (s *Store) InsertDelivery(ctx context.Context, deliveryID, event string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT IGNORE INTO webhook_deliveries (delivery_id, event) VALUES (?, ?)`, deliveryID, event)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// MarkDeliveryProcessed marks a delivery processed.
func (s *Store) MarkDeliveryProcessed(ctx context.Context, deliveryID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE webhook_deliveries SET processed_at=UTC_TIMESTAMP(3) WHERE delivery_id=?`, deliveryID)
	return err
}

// DeleteOldDeliveries removes deliveries older than the cutoff.
func (s *Store) DeleteOldDeliveries(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM webhook_deliveries WHERE received_at < ?`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// InsertAudit writes an audit log row.
func (s *Store) InsertAudit(ctx context.Context, userID, projectID *string, action, ip string, meta []byte) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO audit_log (user_id, project_id, action, ip, meta) VALUES (?, ?, ?, ?, ?)`,
		userID, projectID, action, ip, meta)
	return err
}

// Ping checks database availability.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.DB.PingContext(ctx)
}
