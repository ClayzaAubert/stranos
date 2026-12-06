package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func secret() string { return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))) }

func valid() *Config {
	return &Config{
		Env:             "development",
		DashboardDomain: "dash.example.com",
		AppsDomain:      "apps.example.dev",
		DBDSN:           "stranos:pass@unix(/run/mysqld/mysqld.sock)/stranos",
		SessionSecret:   secret(),
		EncryptionKey:   secret(),
		AllowedLogins:   []string{"octocat"},
		MaxArtifactMB:   200,
		MaxExtractedMB:  1024,
		PortRangeStart:  20000,
		PortRangeEnd:    29999,
		Reconcile:       "report",
		TLSMode:         "on_demand",
	}
}

func TestValidate(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := []struct {
		name string
		mod  func(*Config)
		want string
	}{
		{"bad env", func(c *Config) { c.Env = "staging" }, "STRANOS_ENV"},
		{"fake login in production", func(c *Config) { c.Env = "production"; c.DevFakeLogin = true }, "DEV_FAKE_LOGIN"},
		{"same domain", func(c *Config) { c.AppsDomain = c.DashboardDomain }, "separate domains"},
		{"subdomain", func(c *Config) { c.AppsDomain = "apps.dash.example.com"; c.DashboardDomain = "dash.example.com" }, "separate domains"},
		{"missing dsn", func(c *Config) { c.DBDSN = "" }, "DB_DSN"},
		{"short session", func(c *Config) { c.SessionSecret = "abc" }, "SESSION_SECRET"},
		{"short encryption", func(c *Config) { c.EncryptionKey = "abc" }, "ENCRYPTION_KEY"},
		{"no allowlist", func(c *Config) { c.AllowedLogins = nil }, "ALLOWED_GITHUB_LOGINS"},
		{"bad ip", func(c *Config) { c.PublicIP = "not-an-ip" }, "PUBLIC_IP"},
		{"bad ports", func(c *Config) { c.PortRangeStart = 30000; c.PortRangeEnd = 20000 }, "PORT_RANGE"},
		{"bad reconcile", func(c *Config) { c.Reconcile = "yes" }, "RECONCILE"},
		{"bad tls mode", func(c *Config) { c.TLSMode = "wildcard" }, "TLS_MODE"},
		{"dns mode without token", func(c *Config) { c.Env = "production"; c.TLSMode = "dns" }, "DNS_API_TOKEN"},
		{"zero limits", func(c *Config) { c.MaxArtifactMB = 0 }, "MAX_ARTIFACT_MB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid()
			tc.mod(c)
			err := c.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestProductionRequiresCoreSettings(t *testing.T) {
	c := valid()
	c.Env = "production"
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "PUBLIC_IP") || !strings.Contains(err.Error(), "WORKFLOW_REPO") {
		t.Fatalf("err = %v", err)
	}
	// GitHub App credentials are optional: the setup wizard creates the app
	// after install, and the process must start so the wizard is reachable.
	if strings.Contains(err.Error(), "GitHub App credentials") {
		t.Fatalf("GitHub credentials must not be required at start: %v", err)
	}
	if c.DevFakeLogin {
		t.Fatal("development flag leaked")
	}
}

func TestTLSModeDefaults(t *testing.T) {
	if got := defaultTLSMode(""); got != "on_demand" {
		t.Fatalf("empty token mode = %q", got)
	}
	if got := defaultTLSMode("token"); got != "dns" {
		t.Fatalf("token mode = %q", got)
	}
}

func TestIsAllowedAndAdmin(t *testing.T) {
	c := valid()
	if !c.IsAllowedLogin("OctoCat") {
		t.Fatal("allowlist must be case-insensitive")
	}
	if c.IsAllowedLogin("someone-else") {
		t.Fatal("unexpected login allowed")
	}
	if !c.IsAdminLogin("octocat") {
		t.Fatal("first allowlisted login should be admin")
	}
	c.AdminLogins = []string{"maintainer"}
	if c.IsAdminLogin("octocat") || !c.IsAdminLogin("maintainer") {
		t.Fatal("explicit admin list not honored")
	}
	c.AllowPublic = true
	if !c.IsAllowedLogin("anyone") {
		t.Fatal("public signup must allow any login")
	}
}
