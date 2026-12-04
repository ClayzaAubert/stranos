// Package archive safely extracts build artifacts and validates manifests.
package archive

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Limits bounds extraction.
type Limits struct {
	MaxBytes         int64
	MaxFiles         int
	MaxDepth         int
	MaxNameLen       int
	MaxManifestBytes int64
}

// DefaultLimits returns sane defaults matching docs/07.
func DefaultLimits(maxMB int64) Limits {
	return Limits{
		MaxBytes:         maxMB * 1024 * 1024,
		MaxFiles:         100000,
		MaxDepth:         64,
		MaxNameLen:       255,
		MaxManifestBytes: 64 * 1024,
	}
}

// Result reports what was extracted.
type Result struct {
	Files int
	Bytes int64
}

// Extract unpacks a .tar.gz into dest (which must be empty or absent).
func Extract(archivePath, dest string, lim Limits) (Result, error) {
	var res Result
	if lim.MaxBytes <= 0 {
		lim = DefaultLimits(1024)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return res, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return res, fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return res, err
	}

	type link struct{ name, target string }
	var links []link
	seen := map[string]bool{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return res, fmt.Errorf("tar: %w", err)
		}
		name, err := safeName(hdr.Name, lim)
		if err != nil {
			return res, err
		}
		if seen[name] {
			return res, fmt.Errorf("duplicate entry %q", name)
		}
		seen[name] = true

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(filepath.Join(dest, filepath.FromSlash(name)), 0o755); err != nil {
				return res, err
			}
		case tar.TypeReg:
			res.Files++
			if res.Files > lim.MaxFiles {
				return res, errors.New("too many files")
			}
			if hdr.Size < 0 || res.Bytes+hdr.Size > lim.MaxBytes {
				return res, errors.New("extracted size limit exceeded")
			}
			if err := writeFile(dest, name, tr, hdr.Size, hdr.Mode); err != nil {
				return res, err
			}
			res.Bytes += hdr.Size
		case tar.TypeSymlink:
			if err := checkLink(name, hdr.Linkname); err != nil {
				return res, err
			}
			links = append(links, link{name: name, target: hdr.Linkname})
		case tar.TypeLink:
			return res, fmt.Errorf("hardlink %q not allowed", name)
		default:
			return res, fmt.Errorf("unsupported entry type %q for %q", string(hdr.Typeflag), name)
		}
	}

	// Symlinks are created last so no regular file can be written through one.
	for _, l := range links {
		target := filepath.Join(dest, filepath.FromSlash(l.name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return res, err
		}
		if err := os.Symlink(l.target, target); err != nil {
			return res, fmt.Errorf("symlink %q: %w", l.name, err)
		}
	}
	return res, nil
}

func safeName(name string, lim Limits) (string, error) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", errors.New("empty or invalid entry name")
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) || filepath.IsAbs(name) {
		return "", fmt.Errorf("absolute path %q", name)
	}
	clean := path.Clean(strings.ReplaceAll(name, `\`, "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("path traversal %q", name)
	}
	parts := strings.Split(clean, "/")
	if len(parts)-1 > lim.MaxDepth {
		return "", fmt.Errorf("path too deep %q", name)
	}
	for _, p := range parts {
		if p == "" {
			return "", fmt.Errorf("invalid segment in %q", name)
		}
		if len(p) > lim.MaxNameLen {
			return "", fmt.Errorf("file name too long %q", p)
		}
	}
	return clean, nil
}

func writeFile(root, name string, r io.Reader, size int64, mode int64) error {
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	fm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		fm = 0o755
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_EXCL | syscall.O_NOFOLLOW
	f, err := os.OpenFile(p, flags, fm)
	if err != nil {
		return err
	}
	n, err := io.CopyN(f, r, size)
	cerr := f.Close()
	if err != nil {
		return fmt.Errorf("write %q: %w", name, err)
	}
	if cerr != nil {
		return cerr
	}
	if n != size {
		return fmt.Errorf("short write for %q", name)
	}
	return nil
}

func checkLink(name, target string) error {
	if target == "" || strings.ContainsRune(target, 0) {
		return fmt.Errorf("invalid symlink target for %q", name)
	}
	if path.IsAbs(target) || filepath.IsAbs(target) {
		return fmt.Errorf("absolute symlink target for %q", name)
	}
	resolved := path.Clean(path.Join(path.Dir(name), target))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("symlink %q escapes archive root", name)
	}
	return nil
}

// StaticConfig describes a static site.
type StaticConfig struct {
	Dir string `json:"dir"`
	SPA bool   `json:"spa"`
}

// Runtime describes how to start an app.
type Runtime struct {
	Kind   string        `json:"kind"`
	Node   string        `json:"node"`
	Cmd    []string      `json:"cmd"`
	Static *StaticConfig `json:"static"`
}

// Health describes readiness probing.
type Health struct {
	Path     string `json:"path"`
	TimeoutS int    `json:"timeout_s"`
}

// BuildInfo records build provenance.
type BuildInfo struct {
	SHA     string `json:"sha"`
	Ref     string `json:"ref"`
	BuiltAt string `json:"built_at"`
	Arch    string `json:"arch"`
}

// Manifest is schema 1 of the artifact manifest.
type Manifest struct {
	Schema    int           `json:"schema"`
	Framework string        `json:"framework"`
	Runtime   Runtime       `json:"runtime"`
	Static    *StaticConfig `json:"static"`
	Health    Health        `json:"health"`
	Build     BuildInfo     `json:"build"`
}

// ReadManifest loads and validates manifest.json in dir.
func ReadManifest(dir, targetArch string, maxBytes int64) (*Manifest, []byte, error) {
	p := filepath.Join(dir, "manifest.json")
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, fmt.Errorf("manifest.json missing")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, nil, errors.New("manifest.json too large")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, fmt.Errorf("manifest.json invalid: %w", err)
	}
	if err := m.Validate(targetArch); err != nil {
		return nil, nil, err
	}
	return &m, raw, nil
}

// Validate checks manifest invariants.
func (m *Manifest) Validate(targetArch string) error {
	if m.Schema != 1 {
		return errors.New("unsupported manifest schema")
	}
	if m.Health.TimeoutS < 0 || m.Health.TimeoutS > 300 {
		return errors.New("invalid health timeout")
	}
	if m.Health.Path == "" {
		m.Health.Path = "/"
	}
	if !strings.HasPrefix(m.Health.Path, "/") || strings.Contains(m.Health.Path, "..") || strings.ContainsAny(m.Health.Path, "\r\n") {
		return errors.New("invalid health path")
	}
	if m.Build.Arch != "" && targetArch != "" && m.Build.Arch != targetArch {
		return fmt.Errorf("artifact built for %s, server is %s", m.Build.Arch, targetArch)
	}
	switch m.Runtime.Kind {
	case "node":
		if m.Runtime.Node == "" {
			return errors.New("runtime.node required")
		}
		if len(m.Runtime.Cmd) == 0 {
			return errors.New("runtime.cmd required")
		}
		if m.Runtime.Cmd[0] != "node" {
			if err := checkCmdPath(m.Runtime.Cmd[0]); err != nil {
				return err
			}
		}
	case "binary":
		if len(m.Runtime.Cmd) == 0 {
			return errors.New("runtime.cmd required")
		}
		if err := checkCmdPath(m.Runtime.Cmd[0]); err != nil {
			return err
		}
	case "static":
		s := m.Runtime.Static
		if s == nil {
			s = m.Static
		}
		if s == nil {
			return errors.New("static config required")
		}
		if err := checkStaticDir(s.Dir); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported runtime kind %q", m.Runtime.Kind)
	}
	for i, arg := range m.Runtime.Cmd {
		if len(arg) > 1024 || strings.ContainsRune(arg, 0) || strings.ContainsAny(arg, "\r\n") {
			return fmt.Errorf("invalid cmd argument %d", i)
		}
		if err := checkCmdPath(arg); err != nil {
			return err
		}
	}
	return nil
}

func checkCmdPath(p string) error {
	if p == "" {
		return errors.New("empty command path")
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.IsAbs(p) {
		return fmt.Errorf("absolute command path %q not allowed", p)
	}
	clean := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("command path escapes release %q", p)
	}
	return nil
}

func checkStaticDir(d string) error {
	if d == "" {
		d = "."
	}
	if path.IsAbs(d) {
		return errors.New("static dir must be relative")
	}
	clean := path.Clean(d)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.New("static dir escapes release")
	}
	return nil
}

// StaticConfigOf returns the effective static config.
func (m *Manifest) StaticConfigOf() *StaticConfig {
	if m.Runtime.Static != nil {
		return m.Runtime.Static
	}
	return m.Static
}
