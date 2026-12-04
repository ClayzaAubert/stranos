package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/stranos/stranos/internal/archive"
)

// NodeManager installs verified Node.js runtimes.
type NodeManager struct {
	Dir     string
	Arch    string
	HTTP    *http.Client
	Runner  Runner
	BaseURL string
}

type nodeRelease struct {
	Version string      `json:"version"`
	LTS     interface{} `json:"lts"`
	Files   []string    `json:"files"`
}

// Ensure makes the given major version available and returns its link path.
func (n *NodeManager) Ensure(ctx context.Context, major string) (string, error) {
	maj, err := strconv.Atoi(major)
	if err != nil || maj < 18 || maj > 30 {
		return "", fmt.Errorf("unsupported node major %q", major)
	}
	if n.Dir == "" {
		n.Dir = "/opt/stranos/node"
	}
	if n.HTTP == nil {
		n.HTTP = &http.Client{Timeout: 5 * time.Minute}
	}
	if n.BaseURL == "" {
		n.BaseURL = "https://nodejs.org"
	}
	link := filepath.Join(n.Dir, major)
	if resolved, err := filepath.EvalSymlinks(link); err == nil {
		if fi, err := os.Stat(resolved); err == nil && fi.IsDir() {
			return link, nil
		}
	}
	rel, err := n.resolve(ctx, major)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(n.Dir, 0o755); err != nil {
		return "", err
	}
	arch := "x64"
	if n.Arch == "arm64" {
		arch = "arm64"
	}
	file := fmt.Sprintf("node-%s-linux-%s.tar.gz", rel.Version, arch)
	sha, err := n.checksum(ctx, rel.Version, file)
	if err != nil {
		return "", err
	}
	tmpDir, err := os.MkdirTemp(n.Dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	tarPath := filepath.Join(tmpDir, file)
	if err := n.download(ctx, fmt.Sprintf("%s/dist/%s/%s", n.BaseURL, rel.Version, file), tarPath, sha); err != nil {
		return "", err
	}
	extractDir := filepath.Join(tmpDir, "x")
	if _, err := archive.Extract(tarPath, extractDir, archive.DefaultLimits(4096)); err != nil {
		return "", fmt.Errorf("extract node: %w", err)
	}
	final := filepath.Join(n.Dir, rel.Version)
	_ = os.RemoveAll(final)
	src := filepath.Join(extractDir, "node-"+rel.Version+"-linux-"+arch)
	if err := os.Rename(src, final); err != nil {
		return "", fmt.Errorf("install node: %w", err)
	}
	tmpLink := link + ".tmp"
	_ = os.Remove(tmpLink)
	if err := os.Symlink(rel.Version, tmpLink); err != nil {
		return "", err
	}
	if err := os.Rename(tmpLink, link); err != nil {
		return "", err
	}
	return link, nil
}

func (n *NodeManager) resolve(ctx context.Context, major string) (*nodeRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.BaseURL+"/dist/index.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("node index: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("node index: status %d", resp.StatusCode)
	}
	var all []nodeRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&all); err != nil {
		return nil, err
	}
	prefix := "v" + major + "."
	for i := range all {
		if strings.HasPrefix(all[i].Version, prefix) {
			if b, ok := all[i].LTS.(bool); ok && b {
				return &all[i], nil
			}
		}
	}
	return nil, fmt.Errorf("no LTS release for node %s", major)
}

func (n *NodeManager) checksum(ctx context.Context, version, file string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/dist/%s/SHASUMS256.txt", n.BaseURL, version), nil)
	if err != nil {
		return "", err
	}
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("checksums: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums: status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == file {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum for %s not found", file)
}

func (n *NodeManager) download(ctx context.Context, url, dst, wantSHA string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("download node: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download node: status %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 512<<20)); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, wantSHA) {
		return errors.New("node tarball checksum mismatch")
	}
	return nil
}
