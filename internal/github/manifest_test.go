package github

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

func TestBuildManifest(t *testing.T) {
	m := BuildManifest("dash.example.com")
	if m.URL != "https://dash.example.com" {
		t.Fatalf("URL = %q", m.URL)
	}
	if m.HookAttributes.URL != "https://dash.example.com/webhooks/github" {
		t.Fatalf("hook = %q", m.HookAttributes.URL)
	}
	if m.RedirectURL != "https://dash.example.com/setup/github-app/callback" {
		t.Fatalf("redirect = %q", m.RedirectURL)
	}
	if len(m.CallbackURLs) != 1 || m.CallbackURLs[0] != "https://dash.example.com/auth/github/callback" {
		t.Fatalf("callbacks = %v", m.CallbackURLs)
	}
	if m.SetupURL != "https://dash.example.com/github/installed" {
		t.Fatalf("setup = %q", m.SetupURL)
	}
	for _, perm := range []string{"contents", "workflows", "actions", "pull_requests"} {
		if m.DefaultPermissions[perm] != "write" {
			t.Errorf("permission %s = %q", perm, m.DefaultPermissions[perm])
		}
	}
	if len(m.DefaultEvents) != 1 || m.DefaultEvents[0] != "workflow_run" {
		t.Errorf("events = %v", m.DefaultEvents)
	}
}

func TestParsePrivateKey(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	got, err := ParsePrivateKey(raw)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	if !got.Equal(key) {
		t.Fatal("parsed key differs")
	}
	if _, err := ParsePrivateKey([]byte("not a key")); err == nil {
		t.Fatal("invalid PEM accepted")
	}
}

func TestConfigure(t *testing.T) {
	c := New(0, nil, "", "")
	if c.Configured() {
		t.Fatal("empty client reported configured")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	c.Configure(Credentials{AppID: 42, Slug: "stranos", ClientID: "Iv1.x", ClientSecret: "s", WebhookSecret: "w", PrivateKeyPEM: pemBytes})
	if !c.Configured() {
		t.Fatal("configured client reported not configured")
	}
	if c.AppID() != 42 || c.Slug() != "stranos" || c.ClientID() != "Iv1.x" || c.WebhookSecret() != "w" {
		t.Fatalf("unexpected credentials: %+v", c.Credentials())
	}
	if c.Credentials().PrivateKey == nil {
		t.Fatal("PEM was not parsed")
	}
}
