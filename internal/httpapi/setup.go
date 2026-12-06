package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/stranos/stranos/internal/apperr"
	authsvc "github.com/stranos/stranos/internal/auth"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/github"
)

var (
	errAppSettingsDisabled = errors.New("settings store is not configured")
	errMissingManifestCode = errors.New("code and state are required")
	errBadSetupState       = errors.New("invalid or expired setup state")
	errSetupTokenRequired  = apperr.New(http.StatusUnauthorized, "setup_token_required",
		"Setup token required. Use the URL printed by the installer.")
)

// bootstrapAllowed reports whether the one-time setup token may still create
// the GitHub App. Once an app is configured the token is inert.
func (s *Server) bootstrapAllowed() bool {
	return s.Cfg.SetupToken != "" && !s.GH.Configured()
}

func (s *Server) bootstrapState(ttl time.Duration) string {
	payload := crypto.RandomToken(18) + "." + strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	return payload + "." + bootstrapSignature(s.Cfg.SetupToken, payload)
}

func bootstrapSignature(token, payload string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("setup-bootstrap:" + payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyBootstrapState(v string) bool {
	parts := splitDots(v, 3)
	if parts == nil || s.Cfg.SetupToken == "" {
		return false
	}
	payload := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(bootstrapSignature(s.Cfg.SetupToken, payload))) {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	return err == nil && time.Now().Unix() <= exp
}

// splitDots splits v into exactly n parts, or returns nil.
func splitDots(v string, n int) []string {
	parts := make([]string, 0, n)
	start := 0
	for i := 0; i < len(v); i++ {
		if v[i] == '.' {
			if len(parts) == n-1 {
				return nil
			}
			parts = append(parts, v[start:i])
			start = i + 1
		}
	}
	parts = append(parts, v[start:])
	if len(parts) != n {
		return nil
	}
	return parts
}

// handleSetupManifest returns the GitHub App manifest and the form target for
// the browser. Before an app exists the caller proves access with the setup
// token printed by the installer; afterwards only an admin session is accepted.
func (s *Server) handleSetupManifest(w http.ResponseWriter, r *http.Request) {
	// The bootstrap token is cleared in-place after a successful conversion;
	// serialize setup requests so readers and the writer never race.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	configured := s.GH.Configured()
	state := ""
	if configured {
		sw := s.sessionOptional(r)
		if sw == nil || sw.User == nil || sw.User.Role != "admin" {
			respondError(w, r, apperr.ErrForbidden)
			return
		}
		state = s.Auth.SetupState(sw.User.ID, 15*time.Minute)
	} else {
		token := r.Header.Get("X-Setup-Token")
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		if !s.bootstrapAllowed() || !hmac.Equal([]byte(token), []byte(s.Cfg.SetupToken)) {
			respondError(w, r, errSetupTokenRequired)
			return
		}
		state = s.bootstrapState(15 * time.Minute)
	}
	if s.Settings == nil {
		respondError(w, r, apperr.ErrUnavailable.Wrap(errAppSettingsDisabled))
		return
	}
	q := url.Values{}
	q.Set("state", state)
	respondJSON(w, r, http.StatusOK, map[string]any{
		"post_url":  "https://github.com/settings/apps/new?" + q.Encode(),
		"manifest":  github.BuildManifest(s.Cfg.DashboardDomain),
		"state":     state,
		"bootstrap": !configured,
	})
}

type setupCompleteBody struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

// handleSetupComplete exchanges a manifest code for GitHub App credentials,
// persists them encrypted, and applies them without a restart.
func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	sw := s.sessionOptional(r)
	if sw != nil {
		if sw.User == nil || sw.User.Role != "admin" ||
			!authsvc.CheckCSRF(sw.CSRFToken, r.Header.Get("X-CSRF-Token")) {
			respondError(w, r, apperr.ErrForbidden)
			return
		}
	}
	if s.Settings == nil {
		respondError(w, r, apperr.ErrUnavailable.Wrap(errAppSettingsDisabled))
		return
	}
	var body setupCompleteBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		respondError(w, r, apperr.ErrBadRequest.Wrap(err))
		return
	}
	if body.Code == "" || body.State == "" {
		respondError(w, r, apperr.ErrBadRequest.Wrap(errMissingManifestCode))
		return
	}

	// The state proves either an admin session or knowledge of the setup token.
	authorized := false
	if sw != nil && sw.User != nil && sw.User.Role == "admin" {
		if userID, ok := s.Auth.VerifySetupState(body.State); ok && userID == sw.User.ID {
			authorized = true
		}
	}
	if !authorized && !s.GH.Configured() && s.verifyBootstrapState(body.State) {
		authorized = true
	}
	if !authorized {
		respondError(w, r, apperr.ErrForbidden.Wrap(errBadSetupState))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	app, err := s.GH.ConvertManifest(ctx, body.Code)
	if err != nil {
		s.Log.Warn("github app manifest conversion failed", "err", err)
		respondError(w, r, apperr.ErrGitHub.Wrap(err))
		return
	}
	creds := github.Credentials{
		AppID:         app.ID,
		Slug:          app.Slug,
		ClientID:      app.ClientID,
		ClientSecret:  app.ClientSecret,
		WebhookSecret: app.WebhookSecret,
		PrivateKeyPEM: []byte(app.PEM),
	}
	key, err := github.ParsePrivateKey(creds.PrivateKeyPEM)
	if err != nil {
		respondError(w, r, apperr.ErrGitHub.Wrap(err))
		return
	}
	creds.PrivateKey = key
	if err := s.Settings.SaveGitHub(ctx, creds); err != nil {
		respondError(w, r, apperr.ErrInternal.Wrap(err))
		return
	}
	s.GH.Configure(creds)
	// The bootstrap token is single-use: clear it from the running config.
	s.Cfg.SetupToken = ""
	s.Log.Info("github app configured", "app_id", creds.AppID, "slug", creds.Slug)
	respondJSON(w, r, http.StatusOK, map[string]any{
		"slug":        creds.Slug,
		"install_url": "https://github.com/apps/" + creds.Slug + "/installations/new",
	})
}
