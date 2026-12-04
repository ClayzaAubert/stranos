package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/stranos/stranos/internal/agentclient"
	"github.com/stranos/stranos/internal/config"
	"github.com/stranos/stranos/internal/crypto"
	"github.com/stranos/stranos/internal/store"
)

const defaultReleaseBase = "https://github.com/stranos/stranos/releases/download"

func dispatch() error {
	if len(os.Args) < 2 {
		return run()
	}
	switch os.Args[1] {
	case "serve":
		return run()
	case "migrate":
		return cmdMigrate()
	case "doctor":
		return cmdDoctor()
	case "upgrade":
		return cmdUpgrade(os.Args[2:])
	case "uninstall":
		return cmdUninstall(os.Args[2:])
	case "rotate-keys":
		return cmdRotateKeys(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", os.Args[1])
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `stranos %s

Usage:
  stranos [serve]                 run the control plane
  stranos migrate                 apply database migrations and exit
  stranos doctor                  check configuration, database, agent, DNS, disk
  stranos upgrade --version vX.Y.Z [--arch amd64|arm64] [--no-restart]
  stranos rotate-keys [--env-file PATH] [--no-restart]
  stranos uninstall [--purge] [--dashboard-domain FQDN]
  stranos version

`, version)
}

func openConfigAndStore(ctx context.Context) (*config.Config, *store.Store, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(ctx, cfg.DBDSN, cfg.DBMaxOpen, cfg.DBMaxIdle)
	if err != nil {
		return nil, nil, err
	}
	return cfg, st, nil
}

func cmdMigrate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg, st, err := openConfigAndStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if !cfg.DBAutoMigrate {
		fmt.Println("DB_AUTO_MIGRATE=false; running migrations explicitly")
	}
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	fmt.Println("migrations applied")
	return nil
}

type checkResult struct {
	name string
	ok   bool
	warn bool
	msg  string
}

func cmdDoctor() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var results []checkResult
	add := func(name string, ok, warn bool, msg string) {
		results = append(results, checkResult{name: name, ok: ok, warn: warn, msg: msg})
	}

	cfg, err := config.Load()
	if err != nil {
		add("config", false, false, err.Error())
		printChecks(results)
		return errors.New("configuration invalid")
	}
	add("config", true, false, cfg.Env+" environment, arch "+cfg.TargetArch)

	st, err := store.Open(ctx, cfg.DBDSN, cfg.DBMaxOpen, cfg.DBMaxIdle)
	if err != nil {
		add("database", false, false, err.Error())
	} else {
		defer st.Close()
		if err := st.Ping(ctx); err != nil {
			add("database", false, false, err.Error())
		} else {
			add("database", true, false, "connected")
		}
	}

	ag := agentclient.New(cfg.AgentSocket)
	agentCtx, agentCancel := context.WithTimeout(ctx, 3*time.Second)
	if health, err := ag.Health(agentCtx); err != nil {
		add("agent", false, false, err.Error())
	} else {
		add("agent", true, false, fmt.Sprintf("version %s", health.Version))
	}
	agentCancel()

	for _, d := range []struct{ name, path string }{
		{"data dir", cfg.DataDir},
		{"staging dir", cfg.StagingDir},
		{"build logs", cfg.BuildLogDir},
		{"apps root", cfg.AppsRoot},
		{"env dir", cfg.EnvDir},
		{"caddy snippets", cfg.CaddySnippetsDir},
	} {
		if info, err := os.Stat(d.path); err != nil {
			add(d.name, false, false, d.path+": "+err.Error())
		} else if !info.IsDir() {
			add(d.name, false, false, d.path+" is not a directory")
		} else {
			add(d.name, true, false, d.path)
		}
	}

	if free, err := freeBytes(cfg.DataDir); err == nil {
		gb := free / (1 << 30)
		if gb < 1 {
			add("disk", false, false, fmt.Sprintf("%d MB free", free/(1<<20)))
		} else if gb < 5 {
			add("disk", true, true, fmt.Sprintf("%d GB free", gb))
		} else {
			add("disk", true, false, fmt.Sprintf("%d GB free", gb))
		}
	} else {
		add("disk", false, true, err.Error())
	}

	if cfg.PublicIP != "" {
		for _, host := range []string{cfg.DashboardDomain, "test." + cfg.AppsDomain} {
			ok, msg := checkDNS(ctx, host, cfg.PublicIP)
			add("dns "+host, ok, !ok, msg)
		}
	}
	if cfg.Env != "development" {
		if err := checkTLS(ctx, cfg.DashboardDomain); err != nil {
			add("tls", false, true, cfg.DashboardDomain+": "+err.Error())
		} else {
			add("tls", true, false, cfg.DashboardDomain)
		}
	}

	if st != nil {
		projects, err := st.ListActiveProjects(ctx)
		if err != nil {
			add("projects", false, true, err.Error())
		} else {
			bad := 0
			for _, pr := range projects {
				if pr.ActiveReleaseID == nil {
					continue
				}
				link := filepath.Join(cfg.AppsRoot, pr.ID, "current")
				target, err := os.Readlink(link)
				if err != nil {
					bad++
					continue
				}
				if filepath.Base(target) != *pr.ActiveReleaseID {
					bad++
				}
			}
			if bad > 0 {
				add("projects", false, true, fmt.Sprintf("%d of %d active symlinks do not match the database", bad, len(projects)))
			} else {
				add("projects", true, false, fmt.Sprintf("%d active projects", len(projects)))
			}
		}
	}

	for _, tool := range []string{"caddy", "node", "mariadb"} {
		if path, err := exec.LookPath(tool); err != nil {
			add(tool, false, true, "not found in PATH")
		} else {
			add(tool, true, false, path)
		}
	}

	printChecks(results)
	failed := false
	for _, r := range results {
		if !r.ok && !r.warn {
			failed = true
		}
	}
	if failed {
		return errors.New("one or more checks failed")
	}
	return nil
}

func printChecks(results []checkResult) {
	for _, r := range results {
		status := "ok"
		if !r.ok {
			status = "fail"
			if r.warn {
				status = "warn"
			}
		}
		fmt.Printf("[%s] %s: %s\n", status, r.name, r.msg)
	}
}

func freeBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}

func checkDNS(ctx context.Context, host, want string) (bool, string) {
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(lookupCtx, host)
	if err != nil {
		return false, err.Error()
	}
	for _, ip := range ips {
		if ip == want {
			return true, host + " -> " + want
		}
	}
	return false, host + " resolves to " + strings.Join(ips, ", ") + ", expected " + want
}

func checkTLS(ctx context.Context, host string) error {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(host, "443"), &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: host,
	})
	if err != nil {
		return err
	}
	return conn.Close()
}

func cmdUpgrade(args []string) error {
	ver, arch, base, restart := "", runtime.GOARCH, os.Getenv("STRANOS_BASE_URL"), true
	if base == "" {
		base = defaultReleaseBase
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--version":
			if i+1 >= len(args) {
				return errors.New("--version requires a value")
			}
			ver = args[i+1]
			i++
		case "--arch":
			if i+1 >= len(args) {
				return errors.New("--arch requires a value")
			}
			arch = args[i+1]
			i++
		case "--base-url":
			if i+1 >= len(args) {
				return errors.New("--base-url requires a value")
			}
			base = args[i+1]
			i++
		case "--no-restart":
			restart = false
		default:
			return fmt.Errorf("unknown flag %q", args[i])
		}
	}
	if !strings.HasPrefix(ver, "v") {
		return errors.New("--version vX.Y.Z is required")
	}
	if arch != "amd64" && arch != "arm64" {
		return errors.New("--arch must be amd64 or arm64")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "stranos-upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	client := &http.Client{Timeout: 5 * time.Minute}
	for _, name := range []string{"stranos", "stranos-agent"} {
		url := fmt.Sprintf("%s/%s/%s_%s_linux_%s.tar.gz", strings.TrimRight(base, "/"), ver, name, strings.TrimPrefix(ver, "v"), arch)
		fmt.Println("downloading", url)
		archivePath := filepath.Join(dir, name+".tar.gz")
		if err := download(ctx, client, url, archivePath); err != nil {
			return err
		}
		sum, err := downloadText(ctx, client, url+".sha256")
		if err != nil {
			return fmt.Errorf("checksum for %s: %w", name, err)
		}
		want := strings.Fields(sum)
		if len(want) == 0 || len(want[0]) != 64 {
			return fmt.Errorf("invalid checksum file for %s", name)
		}
		if err := verifySHA256(archivePath, want[0]); err != nil {
			return err
		}
		binPath := filepath.Join(dir, name)
		if err := extractBinary(archivePath, name, binPath); err != nil {
			return err
		}
		if err := installFile(binPath, filepath.Join("/usr/local/bin", name), 0755); err != nil {
			return err
		}
		fmt.Println("installed", name, ver)
	}
	if restart {
		runSystemctl("restart", "stranos-agent")
		runSystemctl("restart", "stranos")
	}
	fmt.Println("upgrade complete")
	return nil
}

func download(ctx context.Context, client *http.Client, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 512<<20)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func downloadText(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return string(b), err
}

func verifySHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("checksum mismatch: got %s want %s", got, want)
	}
	return nil
}

func extractBinary(archivePath, name, dest string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) != name || h.Typeflag != tar.TypeReg {
			continue
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 256<<20)); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
	return fmt.Errorf("%s not found in archive", name)
}

func installFile(src, dest string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dest + ".new"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func runSystemctl(args ...string) {
	cmd := exec.Command("systemctl", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Printf("systemctl %s: %v (%s)\n", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
}

func cmdRotateKeys(args []string) error {
	envFile := env("STRANOS_ENV_FILE", "/etc/stranos/stranos.env")
	restart := true
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--env-file":
			if i+1 >= len(args) {
				return errors.New("--env-file requires a value")
			}
			envFile = args[i+1]
			i++
		case "--no-restart":
			restart = false
		default:
			return fmt.Errorf("unknown flag %q", args[i])
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg, st, err := openConfigAndStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	oldKey, err := crypto.ParseKey(cfg.EncryptionKey)
	if err != nil {
		return err
	}
	var prevKey *crypto.Key
	if cfg.EncryptionKeyPrev != "" {
		if k, err := crypto.ParseKey(cfg.EncryptionKeyPrev); err == nil {
			prevKey = &k
		}
	}
	newRaw := make([]byte, 32)
	if _, err := rand.Read(newRaw); err != nil {
		return err
	}
	newEncoded := base64.StdEncoding.EncodeToString(newRaw)
	newKey, err := crypto.ParseKey(newEncoded)
	if err != nil {
		return err
	}
	decrypt := func(data, aad []byte) ([]byte, error) {
		plain, err := oldKey.Decrypt(data, aad)
		if err != nil && prevKey != nil {
			plain, err = prevKey.Decrypt(data, aad)
		}
		return plain, err
	}

	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := rotateEnv(ctx, tx, decrypt, newKey); err != nil {
		return err
	}
	if err := rotateTokens(ctx, tx, decrypt, newKey); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := updateEnvFile(envFile, cfg.EncryptionKey, newEncoded); err != nil {
		return fmt.Errorf("database rotated but %s not updated: %w", envFile, err)
	}
	fmt.Println("encryption keys rotated; old key kept as ENCRYPTION_KEY_PREV")
	if restart {
		runSystemctl("restart", "stranos")
	}
	return nil
}

func rotateEnv(ctx context.Context, tx *sql.Tx, decrypt func([]byte, []byte) ([]byte, error), newKey crypto.Key) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id, key_name, target, value_enc FROM env_vars`)
	if err != nil {
		return err
	}
	type row struct {
		projectID, key, target string
		enc                    []byte
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.projectID, &r.key, &r.target, &r.enc); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range list {
		aad := []byte(r.projectID + "\x00" + r.key + "\x00" + r.target)
		plain, err := decrypt(r.enc, aad)
		if err != nil {
			return fmt.Errorf("decrypt env %s/%s: %w", r.projectID, r.key, err)
		}
		enc, err := newKey.Encrypt(plain, aad)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE env_vars SET value_enc=? WHERE project_id=? AND key_name=? AND target=?`,
			enc, r.projectID, r.key, r.target); err != nil {
			return err
		}
	}
	return nil
}

func rotateTokens(ctx context.Context, tx *sql.Tx, decrypt func([]byte, []byte) ([]byte, error), newKey crypto.Key) error {
	rows, err := tx.QueryContext(ctx, `SELECT token_hash, gh_access_enc, gh_refresh_enc FROM sessions
		WHERE gh_access_enc IS NOT NULL OR gh_refresh_enc IS NOT NULL`)
	if err != nil {
		return err
	}
	type row struct {
		hash    []byte
		access  []byte
		refresh []byte
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.hash, &r.access, &r.refresh); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range list {
		var access, refresh []byte
		var err error
		if len(r.access) > 0 {
			var plain []byte
			plain, err = decrypt(r.access, r.hash)
			if err != nil {
				return fmt.Errorf("decrypt access token: %w", err)
			}
			access, err = newKey.Encrypt(plain, r.hash)
			if err != nil {
				return err
			}
		}
		if len(r.refresh) > 0 {
			var plain []byte
			plain, err = decrypt(r.refresh, r.hash)
			if err != nil {
				return fmt.Errorf("decrypt refresh token: %w", err)
			}
			refresh, err = newKey.Encrypt(plain, r.hash)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET gh_access_enc=?, gh_refresh_enc=? WHERE token_hash=?`,
			access, refresh, r.hash); err != nil {
			return err
		}
	}
	return nil
}

func updateEnvFile(path, oldKey, newKey string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	seenKey, seenPrev := false, false
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "ENCRYPTION_KEY="):
			lines[i] = "ENCRYPTION_KEY=" + newKey
			seenKey = true
		case strings.HasPrefix(line, "ENCRYPTION_KEY_PREV="):
			lines[i] = "ENCRYPTION_KEY_PREV=" + oldKey
			seenPrev = true
		}
	}
	if !seenKey {
		lines = append(lines, "ENCRYPTION_KEY="+newKey)
	}
	if !seenPrev {
		lines = append(lines, "ENCRYPTION_KEY_PREV="+oldKey)
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), info.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Chmod(tmp, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func cmdUninstall(args []string) error {
	purge, assumeYes, dashboard := false, false, ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--purge":
			purge = true
		case "--yes":
			assumeYes = true
		case "--dashboard-domain":
			if i+1 >= len(args) {
				return errors.New("--dashboard-domain requires a value")
			}
			dashboard = args[i+1]
			i++
		default:
			return fmt.Errorf("unknown flag %q", args[i])
		}
	}
	if dashboard == "" {
		dashboard = readEnvValue(env("STRANOS_ENV_FILE", "/etc/stranos/stranos.env"), "DASHBOARD_DOMAIN")
	}
	if dashboard == "" {
		return errors.New("dashboard domain unknown; pass --dashboard-domain")
	}
	fmt.Printf("This removes Stranos services, binaries, and Caddy snippets")
	if purge {
		fmt.Printf(" and deletes the database, /srv/apps, /etc/stranos, and /var/lib/stranos")
	}
	fmt.Println(".")
	if !assumeYes {
		fmt.Printf("Type the dashboard domain (%s) to confirm: ", dashboard)
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			return err
		}
		if strings.TrimSpace(line) != dashboard {
			return errors.New("confirmation did not match; aborted")
		}
	}

	units, _ := filepath.Glob("/etc/systemd/system/app-*.service")
	for _, unit := range units {
		name := strings.TrimSuffix(filepath.Base(unit), ".service")
		runSystemctl("stop", name)
		runSystemctl("disable", name)
		_ = os.Remove(unit)
	}
	runSystemctl("stop", "stranos")
	runSystemctl("stop", "stranos-agent")
	runSystemctl("disable", "stranos")
	runSystemctl("disable", "stranos-agent")
	runSystemctl("disable", "--now", "stranos-backup.timer")
	for _, unit := range []string{"stranos", "stranos-agent", "stranos-backup.service", "stranos-backup.timer"} {
		_ = os.Remove("/etc/systemd/system/" + unit)
	}
	runSystemctl("daemon-reload")

	snippets, _ := filepath.Glob("/etc/caddy/apps.d/*.caddy")
	for _, s := range snippets {
		_ = os.Remove(s)
	}
	runSystemctl("reload-or-restart", "caddy")

	for _, bin := range []string{"stranos", "stranos-agent", "stranos-backup"} {
		_ = os.Remove("/usr/local/bin/" + bin)
	}

	if purge {
		if err := dropDatabase(); err != nil {
			fmt.Println("drop database:", err)
		}
		for _, dir := range []string{"/srv/apps", "/etc/stranos", "/var/lib/stranos", "/var/backups/stranos", "/opt/stranos"} {
			if err := os.RemoveAll(dir); err != nil {
				fmt.Println("remove", dir, err)
			}
		}
	}
	fmt.Println("uninstall complete")
	return nil
}

func dropDatabase() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "mariadb", "-e", "DROP DATABASE IF EXISTS stranos; DROP USER IF EXISTS 'stranos'@'localhost';")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func readEnvValue(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	prefix := key + "="
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, prefix) {
			return strings.Trim(strings.TrimPrefix(line, prefix), `"'`)
		}
	}
	return ""
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
