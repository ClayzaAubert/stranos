// Package systemd renders hardened systemd units for app processes.
package systemd

import (
	"fmt"
	"strings"
)

// Unit describes an app service.
type Unit struct {
	ProjectID  string
	Slug       string
	Port       int
	MemoryMB   int
	CPUPercent int
	EnvFile    string
	WorkingDir string
	ExecStart  []string
	Binary     bool // enables MemoryDenyWriteExecute
	AppsRoot   string
}

// ServiceName returns the unit name for a project.
func ServiceName(projectID string) string { return "app-" + projectID + ".service" }

// Render produces the unit file content.
func Render(u Unit) (string, error) {
	if u.ProjectID == "" || u.Slug == "" {
		return "", fmt.Errorf("project id and slug required")
	}
	if u.Port < 1 || u.Port > 65535 {
		return "", fmt.Errorf("invalid port")
	}
	if len(u.ExecStart) == 0 {
		return "", fmt.Errorf("empty ExecStart")
	}
	if u.MemoryMB <= 0 {
		u.MemoryMB = 512
	}
	if u.CPUPercent <= 0 {
		u.CPUPercent = 100
	}
	if u.AppsRoot == "" {
		u.AppsRoot = "/srv/apps"
	}
	cmd, err := EscapeArgs(u.ExecStart)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# /etc/systemd/system/app-%s.service  (dibuat oleh stranos-agent, jangan edit manual)
[Unit]
Description=Stranos app %s (%s)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=app-%s
Group=app-%s
WorkingDirectory=%s
EnvironmentFile=%s
Environment=PORT=%d
Environment=HOST=127.0.0.1
Environment=HOSTNAME=127.0.0.1
Environment=NODE_ENV=production
ExecStart=%s
Restart=always
RestartSec=2
StartLimitIntervalSec=60
StartLimitBurst=5
TimeoutStopSec=15
KillMode=control-group
SyslogIdentifier=app-%s

# Isolasi
NoNewPrivileges=true
PrivateTmp=true
PrivateDevices=true
ProtectSystem=strict
ProtectHome=true
ProtectProc=invisible
ProcSubset=pid
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictSUIDSGID=true
RestrictRealtime=true
RestrictNamespaces=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
LockPersonality=true
CapabilityBoundingSet=
AmbientCapabilities=
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallFilter=~@privileged @resources
UMask=0077
ReadWritePaths=%s/%s/shared
`, u.ProjectID, u.Slug, u.ProjectID, u.ProjectID, u.ProjectID, u.WorkingDir, u.EnvFile, u.Port, cmd, u.ProjectID, u.AppsRoot, u.ProjectID)
	if u.Binary {
		b.WriteString("MemoryDenyWriteExecute=true\n")
	}
	fmt.Fprintf(&b, `
# Batas sumber daya
MemoryHigh=%dM
MemoryMax=%dM
CPUQuota=%d%%
TasksMax=256
LimitNOFILE=4096

[Install]
WantedBy=multi-user.target
`, u.MemoryMB*9/10, u.MemoryMB, u.CPUPercent)
	return b.String(), nil
}

// EscapeArgs quotes every argument for ExecStart.
func EscapeArgs(args []string) (string, error) {
	out := make([]string, len(args))
	for i, a := range args {
		e, err := EscapeArg(a)
		if err != nil {
			return "", err
		}
		out[i] = e
	}
	return strings.Join(out, " "), nil
}

// EscapeArg quotes a single ExecStart argument using systemd rules.
func EscapeArg(s string) (string, error) {
	if s == "" {
		return `""`, nil
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("control character in argument")
		}
	}
	safe := true
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("_./:@%+=,-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s, nil
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '$':
			b.WriteString(`$$`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
