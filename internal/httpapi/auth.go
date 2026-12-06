package httpapi

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	authsvc "github.com/stranos/stranos/internal/auth"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/store"
)

func rateLimited() error { return apperr.ErrRateLimited }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// safeNext accepts only relative paths on this host.
func safeNext(v string) string {
	if v == "" || !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") ||
		strings.ContainsAny(v, "\r\n\\") {
		return "/"
	}
	return v
}

// handleLogin starts the GitHub OAuth dance.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	clientID := s.GH.ClientID()
	if clientID == "" {
		http.Redirect(w, r, "/login?error=github_error", http.StatusFound)
		return
	}
	state := s.Auth.StateToken()
	next := safeNext(r.URL.Query().Get("next"))
	http.SetCookie(w, &http.Cookie{
		Name: stateCookie, Value: state, Path: "/auth", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: 600,
	})
	http.SetCookie(w, &http.Cookie{
		Name: nextCookie, Value: next, Path: "/auth", HttpOnly: true, Secure: s.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: 600,
	})
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", "https://"+s.Cfg.DashboardDomain+"/auth/github/callback")
	q.Set("state", state)
	q.Set("allow_signup", "false")
	http.Redirect(w, r, "https://github.com/login/oauth/authorize?"+q.Encode(), http.StatusFound)
}

func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie(stateCookie)
	if err != nil || state == "" || c.Value != state || !s.Auth.VerifyState(state) {
		http.Redirect(w, r, "/login?error=state_mismatch", http.StatusFound)
		return
	}
	next := "/"
	if nc, err := r.Cookie(nextCookie); err == nil {
		next = safeNext(nc.Value)
	}
	if e := q.Get("error"); e != "" || q.Get("code") == "" {
		http.Redirect(w, r, "/login?error=denied", http.StatusFound)
		return
	}
	res, err := s.Auth.CompleteLogin(r.Context(), q.Get("code"), r.UserAgent(), s.remoteIP(r))
	if err != nil {
		code := "github_error"
		if errors.Is(err, authsvc.ErrNotAllowed) {
			code = "not_allowed"
		}
		s.Log.Warn("login failed", "err", err)
		http.Redirect(w, r, "/login?error="+code, http.StatusFound)
		return
	}
	s.setSessionCookies(w, r, res.SessionToken, res.Session.CSRFToken, s.Cfg.SessionTTL)
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/auth", MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: nextCookie, Value: "", Path: "/auth", MaxAge: -1})
	http.Redirect(w, r, next, http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = s.Auth.Logout(r.Context(), c.Value)
	}
	s.clearCookies(w, r)
	respondNoContent(w)
}

// handleDevLogin creates a local session when DEV_FAKE_LOGIN is on.
func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.DevFakeLogin || s.Cfg.Env != "development" {
		http.NotFound(w, r)
		return
	}
	login := strings.TrimSpace(r.URL.Query().Get("login"))
	if login == "" {
		login = "dev"
	}
	now := time.Now().UTC()
	sum := sha256.Sum256([]byte(login))
	u := &store.User{
		ID: crypto.NewULID(now), GitHubUserID: int64(binary.BigEndian.Uint64(sum[:8]) & 0x1fffffffffffffff), Login: login,
		Role: "admin",
	}
	u, err := s.Store.UpsertUser(r.Context(), u, "admin")
	if err != nil {
		respondError(w, r, err)
		return
	}
	token, sess, err := s.Auth.CreateLocalSession(r.Context(), u, r.UserAgent(), s.remoteIP(r))
	if err != nil {
		respondError(w, r, err)
		return
	}
	s.setSessionCookies(w, r, token, sess.CSRFToken, s.Cfg.SessionTTL)
	next := safeNext(r.URL.Query().Get("next"))
	http.Redirect(w, r, next, http.StatusFound)
}

// handleInstalled syncs an installation from GitHub's setup URL.
func (s *Server) handleInstalled(w http.ResponseWriter, r *http.Request) {
	ghID := r.URL.Query().Get("installation_id")
	if ghID == "" {
		http.Redirect(w, r, "/projects/new", http.StatusFound)
		return
	}
	sw := s.sessionOptional(r)
	if sw == nil {
		next := "/github/installed?installation_id=" + url.QueryEscape(ghID) + "&setup_action=" +
			url.QueryEscape(r.URL.Query().Get("setup_action"))
		http.Redirect(w, r, "/auth/github/login?next="+url.QueryEscape(next), http.StatusFound)
		return
	}
	token, err := s.Auth.UserToken(r.Context(), sw)
	if err == nil {
		if insts, err := s.GH.ListUserInstallations(r.Context(), token); err == nil {
			var id int64
			for _, i := range insts {
				if itoa64(i.ID) == ghID {
					id = i.ID
					inst := &store.Installation{
						ID: crypto.NewULID(time.Now().UTC()), GitHubInstallationID: i.ID,
						AccountID: i.Account.ID, AccountLogin: i.Account.Login, AccountType: i.Account.Type,
						RepositorySelection: i.RepositorySelection,
					}
					stored, err := s.Store.UpsertInstallation(r.Context(), inst)
					if err == nil && stored != nil {
						_ = s.Store.LinkUserInstallation(r.Context(), sw.User.ID, stored.ID)
					}
					break
				}
			}
			_ = id
		}
	}
	http.Redirect(w, r, "/projects/new", http.StatusFound)
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// sessionOptional loads a session when present.
func (s *Server) sessionOptional(r *http.Request) *store.SessionWithUser {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	sw, err := s.Auth.LoadSession(r.Context(), c.Value)
	if err != nil {
		return nil
	}
	return sw
}
