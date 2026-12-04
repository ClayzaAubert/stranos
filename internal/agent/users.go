package agent

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
)

// ensureUser creates app-<projectID> with a UID from the dedicated range.
func (s *Server) ensureUser(ctx context.Context, projectID string) (uid, gid int, err error) {
	name := "app-" + projectID
	if u, lookupErr := user.Lookup(name); lookupErr == nil {
		uid, _ = strconv.Atoi(u.Uid)
		gid, _ = strconv.Atoi(u.Gid)
		if uid == 0 {
			return 0, 0, fmt.Errorf("refusing to use root as app user")
		}
		return uid, gid, nil
	}
	used, err := usedUIDs()
	if err != nil {
		return 0, 0, err
	}
	uid = 0
	for p := 60000; p <= 64999; p++ {
		if !used[p] {
			uid = p
			break
		}
	}
	if uid == 0 {
		return 0, 0, fmt.Errorf("no free app UID in 60000-64999")
	}
	if out, err := s.Runner.Run(ctx, "groupadd", "--system", "--gid", strconv.Itoa(uid), name); err != nil {
		return 0, 0, fmt.Errorf("groupadd: %w: %s", err, out)
	}
	if out, err := s.Runner.Run(ctx, "useradd", "--system", "--uid", strconv.Itoa(uid), "--gid", strconv.Itoa(uid),
		"--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", "--no-create-home", name); err != nil {
		return 0, 0, fmt.Errorf("useradd: %w: %s", err, out)
	}
	return uid, uid, nil
}

func usedUIDs() (map[int]bool, error) {
	raw, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Split(line, ":")
		if len(parts) < 4 {
			continue
		}
		if n, err := strconv.Atoi(parts[2]); err == nil {
			out[n] = true
		}
	}
	return out, nil
}

func (s *Server) deleteUser(ctx context.Context, projectID string) {
	name := "app-" + projectID
	_, _ = s.Runner.Run(ctx, "userdel", name)
	_, _ = s.Runner.Run(ctx, "groupdel", name)
}
