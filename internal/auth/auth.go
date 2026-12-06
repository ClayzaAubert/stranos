// Package auth handles sessions, OAuth state, allowlist checks, and token encryption.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/store"
)

// ErrNotAllowed is returned for accounts outside the allowlist.
var ErrNotAllowed = errors.New("account not allowed")

// ErrSessionNotFound means the cookie is invalid or expired.
var ErrSessionNotFound = errors.New("session not found")

// Service manages authentication state.
type Service struct {
	Cfg    *config.Config
	Store  *store.Store
	GitHub *github.Client
	Key    crypto.Key
	secret []byte
	Now    func() time.Time
}

// New builds an auth service.
func New(cfg *config.Config, st *store.Store, gh *github.Client) (*Service, error) {
	key, err := crypto.ParseKey(cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	secret, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfg.SessionSecret))
	if err != nil {
		return nil, fmt.Errorf("session secret: %w", err)
	}
	return &Service{Cfg: cfg, Store: st, GitHub: gh, Key: key, secret: secret, Now: time.Now}, nil
}

// StateToken creates a random, HMAC-signed OAuth state value.
func (s *Service) StateToken() string {
	nonce := crypto.RandomToken(24)
	return nonce + "." + s.sign(nonce)
}

// VerifyState checks a signed OAuth state value.
func (s *Service) VerifyState(v string) bool {
	nonce, sig, ok := strings.Cut(v, ".")
	if !ok || nonce == "" {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.sign(nonce)))
}

func (s *Service) sign(v string) string { return s.signWith("oauth-state:", v) }

func (s *Service) signWith(prefix, v string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(prefix + v))
	return hex.EncodeToString(mac.Sum(nil))
}

// SetupState creates a short-lived, HMAC-signed state value bound to an admin
// user for the GitHub App manifest flow.
func (s *Service) SetupState(userID string, ttl time.Duration) string {
	payload := userID + "." + strconv.FormatInt(s.Now().Add(ttl).Unix(), 10) + "." + crypto.RandomToken(9)
	return payload + "." + s.signWith("setup-app:", payload)
}

// VerifySetupState validates a manifest-flow state and returns the bound user ID.
func (s *Service) VerifySetupState(v string) (string, bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", false
	}
	payload := strings.Join(parts[:3], ".")
	if !hmac.Equal([]byte(parts[3]), []byte(s.signWith("setup-app:", payload))) {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || s.Now().Unix() > exp {
		return "", false
	}
	return parts[0], true
}

// LoginResult is the outcome of a successful OAuth callback.
type LoginResult struct {
	SessionToken string
	Session      *store.SessionWithUser
	Redirect     string
}

// CompleteLogin exchanges a code, validates identity, and creates a session.
func (s *Service) CompleteLogin(ctx context.Context, code, userAgent, ip string) (*LoginResult, error) {
	tr, err := s.GitHub.ExchangeCode(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}
	gu, err := s.GitHub.GetUser(ctx, tr.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if !s.Cfg.IsAllowedLogin(gu.Login) {
		return nil, ErrNotAllowed
	}
	now := s.Now().UTC()
	role := "member"
	if s.Cfg.IsAdminLogin(gu.Login) {
		role = "admin"
	}
	u := &store.User{
		ID:           crypto.NewULID(now),
		GitHubUserID: gu.ID,
		Login:        gu.Login,
		Name:         optStr(gu.Name),
		Email:        optStr(gu.Email),
		AvatarURL:    optStr(gu.AvatarURL),
	}
	u, err = s.Store.UpsertUser(ctx, u, role)
	if err != nil {
		return nil, fmt.Errorf("upsert user: %w", err)
	}

	token := crypto.RandomToken(32)
	hash := crypto.HashToken(token)
	csrf := crypto.RandomToken(32)
	sess := &store.Session{
		TokenHash: hash[:],
		UserID:    u.ID,
		CSRFToken: csrf,
		UserAgent: trim(userAgent, 255),
		IP:        trim(ip, 45),
		ExpiresAt: now.Add(s.Cfg.SessionTTL),
	}
	if err := s.storeTokens(ctx, sess, hash[:], tr); err != nil {
		return nil, err
	}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	sess.CreatedAt, sess.LastSeenAt = now, now
	return &LoginResult{
		SessionToken: token,
		Session:      &store.SessionWithUser{Session: *sess, User: u},
	}, nil
}

func (s *Service) storeTokens(ctx context.Context, sess *store.Session, aad []byte, tr *github.TokenResult) error {
	encAccess, err := s.Key.Encrypt([]byte(tr.AccessToken), aad)
	if err != nil {
		return fmt.Errorf("encrypt access token: %w", err)
	}
	var encRefresh []byte
	if tr.RefreshToken != "" {
		encRefresh, err = s.Key.Encrypt([]byte(tr.RefreshToken), aad)
		if err != nil {
			return fmt.Errorf("encrypt refresh token: %w", err)
		}
	}
	var exp *time.Time
	if tr.ExpiresIn > 0 {
		t := s.Now().UTC().Add(time.Duration(tr.ExpiresIn) * time.Second)
		exp = &t
	}
	sess.GHAccessEnc, sess.GHRefreshEnc, sess.GHExpiresAt = encAccess, encRefresh, exp
	return nil
}

// CreateLocalSession creates a session without GitHub tokens (development only).
func (s *Service) CreateLocalSession(ctx context.Context, u *store.User, userAgent, ip string) (string, *store.SessionWithUser, error) {
	now := s.Now().UTC()
	token := crypto.RandomToken(32)
	hash := crypto.HashToken(token)
	csrf := crypto.RandomToken(32)
	sess := &store.Session{
		TokenHash: hash[:], UserID: u.ID, CSRFToken: csrf,
		UserAgent: trim(userAgent, 255), IP: trim(ip, 45),
		ExpiresAt: now.Add(s.Cfg.SessionTTL),
	}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		return "", nil, err
	}
	sess.CreatedAt, sess.LastSeenAt = now, now
	return token, &store.SessionWithUser{Session: *sess, User: u}, nil
}

// LoadSession resolves a plaintext session cookie.
func (s *Service) LoadSession(ctx context.Context, token string) (*store.SessionWithUser, error) {
	if token == "" || len(token) > 128 {
		return nil, ErrSessionNotFound
	}
	hash := crypto.HashToken(token)
	sw, err := s.Store.GetSessionByHash(ctx, hash[:])
	if err != nil {
		return nil, err
	}
	if sw == nil {
		return nil, ErrSessionNotFound
	}
	now := s.Now().UTC()
	if now.Sub(sw.LastSeenAt) > time.Minute {
		_ = s.Store.TouchSession(ctx, hash[:], now.Add(s.Cfg.SessionTTL))
	}
	return sw, nil
}

// UserToken decrypts the GitHub user token, refreshing it if needed.
func (s *Service) UserToken(ctx context.Context, sw *store.SessionWithUser) (string, error) {
	aad := sw.TokenHash
	raw, err := s.Key.Decrypt(sw.GHAccessEnc, aad)
	if err != nil {
		return "", fmt.Errorf("decrypt user token: %w", err)
	}
	if sw.GHExpiresAt == nil || sw.GHExpiresAt.After(s.Now().UTC().Add(5*time.Minute)) {
		return string(raw), nil
	}
	if len(sw.GHRefreshEnc) == 0 {
		return "", errors.New("github token expired and no refresh token")
	}
	refresh, err := s.Key.Decrypt(sw.GHRefreshEnc, aad)
	if err != nil {
		return "", fmt.Errorf("decrypt refresh token: %w", err)
	}
	tr, err := s.GitHub.Refresh(ctx, string(refresh))
	if err != nil {
		return "", fmt.Errorf("refresh github token: %w", err)
	}
	if err := s.storeTokens(ctx, &sw.Session, aad, tr); err != nil {
		return "", err
	}
	if err := s.Store.UpdateSessionTokens(ctx, aad, sw.GHAccessEnc, sw.GHRefreshEnc, sw.GHExpiresAt); err != nil {
		return "", err
	}
	return tr.AccessToken, nil
}

// Logout deletes a session by plaintext token.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	h := crypto.HashToken(token)
	return s.Store.DeleteSession(ctx, h[:])
}

// CheckCSRF compares the request header with the session token in constant time.
func CheckCSRF(sessionToken, header string) bool {
	if sessionToken == "" || header == "" || len(sessionToken) != len(header) {
		return false
	}
	return hmac.Equal([]byte(sessionToken), []byte(header))
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
