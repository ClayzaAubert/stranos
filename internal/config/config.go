// Package config loads and validates process configuration from the environment.
package config

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config is the complete runtime configuration.
type Config struct {
	Env        string
	ListenAddr string
	LogLevel   string

	DataDir     string
	StagingDir  string
	BuildLogDir string

	DashboardDomain string
	AppsDomain      string
	PublicIP        string
	PublicIPv6      string
	ACMEEmail       string
	TLSMode         string
	DNSProvider     string
	DNSAPIToken     string
	ReservedExtra   []string

	DBDSN         string
	DBMaxOpen     int
	DBMaxIdle     int
	DBAutoMigrate bool

	SetupToken        string
	SessionSecret     string
	EncryptionKey     string
	EncryptionKeyPrev string
	AllowedLogins     []string
	AllowPublic       bool
	AdminLogins       []string
	SessionTTL        time.Duration
	DevFakeLogin      bool

	GitHubAppID          int64
	GitHubAppSlug        string
	GitHubClientID       string
	GitHubClientSecret   string
	GitHubPrivateKeyPath string
	GitHubPrivateKey     *rsa.PrivateKey
	GitHubWebhookSecret  string
	OIDCAudience         string
	WorkflowRepo         string
	WorkflowFile         string
	WorkflowVersion      string
	WorkflowAllowedRefs  string
	WorkflowAllowedRe    *regexp.Regexp

	AgentSocket         string
	AppsRoot            string
	EnvDir              string
	CaddySnippetsDir    string
	NodeDir             string
	TargetArch          string
	PortRangeStart      int
	PortRangeEnd        int
	MaxArtifactMB       int64
	MaxExtractedMB      int64
	MaxFiles            int
	ReleasesToKeep      int
	MaxProjectsPerUser  int
	DefaultMemoryMB     int
	DefaultCPUPercent   int
	HealthcheckTimeoutS int
	Reconcile           string
	BackupDir           string

	GitHubAPIBase    string
	BuildLogMaxLines int
}

// Load reads configuration from the environment and validates it.
func Load() (*Config, error) {
	c := &Config{
		Env:        env("STRANOS_ENV", "production"),
		ListenAddr: env("LISTEN_ADDR", "127.0.0.1:8080"),
		LogLevel:   env("LOG_LEVEL", "info"),
		DataDir:    env("DATA_DIR", "/var/lib/stranos"),

		DashboardDomain: strings.ToLower(strings.TrimSpace(os.Getenv("DASHBOARD_DOMAIN"))),
		AppsDomain:      strings.ToLower(strings.TrimSpace(os.Getenv("APPS_DOMAIN"))),
		PublicIP:        os.Getenv("PUBLIC_IP"),
		PublicIPv6:      os.Getenv("PUBLIC_IPV6"),
		ACMEEmail:       os.Getenv("ACME_EMAIL"),
		TLSMode:         env("TLS_MODE", defaultTLSMode(os.Getenv("DNS_API_TOKEN"))),
		DNSProvider:     env("DNS_PROVIDER", "cloudflare"),
		DNSAPIToken:     os.Getenv("DNS_API_TOKEN"),

		DBDSN:         os.Getenv("DB_DSN"),
		DBMaxOpen:     envInt("DB_MAX_OPEN", 20),
		DBMaxIdle:     envInt("DB_MAX_IDLE", 5),
		DBAutoMigrate: envBool("DB_AUTO_MIGRATE", true),

		SetupToken:        os.Getenv("SETUP_TOKEN"),
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		EncryptionKey:     os.Getenv("ENCRYPTION_KEY"),
		EncryptionKeyPrev: os.Getenv("ENCRYPTION_KEY_PREV"),
		AllowedLogins:     splitList(os.Getenv("ALLOWED_GITHUB_LOGINS")),
		AllowPublic:       envBool("ALLOW_PUBLIC_SIGNUP", false),
		AdminLogins:       splitList(os.Getenv("ADMIN_GITHUB_LOGINS")),
		SessionTTL:        time.Duration(envInt("SESSION_TTL_HOURS", 168)) * time.Hour,
		DevFakeLogin:      envBool("DEV_FAKE_LOGIN", false),

		GitHubAppSlug:        os.Getenv("GITHUB_APP_SLUG"),
		GitHubClientID:       os.Getenv("GITHUB_CLIENT_ID"),
		GitHubClientSecret:   os.Getenv("GITHUB_CLIENT_SECRET"),
		GitHubPrivateKeyPath: env("GITHUB_PRIVATE_KEY_PATH", "/etc/stranos/github-app.pem"),
		GitHubWebhookSecret:  os.Getenv("GITHUB_WEBHOOK_SECRET"),
		OIDCAudience:         os.Getenv("OIDC_AUDIENCE"),
		WorkflowRepo:         os.Getenv("WORKFLOW_REPO"),
		WorkflowFile:         env("WORKFLOW_FILE", "build.yml"),
		WorkflowVersion:      env("WORKFLOW_VERSION", "v1"),
		WorkflowAllowedRefs:  env("WORKFLOW_ALLOWED_REFS", `^refs/tags/v1(\.[0-9]+){0,2}$`),

		AgentSocket:         env("AGENT_SOCKET", "/run/stranos/agent.sock"),
		AppsRoot:            env("APPS_ROOT", "/srv/apps"),
		EnvDir:              env("ENV_DIR", "/etc/stranos/env"),
		CaddySnippetsDir:    env("CADDY_SNIPPETS_DIR", "/etc/caddy/apps.d"),
		NodeDir:             env("NODE_DIR", "/opt/stranos/node"),
		TargetArch:          env("TARGET_ARCH", defaultArch()),
		PortRangeStart:      envInt("PORT_RANGE_START", 20000),
		PortRangeEnd:        envInt("PORT_RANGE_END", 29999),
		MaxArtifactMB:       int64(envInt("MAX_ARTIFACT_MB", 200)),
		MaxExtractedMB:      int64(envInt("MAX_EXTRACTED_MB", 1024)),
		MaxFiles:            envInt("MAX_FILES", 100000),
		ReleasesToKeep:      envInt("RELEASES_TO_KEEP", 5),
		MaxProjectsPerUser:  envInt("MAX_PROJECTS_PER_USER", 10),
		DefaultMemoryMB:     envInt("DEFAULT_MEMORY_MB", 512),
		DefaultCPUPercent:   envInt("DEFAULT_CPU_PERCENT", 100),
		HealthcheckTimeoutS: envInt("HEALTHCHECK_TIMEOUT_S", 30),
		Reconcile:           env("RECONCILE", "report"),
		BackupDir:           env("BACKUP_DIR", "/var/backups/stranos"),
		GitHubAPIBase:       env("GITHUB_API_BASE", "https://api.github.com"),
		BuildLogMaxLines:    envInt("BUILD_LOG_MAX_LINES", 20000),
	}
	if id := os.Getenv("GITHUB_APP_ID"); id != "" {
		v, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("GITHUB_APP_ID: %w", err)
		}
		c.GitHubAppID = v
	}
	c.StagingDir = env("STAGING_DIR", filepath.Join(c.DataDir, "staging"))
	c.BuildLogDir = env("BUILD_LOG_DIR", filepath.Join(c.DataDir, "logs"))
	if c.OIDCAudience == "" && c.DashboardDomain != "" {
		c.OIDCAudience = "https://" + c.DashboardDomain
	}
	c.ReservedExtra = splitList(os.Getenv("RESERVED_SLUGS_EXTRA"))

	re, err := regexp.Compile(c.WorkflowAllowedRefs)
	if err != nil {
		return nil, fmt.Errorf("WORKFLOW_ALLOWED_REFS: %w", err)
	}
	c.WorkflowAllowedRe = re

	if c.GitHubPrivateKeyPath != "" {
		if key, err := loadKey(c.GitHubPrivateKeyPath); err == nil {
			c.GitHubPrivateKey = key
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate enforces required values and cross-field rules.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch c.Env {
	case "production", "development":
	default:
		add("STRANOS_ENV must be production or development")
	}
	if c.Env == "production" && c.DevFakeLogin {
		add("DEV_FAKE_LOGIN is not allowed in production")
	}
	if c.DashboardDomain == "" {
		add("DASHBOARD_DOMAIN is required")
	} else if !validHost(c.DashboardDomain) {
		add("DASHBOARD_DOMAIN is not a valid hostname")
	}
	if c.AppsDomain == "" {
		add("APPS_DOMAIN is required")
	} else if !validHost(c.AppsDomain) {
		add("APPS_DOMAIN is not a valid hostname")
	}
	if c.DashboardDomain != "" && c.AppsDomain != "" {
		d, a := c.DashboardDomain, c.AppsDomain
		if a == d || strings.HasSuffix(a, "."+d) || strings.HasSuffix(d, "."+a) {
			add("APPS_DOMAIN and DASHBOARD_DOMAIN must be separate domains")
		}
	}
	if c.DBDSN == "" {
		add("DB_DSN is required")
	}
	if err := validSecret(c.SessionSecret); err != nil {
		add("SESSION_SECRET: %v", err)
	}
	if err := validSecret(c.EncryptionKey); err != nil {
		add("ENCRYPTION_KEY: %v", err)
	}
	if c.EncryptionKeyPrev != "" {
		if err := validSecret(c.EncryptionKeyPrev); err != nil {
			add("ENCRYPTION_KEY_PREV: %v", err)
		}
	}
	if !c.AllowPublic && len(c.AllowedLogins) == 0 && !(c.Env == "development" && c.DevFakeLogin) {
		add("ALLOWED_GITHUB_LOGINS is required unless ALLOW_PUBLIC_SIGNUP=true")
	}
	if c.Env == "production" {
		if c.PublicIP == "" {
			add("PUBLIC_IP is required")
		}
		if c.WorkflowRepo == "" {
			add("WORKFLOW_REPO is required")
		}
	}
	switch c.TLSMode {
	case "dns", "on_demand":
	default:
		add("TLS_MODE must be dns or on_demand")
	}
	if c.Env == "production" && c.TLSMode == "dns" && c.DNSAPIToken == "" {
		add("DNS_API_TOKEN is required when TLS_MODE=dns")
	}
	if c.PublicIP != "" && net.ParseIP(c.PublicIP) == nil {
		add("PUBLIC_IP is not a valid IP address")
	}
	if c.PortRangeStart < 1024 || c.PortRangeEnd > 65535 || c.PortRangeStart > c.PortRangeEnd {
		add("PORT_RANGE_START/PORT_RANGE_END invalid")
	}
	if c.MaxArtifactMB <= 0 || c.MaxExtractedMB <= 0 {
		add("MAX_ARTIFACT_MB and MAX_EXTRACTED_MB must be positive")
	}
	switch c.Reconcile {
	case "off", "report", "repair":
	default:
		add("RECONCILE must be off, report, or repair")
	}
	if len(errs) > 0 {
		return fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return nil
}

// IsAllowedLogin reports whether the GitHub login may use the platform.
func (c *Config) IsAllowedLogin(login string) bool {
	if c.AllowPublic {
		return true
	}
	for _, l := range c.AllowedLogins {
		if strings.EqualFold(l, login) {
			return true
		}
	}
	return false
}

// IsAdminLogin reports whether the login is configured as admin.
func (c *Config) IsAdminLogin(login string) bool {
	if len(c.AdminLogins) == 0 {
		// First user in the allowlist becomes admin.
		return len(c.AllowedLogins) > 0 && strings.EqualFold(c.AllowedLogins[0], login)
	}
	for _, l := range c.AdminLogins {
		if strings.EqualFold(l, login) {
			return true
		}
	}
	return false
}

func validSecret(s string) error {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return fmt.Errorf("must be base64: %w", err)
	}
	if len(b) < 32 {
		return fmt.Errorf("must decode to at least 32 bytes")
	}
	return nil
}

func validHost(h string) bool {
	if len(h) > 253 || strings.ContainsAny(h, "/ :") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func loadKey(path string) (*rsa.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return rk, nil
}

func defaultTLSMode(token string) string {
	if strings.TrimSpace(token) != "" {
		return "dns"
	}
	return "on_demand"
}

func defaultArch() string {
	if strings.Contains(os.Getenv("GOARCH"), "arm") {
		return "arm64"
	}
	out, err := exec.Command("uname", "-m").Output()
	if err == nil && strings.Contains(string(out), "aarch64") {
		return "arm64"
	}
	return "amd64"
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
