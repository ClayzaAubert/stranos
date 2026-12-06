// Package settings stores runtime configuration written by the setup wizard.
//
// Values are encrypted with ENCRYPTION_KEY before they are persisted, using a
// per-key AAD so a value cannot be moved between setting names.
package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/github"
	"github.com/stranos/stranos/internal/store"
)

const (
	githubPrefix = "github."
	nameAppID    = "github.app_id"
	nameSlug     = "github.slug"
	nameClientID = "github.client_id"
	nameClient   = "github.client_secret"
	nameWebhook  = "github.webhook_secret"
	nameKey      = "github.private_key"
)

// Service reads and writes encrypted settings.
type Service struct {
	Store *store.Store
	Key   crypto.Key
}

// New builds a settings service from the base64 encryption key.
func New(st *store.Store, encryptionKey string) (*Service, error) {
	key, err := crypto.ParseKey(encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("settings key: %w", err)
	}
	return &Service{Store: st, Key: key}, nil
}

func aad(name string) []byte { return []byte("setting:" + name) }

func (s *Service) load(ctx context.Context, name string) (string, error) {
	raw, err := s.Store.GetSetting(ctx, name)
	if err != nil || raw == nil {
		return "", err
	}
	plain, err := s.Key.Decrypt(raw, aad(name))
	if err != nil {
		return "", fmt.Errorf("decrypt %s: %w", name, err)
	}
	return string(plain), nil
}

// LoadGitHub returns the stored GitHub App credentials, or nil when no App ID
// has been saved yet.
func (s *Service) LoadGitHub(ctx context.Context) (*github.Credentials, error) {
	rawID, err := s.load(ctx, nameAppID)
	if err != nil {
		return nil, err
	}
	if rawID == "" {
		return nil, nil
	}
	appID, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("stored github app id: %w", err)
	}
	creds := &github.Credentials{AppID: appID}
	for _, item := range []struct {
		name string
		dst  *string
	}{
		{nameSlug, &creds.Slug},
		{nameClientID, &creds.ClientID},
		{nameClient, &creds.ClientSecret},
		{nameWebhook, &creds.WebhookSecret},
	} {
		if *item.dst, err = s.load(ctx, item.name); err != nil {
			return nil, err
		}
	}
	pem, err := s.load(ctx, nameKey)
	if err != nil {
		return nil, err
	}
	if pem != "" {
		creds.PrivateKeyPEM = []byte(pem)
		if creds.PrivateKey, err = github.ParsePrivateKey(creds.PrivateKeyPEM); err != nil {
			return nil, fmt.Errorf("stored github private key: %w", err)
		}
	}
	return creds, nil
}

// SaveGitHub persists and validates a full set of GitHub App credentials.
func (s *Service) SaveGitHub(ctx context.Context, creds github.Credentials) error {
	if creds.AppID == 0 || creds.Slug == "" || creds.ClientID == "" ||
		creds.ClientSecret == "" || len(creds.PrivateKeyPEM) == 0 {
		return errors.New("incomplete github app credentials")
	}
	if _, err := github.ParsePrivateKey(creds.PrivateKeyPEM); err != nil {
		return fmt.Errorf("github private key: %w", err)
	}
	// Write app_id last: a reader never sees a new ID with stale secrets.
	values := []struct {
		name  string
		value string
	}{
		{nameSlug, creds.Slug},
		{nameClientID, creds.ClientID},
		{nameClient, creds.ClientSecret},
		{nameWebhook, creds.WebhookSecret},
		{nameKey, string(creds.PrivateKeyPEM)},
		{nameAppID, strconv.FormatInt(creds.AppID, 10)},
	}
	batch := make([]store.SettingValue, 0, len(values))
	for _, v := range values {
		enc, err := s.Key.Encrypt([]byte(v.value), aad(v.name))
		if err != nil {
			return fmt.Errorf("encrypt %s: %w", v.name, err)
		}
		batch = append(batch, store.SettingValue{Name: v.name, Value: enc})
	}
	return s.Store.PutSettings(ctx, batch)
}

// DeleteGitHub removes stored GitHub App credentials.
func (s *Service) DeleteGitHub(ctx context.Context) error {
	return s.Store.DeleteSettings(ctx, githubPrefix)
}
