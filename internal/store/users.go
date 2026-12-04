package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// User is a platform account.
type User struct {
	ID           string
	GitHubUserID int64
	Login        string
	Name         *string
	Email        *string
	AvatarURL    *string
	Role         string
	CreatedAt    time.Time
	LastLoginAt  *time.Time
}

// UpsertUser creates or refreshes a user from GitHub profile data.
// newRole is applied only when the user is created.
func (s *Store) UpsertUser(ctx context.Context, u *User, newRole string) (*User, error) {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO users (id, github_user_id, login, name, email, avatar_url, role, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE login=VALUES(login), name=VALUES(name), email=VALUES(email),
			avatar_url=VALUES(avatar_url), last_login_at=UTC_TIMESTAMP(3)`,
		u.ID, u.GitHubUserID, u.Login, u.Name, u.Email, u.AvatarURL, newRole)
	if err != nil {
		return nil, err
	}
	return s.GetUserByGitHubID(ctx, u.GitHubUserID)
}

func scanUser(r rowScanner) (*User, error) {
	var u User
	var name, email, avatar sql.NullString
	var last sql.NullTime
	err := r.Scan(&u.ID, &u.GitHubUserID, &u.Login, &name, &email, &avatar, &u.Role, &u.CreatedAt, &last)
	if err != nil {
		return nil, err
	}
	u.Name, u.Email, u.AvatarURL = nullStr(name), nullStr(email), nullStr(avatar)
	u.LastLoginAt = nullTime(last)
	return &u, nil
}

const userCols = `id, github_user_id, login, name, email, avatar_url, role, created_at, last_login_at`

// GetUser fetches a user by internal ID.
func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// GetUserByGitHubID fetches a user by GitHub numeric ID.
func (s *Store) GetUserByGitHubID(ctx context.Context, ghID int64) (*User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE github_user_id=?`, ghID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// SetUserRole changes a user's role.
func (s *Store) SetUserRole(ctx context.Context, id, role string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET role=? WHERE id=?`, role, id)
	return err
}

// CountUsers returns the number of registered users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// Session is a dashboard session.
type Session struct {
	TokenHash    []byte
	UserID       string
	GHAccessEnc  []byte
	GHRefreshEnc []byte
	GHExpiresAt  *time.Time
	CSRFToken    string
	UserAgent    string
	IP           string
	CreatedAt    time.Time
	LastSeenAt   time.Time
	ExpiresAt    time.Time
}

// CreateSession inserts a session.
func (s *Store) CreateSession(ctx context.Context, ss *Session) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, gh_access_enc, gh_refresh_enc, gh_expires_at,
			csrf_token, user_agent, ip, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ss.TokenHash, ss.UserID, ss.GHAccessEnc, ss.GHRefreshEnc, ss.GHExpiresAt,
		ss.CSRFToken, ss.UserAgent, ss.IP, ss.ExpiresAt)
	return err
}

// SessionWithUser is a session joined with its user.
type SessionWithUser struct {
	Session
	User *User
}

// GetSessionByHash loads a live session and its user.
func (s *Store) GetSessionByHash(ctx context.Context, hash []byte) (*SessionWithUser, error) {
	var out SessionWithUser
	var u User
	var name, email, avatar sql.NullString
	var lastLogin, ghExp sql.NullTime
	var encAccess, encRefresh []byte
	err := s.DB.QueryRowContext(ctx, `
		SELECT se.token_hash, se.user_id, se.gh_access_enc, se.gh_refresh_enc, se.gh_expires_at,
		       se.csrf_token, COALESCE(se.user_agent,''), COALESCE(se.ip,''), se.created_at, se.last_seen_at, se.expires_at,
		       u.id, u.github_user_id, u.login, u.name, u.email, u.avatar_url, u.role, u.created_at, u.last_login_at
		FROM sessions se JOIN users u ON u.id=se.user_id
		WHERE se.token_hash=? AND se.expires_at > UTC_TIMESTAMP(3)`, hash).
		Scan(&out.TokenHash, &out.UserID, &encAccess, &encRefresh, &ghExp,
			&out.CSRFToken, &out.UserAgent, &out.IP, &out.CreatedAt, &out.LastSeenAt, &out.ExpiresAt,
			&u.ID, &u.GitHubUserID, &u.Login, &name, &email, &avatar, &u.Role, &u.CreatedAt, &lastLogin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.GHAccessEnc, out.GHRefreshEnc = encAccess, encRefresh
	out.GHExpiresAt = nullTime(ghExp)
	u.Name, u.Email, u.AvatarURL = nullStr(name), nullStr(email), nullStr(avatar)
	u.LastLoginAt = nullTime(lastLogin)
	out.User = &u
	return &out, nil
}

// TouchSession updates last_seen and slides expiry.
func (s *Store) TouchSession(ctx context.Context, hash []byte, newExpiry time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at=UTC_TIMESTAMP(3), expires_at=? WHERE token_hash=?`, newExpiry, hash)
	return err
}

// UpdateSessionTokens replaces encrypted GitHub tokens.
func (s *Store) UpdateSessionTokens(ctx context.Context, hash []byte, access, refresh []byte, expires *time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET gh_access_enc=?, gh_refresh_enc=?, gh_expires_at=? WHERE token_hash=?`,
		access, refresh, expires, hash)
	return err
}

// DeleteSession removes one session.
func (s *Store) DeleteSession(ctx context.Context, hash []byte) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, hash)
	return err
}

// DeleteUserSessions removes all sessions of a user.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// DeleteExpiredSessions removes expired sessions and returns the count.
func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= UTC_TIMESTAMP(3)`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Installation is a GitHub App installation.
type Installation struct {
	ID                   string
	GitHubInstallationID int64
	AccountID            int64
	AccountLogin         string
	AccountType          string
	RepositorySelection  string
	SuspendedAt          *time.Time
	CreatedAt            time.Time
}

const instCols = `id, github_installation_id, account_id, account_login, account_type, repository_selection, suspended_at, created_at`

func scanInstallation(r rowScanner) (*Installation, error) {
	var i Installation
	var susp sql.NullTime
	if err := r.Scan(&i.ID, &i.GitHubInstallationID, &i.AccountID, &i.AccountLogin, &i.AccountType, &i.RepositorySelection, &susp, &i.CreatedAt); err != nil {
		return nil, err
	}
	i.SuspendedAt = nullTime(susp)
	return &i, nil
}

// UpsertInstallation creates or updates an installation and returns it.
func (s *Store) UpsertInstallation(ctx context.Context, i *Installation) (*Installation, error) {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO installations (id, github_installation_id, account_id, account_login, account_type, repository_selection)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE account_id=VALUES(account_id), account_login=VALUES(account_login),
			account_type=VALUES(account_type), repository_selection=VALUES(repository_selection), suspended_at=NULL`,
		i.ID, i.GitHubInstallationID, i.AccountID, i.AccountLogin, i.AccountType, i.RepositorySelection)
	if err != nil {
		return nil, err
	}
	return s.GetInstallationByGHID(ctx, i.GitHubInstallationID)
}

// GetInstallationByID fetches by internal ID.
func (s *Store) GetInstallationByID(ctx context.Context, id string) (*Installation, error) {
	i, err := scanInstallation(s.DB.QueryRowContext(ctx, `SELECT `+instCols+` FROM installations WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return i, err
}

// GetInstallationByGHID fetches by GitHub installation ID.
func (s *Store) GetInstallationByGHID(ctx context.Context, ghID int64) (*Installation, error) {
	i, err := scanInstallation(s.DB.QueryRowContext(ctx, `SELECT `+instCols+` FROM installations WHERE github_installation_id=?`, ghID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return i, err
}

// SetInstallationSuspended marks or clears suspension.
func (s *Store) SetInstallationSuspended(ctx context.Context, ghID int64, at *time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE installations SET suspended_at=? WHERE github_installation_id=?`, at, ghID)
	return err
}

// SetInstallationSelection updates repository selection.
func (s *Store) SetInstallationSelection(ctx context.Context, ghID int64, selection string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE installations SET repository_selection=? WHERE github_installation_id=?`, selection, ghID)
	return err
}

// LinkUserInstallation grants a user access to an installation.
func (s *Store) LinkUserInstallation(ctx context.Context, userID, instID string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT IGNORE INTO user_installations (user_id, installation_id) VALUES (?, ?)`, userID, instID)
	return err
}

// ListInstallationsForUser returns a user's active installations.
func (s *Store) ListInstallationsForUser(ctx context.Context, userID string) ([]*Installation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT i.id, i.github_installation_id, i.account_id, i.account_login, i.account_type,
		i.repository_selection, i.suspended_at, i.created_at
		FROM installations i JOIN user_installations ui ON ui.installation_id=i.id
		WHERE ui.user_id=? AND i.suspended_at IS NULL ORDER BY i.account_login`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Installation
	for rows.Next() {
		i, err := scanInstallation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// CountUserInstallations counts a user's installations.
func (s *Store) CountUserInstallations(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_installations WHERE user_id=?`, userID).Scan(&n)
	return n, err
}
