package store

import (
	"context"
	"database/sql"
	"time"
)

// GetSetting returns the encrypted value for name, or nil when absent.
func (s *Store) GetSetting(ctx context.Context, name string) ([]byte, error) {
	var v []byte
	err := s.DB.QueryRowContext(ctx, `SELECT value_enc FROM settings WHERE name=?`, name).Scan(&v)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}

// PutSetting inserts or replaces an encrypted setting value.
func (s *Store) PutSetting(ctx context.Context, name string, value []byte) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO settings (name, value_enc) VALUES (?, ?)
		 ON DUPLICATE KEY UPDATE value_enc=VALUES(value_enc), updated_at=?`,
		name, value, time.Now().UTC())
	return err
}

// SettingValue is one encrypted setting to write atomically.
type SettingValue struct {
	Name  string
	Value []byte
}

// PutSettings writes all values in a single transaction, so a partially
// written credential set is never visible to readers.
func (s *Store) PutSettings(ctx context.Context, values []SettingValue) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	for _, v := range values {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (name, value_enc) VALUES (?, ?)
			 ON DUPLICATE KEY UPDATE value_enc=VALUES(value_enc), updated_at=?`,
			v.Name, v.Value, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListSettings returns every setting whose name starts with prefix.
func (s *Store) ListSettings(ctx context.Context, prefix string) (map[string][]byte, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, value_enc FROM settings WHERE name LIKE ?`, prefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var name string
		var value []byte
		if err := rows.Scan(&name, &value); err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, rows.Err()
}

// DeleteSettings removes every setting whose name starts with prefix.
func (s *Store) DeleteSettings(ctx context.Context, prefix string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM settings WHERE name LIKE ?`, prefix+"%")
	return err
}
