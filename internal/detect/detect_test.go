package detect

import (
	"strings"
	"testing"
)

func TestDetectGo(t *testing.T) {
	d, ok := Detect(Files{"go.mod": []byte("module x\n\ngo 1.23\n"), "main.go": []byte("package main\n")}, Options{})
	if !ok {
		t.Fatal("not detected")
	}
	if d.Framework != "go" || d.RuntimeKind != "binary" || d.OutputDir != "app" {
		t.Fatalf("detection = %+v", d)
	}
	if d.NodeVersion != "" || d.PackageManager != "" {
		t.Fatalf("unexpected node settings: %+v", d)
	}
}

func TestDetectNext(t *testing.T) {
	files := Files{
		"package.json":   []byte(`{"dependencies":{"next":"14.2.0","react":"18"},"scripts":{"build":"next build"}}`),
		"pnpm-lock.yaml": []byte("lockfileVersion: 9"),
		"next.config.js": []byte("module.exports = {}"),
	}
	d, ok := Detect(files, Options{})
	if !ok || d.Framework != "nextjs" || d.RuntimeKind != "node" {
		t.Fatalf("detection = %+v ok=%v", d, ok)
	}
	if d.PackageManager != "pnpm" || d.InstallCommand != "pnpm install --frozen-lockfile" || d.BuildCommand != "pnpm run build" {
		t.Fatalf("commands = %+v", d)
	}
	if len(d.Warnings) == 0 || !strings.Contains(d.Warnings[0], "standalone") {
		t.Fatalf("warnings = %v", d.Warnings)
	}

	files["next.config.mjs"] = []byte(`export default { output: "standalone" }`)
	d, _ = Detect(files, Options{})
	if len(d.Warnings) != 0 {
		t.Fatalf("warnings = %v", d.Warnings)
	}
}

func TestDetectNuxt(t *testing.T) {
	d, ok := Detect(Files{
		"package.json": []byte(`{"devDependencies":{"nuxt":"^3.14.0"},"scripts":{"build":"nuxt build"}}`),
		".nvmrc":       []byte("20\n"),
	}, Options{})
	if !ok || d.Framework != "nuxt" || d.OutputDir != ".output" {
		t.Fatalf("detection = %+v ok=%v", d, ok)
	}
	if d.NodeVersion != "20" {
		t.Fatalf("node = %q", d.NodeVersion)
	}
}

func TestDetectStaticSPA(t *testing.T) {
	d, ok := Detect(Files{
		"package.json":    []byte(`{"devDependencies":{"vite":"^5"},"scripts":{"build":"vite build"}}`),
		"dist/index.html": []byte("<html></html>"),
		"yarn.lock":       []byte(""),
	}, Options{})
	if !ok || d.Framework != "static" || d.RuntimeKind != "static" {
		t.Fatalf("detection = %+v ok=%v", d, ok)
	}
	if d.OutputDir != "dist" || d.PackageManager != "yarn" {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectPlainHTML(t *testing.T) {
	d, ok := Detect(Files{"index.html": []byte("<html></html>")}, Options{})
	if !ok || d.Framework != "static" || d.OutputDir != "." {
		t.Fatalf("detection = %+v ok=%v", d, ok)
	}
	if d.InstallCommand != "" || d.BuildCommand != "" {
		t.Fatalf("commands = %+v", d)
	}
}

func TestDetectUnsupported(t *testing.T) {
	if _, ok := Detect(Files{"README.md": []byte("hi")}, Options{}); ok {
		t.Fatal("should not detect")
	}
	if _, ok := Detect(Files{"package.json": []byte(`{"dependencies":{"express":"4"}}`)}, Options{}); ok {
		t.Fatal("plain express should not be detected")
	}
}

func TestDetectNodeOverride(t *testing.T) {
	d, ok := Detect(Files{
		"package.json": []byte(`{"dependencies":{"next":"14"},"engines":{"node":">=18"}}`),
	}, Options{NodeVersionOverride: "20.11.0"})
	if !ok || d.NodeVersion != "20" {
		t.Fatalf("detection = %+v ok=%v", d, ok)
	}
	d, _ = Detect(Files{"package.json": []byte(`{"dependencies":{"next":"14"},"engines":{"node":">=18"}}`)}, Options{})
	if d.NodeVersion != "18" {
		t.Fatalf("node = %q", d.NodeVersion)
	}
}

func TestPackageManagerFromLockfiles(t *testing.T) {
	pkg := []byte(`{"dependencies":{"next":"14"},"scripts":{"build":"next build"}}`)
	cases := map[string]string{
		"pnpm-lock.yaml":    "pnpm",
		"yarn.lock":         "yarn",
		"bun.lockb":         "bun",
		"package-lock.json": "npm",
	}
	for lock, want := range cases {
		d, ok := Detect(Files{"package.json": pkg, lock: []byte("")}, Options{})
		if !ok || d.PackageManager != want {
			t.Errorf("%s: got %q ok=%v", lock, d.PackageManager, ok)
		}
	}
}
