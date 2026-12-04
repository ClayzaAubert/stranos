package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name string
	typ  byte
	body string
	link string
	mode int64
}

func build(t *testing.T, entries []entry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: e.mode, Size: int64(len(e.body)), Linkname: e.link}
		if typ == tar.TypeDir {
			h.Mode = 0o755
		}
		if typ != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "a.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractValid(t *testing.T) {
	ar := build(t, []entry{
		{name: "manifest.json", body: `{}`},
		{name: "app/index.js", body: "console.log(1)", mode: 0o644},
		{name: "app/bin/run", body: "#!/bin/sh", mode: 0o755},
		{name: "app/link", typ: tar.TypeSymlink, link: "index.js"},
		{name: "empty", typ: tar.TypeDir},
	})
	dest := filepath.Join(t.TempDir(), "out")
	res, err := Extract(ar, dest, DefaultLimits(16))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if res.Files != 3 {
		t.Fatalf("files = %d, want 3", res.Files)
	}
	if _, err := os.Stat(filepath.Join(dest, "app", "index.js")); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dest, "app", "bin", "run"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
	target, err := os.Readlink(filepath.Join(dest, "app", "link"))
	if err != nil || target != "index.js" {
		t.Fatalf("link = %q err=%v", target, err)
	}
}

func TestExtractRejects(t *testing.T) {
	cases := []struct {
		name    string
		entries []entry
		want    string
	}{
		{"traversal", []entry{{name: "../evil", body: "x"}}, "path traversal"},
		{"nested traversal", []entry{{name: "app/../../evil", body: "x"}}, "path traversal"},
		{"absolute", []entry{{name: "/etc/passwd", body: "x"}}, "absolute path"},
		{"backslash absolute", []entry{{name: `\etc\passwd`, body: "x"}}, "absolute path"},
		{"hardlink", []entry{{name: "a", typ: tar.TypeLink, link: "b"}}, "hardlink"},
		{"symlink escape", []entry{{name: "app/link", typ: tar.TypeSymlink, link: "../../etc/passwd"}}, "escapes archive root"},
		{"symlink absolute", []entry{{name: "app/link", typ: tar.TypeSymlink, link: "/etc/passwd"}}, "absolute symlink"},
		{"device", []entry{{name: "dev", typ: tar.TypeChar}}, "unsupported entry"},
		{"duplicate", []entry{{name: "a", body: "1"}, {name: "a", body: "2"}}, "duplicate"},
		{"empty name", []entry{{name: "", body: "x"}}, "empty or invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ar := build(t, tc.entries)
			_, err := Extract(ar, filepath.Join(t.TempDir(), "out"), DefaultLimits(16))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestExtractLimits(t *testing.T) {
	ar := build(t, []entry{{name: "big", body: strings.Repeat("a", 2048)}})
	lim := DefaultLimits(1)
	lim.MaxBytes = 1024
	if _, err := Extract(ar, filepath.Join(t.TempDir(), "out"), lim); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("err = %v", err)
	}

	ar2 := build(t, []entry{{name: "a", body: "1"}, {name: "b", body: "2"}})
	lim2 := DefaultLimits(1)
	lim2.MaxFiles = 1
	if _, err := Extract(ar2, filepath.Join(t.TempDir(), "out2"), lim2); err == nil || !strings.Contains(err.Error(), "too many files") {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractRejectsShortRead(t *testing.T) {
	// Declare a size larger than the body; tar reader must fail.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	h := &tar.Header{Name: "a", Typeflag: tar.TypeReg, Mode: 0o644, Size: 10}
	if err := tw.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("short")); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	p := filepath.Join(t.TempDir(), "bad.tar.gz")
	_ = os.WriteFile(p, buf.Bytes(), 0o600)
	if _, err := Extract(p, filepath.Join(t.TempDir(), "out"), DefaultLimits(1)); err == nil {
		t.Fatal("expected error")
	}
}

func TestReadManifest(t *testing.T) {
	dir := t.TempDir()
	valid := `{"schema":1,"framework":"nuxt","runtime":{"kind":"node","node":"22","cmd":["node",".output/server/index.mjs"]},"health":{"path":"/","timeout_s":30},"build":{"sha":"abc","ref":"refs/heads/main","built_at":"2026-01-01T00:00:00Z","arch":"amd64"}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _, err := ReadManifest(dir, "amd64", 64<<10)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if m.Runtime.Kind != "node" || m.Runtime.Node != "22" {
		t.Fatalf("manifest = %+v", m)
	}

	cases := map[string]string{
		"schema":   `{"schema":2,"runtime":{"kind":"static","static":{"dir":"."}}}`,
		"kind":     `{"schema":1,"runtime":{"kind":"docker"}}`,
		"absolute": `{"schema":1,"runtime":{"kind":"binary","cmd":["/bin/sh"]}}`,
		"escape":   `{"schema":1,"runtime":{"kind":"binary","cmd":["../run"]}}`,
		"arch":     `{"schema":1,"runtime":{"kind":"static","static":{"dir":"."}},"build":{"arch":"arm64"}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := ReadManifest(d, "amd64", 64<<10); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	if _, _, err := ReadManifest(t.TempDir(), "amd64", 64<<10); err == nil {
		t.Fatal("expected missing manifest error")
	}
}

func FuzzExtract(f *testing.F) {
	f.Add([]byte("not a tar"), "amd64", int64(16))
	f.Add([]byte{}, "amd64", int64(1))
	f.Fuzz(func(t *testing.T, data []byte, arch string, maxMB int64) {
		if maxMB <= 0 || maxMB > 64 {
			maxMB = 16
		}
		p := filepath.Join(t.TempDir(), "fuzz.tar.gz")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(t.TempDir(), "out")
		_, _ = Extract(p, dest, DefaultLimits(maxMB))
		_, _, _ = ReadManifest(dest, arch, 64<<10)
	})
}
