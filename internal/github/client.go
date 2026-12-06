// Package github is a thin GitHub App/OAuth client.
package github

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Credentials are the GitHub App values used by the client. The private key
// may be supplied parsed or as PEM; Configure parses PEM when needed.
type Credentials struct {
	AppID         int64
	Slug          string
	ClientID      string
	ClientSecret  string
	WebhookSecret string
	PrivateKey    *rsa.PrivateKey
	PrivateKeyPEM []byte
}

// Configured reports whether the App ID, client ID, and private key are present.
func (c Credentials) Configured() bool {
	return c.AppID != 0 && c.ClientID != "" && c.PrivateKey != nil
}

// Client talks to the GitHub REST API as a GitHub App and as a user.
type Client struct {
	APIBase   string
	OAuthBase string
	HTTP      *http.Client

	mu     sync.Mutex
	creds  Credentials
	tokens map[int64]cachedToken
}

type cachedToken struct {
	token   string
	expires time.Time
}

// New creates a client.
func New(appID int64, key *rsa.PrivateKey, clientID, clientSecret string) *Client {
	c := &Client{
		APIBase:   "https://api.github.com",
		OAuthBase: "https://github.com",
		HTTP:      &http.Client{Timeout: 20 * time.Second},
		tokens:    map[int64]cachedToken{},
	}
	c.Configure(Credentials{AppID: appID, ClientID: clientID, ClientSecret: clientSecret, PrivateKey: key})
	return c
}

// Configure replaces the app credentials and clears cached tokens.
func (c *Client) Configure(creds Credentials) {
	if creds.PrivateKey == nil && len(creds.PrivateKeyPEM) > 0 {
		if key, err := ParsePrivateKey(creds.PrivateKeyPEM); err == nil {
			creds.PrivateKey = key
		}
	}
	c.mu.Lock()
	c.creds = creds
	c.tokens = map[int64]cachedToken{}
	c.mu.Unlock()
}

// Credentials returns a copy of the current credentials.
func (c *Client) Credentials() Credentials {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.creds
}

// Configured reports whether the app has the minimum usable credentials.
func (c *Client) Configured() bool { return c.Credentials().Configured() }

// AppID returns the configured GitHub App ID.
func (c *Client) AppID() int64 { return c.Credentials().AppID }

// Slug returns the configured GitHub App slug.
func (c *Client) Slug() string { return c.Credentials().Slug }

// ClientID returns the OAuth client ID.
func (c *Client) ClientID() string { return c.Credentials().ClientID }

// WebhookSecret returns the webhook signing secret.
func (c *Client) WebhookSecret() string { return c.Credentials().WebhookSecret }

// APIError is a non-2xx GitHub response.
type APIError struct {
	Status  int
	Message string
	Path    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("github %s: %d %s", e.Path, e.Status, e.Message)
}

// IsNotFound reports a 404 API error.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// IsConflict reports a 409 or 403 API error.
func IsConflict(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == http.StatusConflict || ae.Status == http.StatusForbidden)
}

// AppJWT signs a short-lived app JWT.
func (c *Client) AppJWT(now time.Time) (string, error) {
	key, appID := c.signingKey()
	if key == nil {
		return "", errors.New("github app private key not configured")
	}
	claims := jwt.MapClaims{
		"iss": appID,
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
}

func (c *Client) signingKey() (*rsa.PrivateKey, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.creds.PrivateKey, c.creds.AppID
}

// InstallationToken returns a cached installation token.
func (c *Client) InstallationToken(ctx context.Context, installationID int64) (string, error) {
	c.mu.Lock()
	if t, ok := c.tokens[installationID]; ok && time.Until(t.expires) > 5*time.Minute {
		c.mu.Unlock()
		return t.token, nil
	}
	c.mu.Unlock()

	appJWT, err := c.AppJWT(time.Now())
	if err != nil {
		return "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installationID), appJWT, nil, &out); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.tokens[installationID] = cachedToken{token: out.Token, expires: out.ExpiresAt}
	c.mu.Unlock()
	return out.Token, nil
}

func (c *Client) do(ctx context.Context, method, path, token string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.APIBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "stranos")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("github request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Message string `json:"message"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(raw, &e)
		if e.Message == "" {
			e.Message = strings.TrimSpace(string(raw))
		}
		return &APIError{Status: resp.StatusCode, Message: e.Message, Path: path}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode github response: %w", err)
	}
	return nil
}

// User is the authenticated GitHub account.
type User struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

// TokenResult is an OAuth token exchange result.
type TokenResult struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_token_expires_in"`
	TokenType        string `json:"token_type"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (c *Client) oauth(ctx context.Context, form url.Values) (*TokenResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.OAuthBase+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauth request: %w", err)
	}
	defer resp.Body.Close()
	var out TokenResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("oauth decode: %w", err)
	}
	if resp.StatusCode != http.StatusOK || out.Error != "" {
		return nil, fmt.Errorf("oauth: %s %s", out.Error, out.ErrorDescription)
	}
	return &out, nil
}

// ExchangeCode trades an OAuth code for a user token.
func (c *Client) ExchangeCode(ctx context.Context, code string) (*TokenResult, error) {
	creds := c.Credentials()
	if creds.ClientID == "" || creds.ClientSecret == "" {
		return nil, errors.New("github app client credentials not configured")
	}
	return c.oauth(ctx, url.Values{
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"code":          {code},
	})
}

// Refresh refreshes a user token.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (*TokenResult, error) {
	creds := c.Credentials()
	if creds.ClientID == "" || creds.ClientSecret == "" {
		return nil, errors.New("github app client credentials not configured")
	}
	return c.oauth(ctx, url.Values{
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

// GetUser fetches the authenticated user.
func (c *Client) GetUser(ctx context.Context, token string) (*User, error) {
	var u User
	if err := c.do(ctx, http.MethodGet, "/user", token, nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// Installation is a user's GitHub App installation.
type Installation struct {
	ID      int64 `json:"id"`
	Account struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"account"`
	RepositorySelection string     `json:"repository_selection"`
	SuspendedAt         *time.Time `json:"suspended_at"`
}

// ListUserInstallations lists installations visible to a user token.
func (c *Client) ListUserInstallations(ctx context.Context, token string) ([]Installation, error) {
	var out struct {
		Installations []Installation `json:"installations"`
	}
	if err := c.do(ctx, http.MethodGet, "/user/installations?per_page=100", token, nil, &out); err != nil {
		return nil, err
	}
	return out.Installations, nil
}

// Repo is a repository visible to the installation.
type Repo struct {
	ID            int64     `json:"id"`
	FullName      string    `json:"full_name"`
	Private       bool      `json:"private"`
	DefaultBranch string    `json:"default_branch"`
	PushedAt      time.Time `json:"pushed_at"`
	Archived      bool      `json:"archived"`
	Owner         struct {
		AvatarURL string `json:"avatar_url"`
	} `json:"owner"`
}

// ListInstallationRepos lists repositories granted to an installation, via user token.
func (c *Client) ListInstallationRepos(ctx context.Context, userToken string, installationID int64) ([]Repo, error) {
	page := 1
	var out []Repo
	for page <= 20 {
		var resp struct {
			TotalCount   int    `json:"total_count"`
			Repositories []Repo `json:"repositories"`
		}
		path := fmt.Sprintf("/user/installations/%d/repositories?per_page=100&page=%d", installationID, page)
		if err := c.do(ctx, http.MethodGet, path, userToken, nil, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Repositories...)
		if len(resp.Repositories) < 100 {
			break
		}
		page++
	}
	return out, nil
}

// RepoFiles fetches detection-relevant files from a repository branch.
type RepoFiles map[string][]byte

// Content fetches a file. Returns (nil, nil) for 404.
func (c *Client) Content(ctx context.Context, token, owner, repo, path, ref string) ([]byte, string, error) {
	var out struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		SHA      string `json:"sha"`
		Type     string `json:"type"`
	}
	u := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), url.PathEscape(repo), escapePath(path))
	if ref != "" {
		u += "?ref=" + url.QueryEscape(ref)
	}
	err := c.do(ctx, http.MethodGet, u, token, nil, &out)
	if IsNotFound(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if out.Encoding != "base64" {
		return nil, out.SHA, nil
	}
	raw := strings.ReplaceAll(out.Content, "\n", "")
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, out.SHA, fmt.Errorf("decode content: %w", err)
	}
	return b, out.SHA, nil
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// FetchDetectionFiles downloads the small set of files used for detection.
func (c *Client) FetchDetectionFiles(ctx context.Context, token, owner, repo, ref string) (RepoFiles, error) {
	names := []string{
		"package.json", "pnpm-lock.yaml", "yarn.lock", "bun.lockb", "bun.lock", "package-lock.json",
		"go.mod", "index.html", ".nvmrc", ".node-version",
		"next.config.js", "next.config.mjs", "next.config.ts", "nuxt.config.ts", "nuxt.config.js",
		"vite.config.ts", "vite.config.js", "astro.config.mjs",
	}
	files := RepoFiles{}
	for _, name := range names {
		b, _, err := c.Content(ctx, token, owner, repo, name, ref)
		if err != nil {
			return nil, err
		}
		if b != nil {
			files[name] = b
		}
	}
	return files, nil
}

// GetRepo fetches repository metadata via installation token.
func (c *Client) GetRepo(ctx context.Context, token, owner, repo string) (*Repo, error) {
	var r Repo
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo)), token, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// BranchExists checks a branch via installation token.
func (c *Client) BranchExists(ctx context.Context, token, owner, repo, branch string) (bool, error) {
	var out struct {
		Name string `json:"name"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/branches/%s", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(branch)), token, nil, &out)
	if IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ActionsEnabled reports whether Actions are enabled for a repository.
func (c *Client) ActionsEnabled(ctx context.Context, token, owner, repo string) (bool, error) {
	var out struct {
		Enabled bool `json:"enabled"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/actions/permissions", url.PathEscape(owner), url.PathEscape(repo)), token, nil, &out)
	if err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return out.Enabled, nil
}

// PutFile creates or updates a file in a branch. sha may be empty for create.
func (c *Client) PutFile(ctx context.Context, token, owner, repo, branch, path, message string, content []byte, sha string) (string, error) {
	body := map[string]any{
		"message":   message,
		"content":   base64.StdEncoding.EncodeToString(content),
		"branch":    branch,
		"committer": map[string]string{"name": "Stranos[bot]", "email": "stranos-bot@users.noreply.github.com"},
	}
	if sha != "" {
		body["sha"] = sha
	}
	var out struct {
		Content struct {
			SHA string `json:"sha"`
		} `json:"content"`
	}
	p := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), url.PathEscape(repo), escapePath(path))
	if err := c.do(ctx, http.MethodPut, p, token, body, &out); err != nil {
		return "", err
	}
	return out.Content.SHA, nil
}

// DeleteFile removes a file from a branch.
func (c *Client) DeleteFile(ctx context.Context, token, owner, repo, path, branch, message, sha string) error {
	req := map[string]any{
		"message":   message,
		"sha":       sha,
		"branch":    branch,
		"committer": map[string]string{"name": "Stranos[bot]", "email": "stranos-bot@users.noreply.github.com"},
	}
	p := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), url.PathEscape(repo), escapePath(path))
	return c.do(ctx, http.MethodDelete, p, token, req, nil)
}

// BranchSHA returns the head commit SHA of a branch.
func (c *Client) BranchSHA(ctx context.Context, token, owner, repo, branch string) (string, error) {
	var out struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/git/ref/heads/%s", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(branch)), token, nil, &out); err != nil {
		return "", err
	}
	return out.Object.SHA, nil
}

// CreateBranch creates a branch from a SHA.
func (c *Client) CreateBranch(ctx context.Context, token, owner, repo, branch, sha string) error {
	body := map[string]string{"ref": "refs/heads/" + branch, "sha": sha}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/git/refs", url.PathEscape(owner), url.PathEscape(repo)), token, body, nil)
}

// CreatePR opens a pull request.
func (c *Client) CreatePR(ctx context.Context, token, owner, repo, title, head, base, body string) (int, string, error) {
	req := map[string]string{"title": title, "head": head, "base": base, "body": body}
	var out struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo)), token, req, &out)
	if err != nil {
		return 0, "", err
	}
	return out.Number, out.HTMLURL, nil
}

// Dispatch triggers a workflow_dispatch run.
func (c *Client) Dispatch(ctx context.Context, token, owner, repo, workflowFile, ref string) error {
	body := map[string]string{"ref": ref}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/actions/workflows/%s/dispatches",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(workflowFile)), token, body, nil)
}

// CancelRun cancels a workflow run.
func (c *Client) CancelRun(ctx context.Context, token, owner, repo string, runID int64) error {
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/actions/runs/%d/cancel",
		url.PathEscape(owner), url.PathEscape(repo), runID), token, nil, nil)
}

// AppManifest is the result of a manifest conversion.
type AppManifest struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	WebhookSecret string `json:"webhook_secret"`
	PEM           string `json:"pem"`
}

// ConvertManifest exchanges a manifest code for app credentials.
func (c *Client) ConvertManifest(ctx context.Context, code string) (*AppManifest, error) {
	var out AppManifest
	if err := c.do(ctx, http.MethodPost, "/app-manifests/"+url.PathEscape(code)+"/conversions", "", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
