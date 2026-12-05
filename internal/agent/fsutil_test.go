package agent

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWithinRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "apps", "demo")
	cases := []struct {
		path string
		ok   bool
	}{
		{root, true},
		{filepath.Join(root, "releases", "01"), true},
		{filepath.Join(root, "..", "demo2"), false},
		{filepath.Join(root, ".."), false},
		{"/", false},
		{root + "2", false},
	}
	for _, tc := range cases {
		err := withinRoot(root, tc.path)
		if (err == nil) != tc.ok {
			t.Fatalf("withinRoot(%q) = %v, want ok=%v", tc.path, err, tc.ok)
		}
	}
}

func TestAtomicWriteReplacesFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "config.env")

	if err := atomicWrite(target, []byte("A=1\nB=2\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "A=1\nB=2\n" {
		t.Fatalf("read = %q, %v", got, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm = %o", perm)
	}

	// The replacement must not leave the previous bytes behind.
	if err := atomicWrite(target, []byte("A=3\n"), 0o600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "A=3\n" {
		t.Fatalf("read after rewrite = %q", got)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".config.env.tmp-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestAtomicWriteCreatesParents(t *testing.T) {
	target := filepath.Join(t.TempDir(), "a", "b", "c", "file")
	if err := atomicWrite(target, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "x" {
		t.Fatalf("read = %q", got)
	}
}

func TestAtomicSymlinkSwap(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "current")
	if got := readCurrent(dir); got != "" {
		t.Fatalf("readCurrent on missing link = %q", got)
	}

	start := time.Now()
	for i := 0; i < 100; i++ {
		id := "release-" + strings.Repeat("0", 2) + string(rune('A'+i%26)) + "-" + time.Now().Format("150405.000000000")
		target := filepath.Join("releases", id)
		if err := atomicSymlink(target, link); err != nil {
			t.Fatalf("swap %d: %v", i, err)
		}
		if got := readCurrent(dir); got != id {
			t.Fatalf("swap %d: current = %q, want %q", i, got, id)
		}
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("100 symlink swaps took %v", elapsed)
	}

	// A rename over the live symlink must leave no temp links behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "current" {
		t.Fatalf("unexpected dir entries: %+v", entries)
	}
}

func TestCopyTreeRejectsUnsafeSymlinks(t *testing.T) {
	cases := []struct {
		name   string
		target string
	}{
		{"absolute", "/etc/passwd"},
		{"escaping parent", "../outside"},
		{"escaping nested", "sub/../../outside"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := t.TempDir()
			dst := filepath.Join(t.TempDir(), "release")
			if err := os.Symlink(tc.target, filepath.Join(src, "link")); err != nil {
				t.Fatal(err)
			}
			err := copyTree(src, dst, os.Getgid())
			if err == nil {
				t.Fatalf("expected unsafe symlink %q to be rejected", tc.target)
			}
			if !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestCopyTreeRejectsSpecialFiles(t *testing.T) {
	src := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	err := copyTree(src, filepath.Join(t.TempDir(), "release"), os.Getgid())
	if err == nil {
		t.Fatal("expected FIFO to be rejected")
	}
	if !strings.Contains(err.Error(), "unsupported file type") {
		t.Fatalf("error = %v", err)
	}
}

func TestCopyTreeCopies(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("copyTree chowns to root; requires root")
	}
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "static", "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "index.html"), []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "static", "css", "app.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(src, "run.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.html", filepath.Join(src, "link.html")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "release")
	if err := copyTree(src, dst, os.Getgid()); err != nil {
		t.Fatalf("copyTree: %v", err)
	}

	if got, _ := os.ReadFile(filepath.Join(dst, "index.html")); string(got) != "<h1>hi</h1>" {
		t.Fatalf("index = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "static", "css", "app.css")); string(got) != "body{}" {
		t.Fatalf("css = %q", got)
	}
	info, err := os.Stat(filepath.Join(dst, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("script lost exec bit: %o", info.Mode().Perm())
	}
	link, err := os.Readlink(filepath.Join(dst, "link.html"))
	if err != nil || link != "index.html" {
		t.Fatalf("symlink = %q, %v", link, err)
	}
}
