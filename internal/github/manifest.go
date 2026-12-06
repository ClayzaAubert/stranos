package github

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
)

// ParsePrivateKey decodes a PKCS#1 or PKCS#8 RSA private key from PEM.
func ParsePrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return rk, nil
}

// Manifest is the JSON document posted to GitHub's App creation page.
type Manifest struct {
	Name               string            `json:"name"`
	URL                string            `json:"url"`
	HookAttributes     HookAttributes    `json:"hook_attributes"`
	RedirectURL        string            `json:"redirect_url"`
	CallbackURLs       []string          `json:"callback_urls"`
	SetupURL           string            `json:"setup_url"`
	Description        string            `json:"description"`
	Public             bool              `json:"public"`
	DefaultEvents      []string          `json:"default_events"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	RequestOAuth       bool              `json:"request_oauth_on_install"`
	SetupOnUpdate      bool              `json:"setup_on_update"`
}

// HookAttributes configures the app's webhook.
type HookAttributes struct {
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

// BuildManifest returns the recommended Stranos GitHub App manifest for the
// given dashboard domain.
func BuildManifest(dashboardDomain string) Manifest {
	base := "https://" + dashboardDomain
	return Manifest{
		Name:        "Stranos",
		URL:         base,
		Description: "Self-hosted deployments from GitHub Actions to systemd.",
		HookAttributes: HookAttributes{
			URL:    base + "/webhooks/github",
			Active: true,
		},
		RedirectURL:  base + "/setup/github-app/callback",
		CallbackURLs: []string{base + "/auth/github/callback"},
		SetupURL:     base + "/github/installed",
		// Public apps can be installed on user and organization accounts.
		// Access is still gated by ALLOWED_GITHUB_LOGINS.
		Public: true,
		DefaultEvents: []string{
			"workflow_run",
		},
		DefaultPermissions: map[string]string{
			"contents":      "write",
			"workflows":     "write",
			"actions":       "write",
			"pull_requests": "write",
			"metadata":      "read",
			"emails":        "read",
		},
		RequestOAuth:  true,
		SetupOnUpdate: true,
	}
}
