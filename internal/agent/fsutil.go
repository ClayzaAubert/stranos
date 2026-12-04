package agent

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// copyTree copies src into dst without following symlinks outside src.
// Ownership is root:<gid>, releases are read-only for the app.
func copyTree(src, dst string, gid int) error {
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return fmt.Errorf("resolve staging: %w", err)
	}
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return fmt.Errorf("staging is not a directory")
	}
	count := 0
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		count++
		if count > 200000 {
			return errors.New("too many entries")
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if path.IsAbs(target) || filepath.IsAbs(target) {
				return fmt.Errorf("absolute symlink %q", rel)
			}
			resolved := path.Clean(path.Join(path.Dir(filepath.ToSlash(rel)), filepath.ToSlash(target)))
			if resolved == ".." || strings.HasPrefix(resolved, "../") {
				return fmt.Errorf("symlink %q escapes release", rel)
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(target, out); err != nil {
				return err
			}
			return os.Lchown(out, 0, gid)
		case d.IsDir():
			if rel == "." {
				return nil
			}
			if err := os.Mkdir(out, 0o750); err != nil && !os.IsExist(err) {
				return err
			}
			if err := os.Chown(out, 0, gid); err != nil {
				return err
			}
			return os.Chmod(out, 0o750)
		case info.Mode().IsRegular():
			if err := copyFile(p, out, info.Mode()); err != nil {
				return err
			}
			return os.Chown(out, 0, gid)
		default:
			return fmt.Errorf("unsupported file type %q", rel)
		}
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if mode&0o111 != 0 {
		return os.Chmod(dst, 0o755)
	}
	return os.Chmod(dst, 0o644)
}

// atomicWrite writes data to path via a temp file + rename, creating parents.
func atomicWrite(p string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, p)
}

// atomicSymlink replaces linkPath with a symlink to target.
func atomicSymlink(target, linkPath string) error {
	dir := filepath.Dir(linkPath)
	tmp, err := os.CreateTemp(dir, ".current.tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	if err := os.Symlink(target, name); err != nil {
		return err
	}
	if err := os.Rename(name, linkPath); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// withinRoot guards destructive paths.
func withinRoot(root, p string) error {
	root = filepath.Clean(root)
	p = filepath.Clean(p)
	if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
		return nil
	}
	return fmt.Errorf("path %q outside root %q", p, root)
}

// readCurrent returns the release ID pointed to by current.
func readCurrent(projectDir string) string {
	target, err := os.Readlink(filepath.Join(projectDir, "current"))
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}
