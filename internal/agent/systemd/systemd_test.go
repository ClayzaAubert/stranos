package systemd

import (
	"strings"
	"testing"
)

func TestServiceName(t *testing.T) {
	if got := ServiceName("01ABC"); got != "app-01ABC.service" {
		t.Fatalf("got %q", got)
	}
}

func TestRender(t *testing.T) {
	unit, err := Render(Unit{
		ProjectID: "01HZZZZZZZZZZZZZZZZZZZZZZZ", Slug: "blog-app", Port: 21001,
		MemoryMB: 512, CPUPercent: 150, EnvFile: "/etc/stranos/env/x.env",
		WorkingDir: "/srv/apps/x/current",
		ExecStart:  []string{"/opt/stranos/node/22/bin/node", ".output/server/index.mjs"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{
		"[Unit]",
		"Description=Stranos app blog-app (01HZZZZZZZZZZZZZZZZZZZZZZZ)",
		"User=app-01HZZZZZZZZZZZZZZZZZZZZZZZ",
		"WorkingDirectory=/srv/apps/x/current",
		"EnvironmentFile=/etc/stranos/env/x.env",
		"Environment=PORT=21001",
		"ExecStart=/opt/stranos/node/22/bin/node .output/server/index.mjs",
		"Restart=always",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
		"MemoryMax=512M",
		"CPUQuota=150%",
		"ReadWritePaths=/srv/apps/01HZZZZZZZZZZZZZZZZZZZZZZZ/shared",
		"WantedBy=multi-user.target",
	}
	for _, w := range wants {
		if !strings.Contains(unit, w) {
			t.Errorf("unit missing %q\n%s", w, unit)
		}
	}
	if strings.Contains(unit, "MemoryDenyWriteExecute") {
		t.Error("node unit must not deny write+execute")
	}
}

func TestRenderBinaryHasWXDeny(t *testing.T) {
	unit, err := Render(Unit{ProjectID: "01A", Slug: "api", Port: 20000,
		EnvFile: "/e", WorkingDir: "/w", ExecStart: []string{"./app"}, Binary: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unit, "MemoryDenyWriteExecute=true") {
		t.Fatal("missing MemoryDenyWriteExecute")
	}
}

func TestRenderValidation(t *testing.T) {
	base := Unit{ProjectID: "01A", Slug: "app", Port: 20000, EnvFile: "/e", WorkingDir: "/w", ExecStart: []string{"x"}}
	cases := []struct {
		name string
		mod  func(*Unit)
	}{
		{"no project", func(u *Unit) { u.ProjectID = "" }},
		{"no slug", func(u *Unit) { u.Slug = "" }},
		{"bad port", func(u *Unit) { u.Port = 0 }},
		{"high port", func(u *Unit) { u.Port = 70000 }},
		{"no exec", func(u *Unit) { u.ExecStart = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := base
			tc.mod(&u)
			if _, err := Render(u); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	u := base
	u.ExecStart = []string{"bad\narg"}
	if _, err := Render(u); err == nil {
		t.Fatal("control characters must be rejected")
	}
}

func TestEscapeArg(t *testing.T) {
	cases := map[string]string{
		"simple":       "simple",
		"path/to-file": "path/to-file",
		"--flag=value": "--flag=value",
		"hello world":  `"hello world"`,
		`say "hi"`:     `"say \"hi\""`,
		`back\slash`:   `"back\\slash"`,
		"dollar$sign":  `"dollar$$sign"`,
		"":             `""`,
	}
	for in, want := range cases {
		got, err := EscapeArg(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Errorf("EscapeArg(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := EscapeArg("bad\x00"); err == nil {
		t.Fatal("NUL must be rejected")
	}
	if _, err := EscapeArg("bad\x1f"); err == nil {
		t.Fatal("control char must be rejected")
	}
}

func TestEscapeArgs(t *testing.T) {
	got, err := EscapeArgs([]string{"node", "my file.js", "--port", "3000"})
	if err != nil {
		t.Fatal(err)
	}
	want := `node "my file.js" --port 3000`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
