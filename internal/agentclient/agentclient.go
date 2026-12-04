// Package agentclient defines the control-plane side of the agent API.
package agentclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/stranos/stranos/internal/archive"
)

// Limits are per-project resource bounds.
type Limits struct {
	MemoryMB   int `json:"memory_mb"`
	CPUPercent int `json:"cpu_percent"`
}

// ProvisionRequest creates runtime scaffolding for a project.
type ProvisionRequest struct {
	Slug        string `json:"slug"`
	RuntimeKind string `json:"runtime_kind"`
	Port        int    `json:"port"`
	Limits      Limits `json:"limits"`
}

// ActivateRequest switches the current release.
type ActivateRequest struct {
	ReleaseID string           `json:"release_id"`
	Manifest  archive.Manifest `json:"manifest"`
	Health    archive.Health   `json:"health"`
}

// ActivateResponse reports activation outcome including automatic rollback.
type ActivateResponse struct {
	OK                bool   `json:"ok"`
	PreviousReleaseID string `json:"previous_release_id"`
	Healthy           bool   `json:"healthy"`
	RolledBackTo      string `json:"rolled_back_to"`
	Reason            string `json:"reason"`
	TookMS            int64  `json:"took_ms"`
}

// Status is runtime service status.
type Status struct {
	ActiveState string `json:"active_state"`
	SubState    string `json:"sub_state"`
	PID         int    `json:"pid"`
	Memory      uint64 `json:"memory"`
	UptimeS     int64  `json:"uptime_s"`
	ReleaseID   string `json:"release_id"`
}

// HealthInfo is the agent self-report.
type HealthInfo struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
}

// Agent is the full control-plane view of the agent API.
type Agent interface {
	Health(ctx context.Context) (*HealthInfo, error)
	Provision(ctx context.Context, projectID string, req ProvisionRequest) error
	InstallRelease(ctx context.Context, projectID, releaseID, stagingPath string) error
	Activate(ctx context.Context, projectID string, req ActivateRequest) (*ActivateResponse, error)
	PutEnv(ctx context.Context, projectID string, vars map[string]string) error
	Start(ctx context.Context, projectID string) error
	Stop(ctx context.Context, projectID string) error
	Restart(ctx context.Context, projectID string) error
	Status(ctx context.Context, projectID string) (*Status, error)
	Logs(ctx context.Context, projectID string, lines int) (string, error)
	DeleteProject(ctx context.Context, projectID string) error
	DeleteRelease(ctx context.Context, projectID, releaseID string) error
	EnsureNode(ctx context.Context, version string) error
	ReloadCaddy(ctx context.Context) error
}

// Client is an HTTP client over the agent unix socket.
type Client struct {
	HTTP *http.Client
}

// New creates a client for the given socket path.
func New(socketPath string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{HTTP: &http.Client{Transport: tr, Timeout: 10 * time.Minute}}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://agent"+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("agent request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = string(raw)
		}
		return fmt.Errorf("agent %s %s: %d %s", method, path, resp.StatusCode, e.Error)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Health checks the agent.
func (c *Client) Health(ctx context.Context) (*HealthInfo, error) {
	var out HealthInfo
	err := c.do(ctx, http.MethodGet, "/v1/health", nil, &out)
	return &out, err
}

// Provision creates user, directories, unit, and route.
func (c *Client) Provision(ctx context.Context, projectID string, req ProvisionRequest) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/provision", req, nil)
}

// InstallRelease copies a validated staging tree into releases/<rid>.
func (c *Client) InstallRelease(ctx context.Context, projectID, releaseID, stagingPath string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/releases/"+releaseID+"/install",
		map[string]string{"staging_path": stagingPath}, nil)
}

// Activate switches symlink, restarts, and health checks.
func (c *Client) Activate(ctx context.Context, projectID string, req ActivateRequest) (*ActivateResponse, error) {
	var out ActivateResponse
	if err := c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/activate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PutEnv writes the systemd EnvironmentFile atomically.
func (c *Client) PutEnv(ctx context.Context, projectID string, vars map[string]string) error {
	return c.do(ctx, http.MethodPut, "/v1/projects/"+projectID+"/env", map[string]any{"vars": vars}, nil)
}

// Start enables and starts the service.
func (c *Client) Start(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/start", nil, nil)
}

// Stop stops the service.
func (c *Client) Stop(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/stop", nil, nil)
}

// Restart restarts the service.
func (c *Client) Restart(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/"+projectID+"/restart", nil, nil)
}

// Status reads service status.
func (c *Client) Status(ctx context.Context, projectID string) (*Status, error) {
	var out Status
	if err := c.do(ctx, http.MethodGet, "/v1/projects/"+projectID+"/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Logs reads runtime logs from journald.
func (c *Client) Logs(ctx context.Context, projectID string, lines int) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("http://agent/v1/projects/%s/logs?lines=%d&follow=0", projectID, lines), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("agent logs: %d %s", resp.StatusCode, string(b))
	}
	var out struct {
		Logs string `json:"logs"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err
	}
	return out.Logs, nil
}

// DeleteProject tears down all runtime state.
func (c *Client) DeleteProject(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/projects/"+projectID, nil, nil)
}

// DeleteRelease removes one release directory.
func (c *Client) DeleteRelease(ctx context.Context, projectID, releaseID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/projects/"+projectID+"/releases/"+releaseID, nil, nil)
}

// EnsureNode downloads and verifies a Node major version.
func (c *Client) EnsureNode(ctx context.Context, version string) error {
	return c.do(ctx, http.MethodPost, "/v1/node/ensure", map[string]string{"version": version}, nil)
}

// ReloadCaddy validates and gracefully reloads Caddy.
func (c *Client) ReloadCaddy(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/caddy/reload", nil, nil)
}
