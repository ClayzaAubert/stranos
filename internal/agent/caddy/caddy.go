// Package caddy renders per-project Caddy route snippets.
package caddy

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// Route describes one project's public route.
type Route struct {
	ProjectID   string
	Slug        string
	RuntimeKind string // node, binary, static
	Port        int
	StaticDir   string // relative, "." allowed
	SPA         bool
	Paused      bool
}

// Snippet renders the apps.d file content.
func Snippet(r Route) (string, error) {
	if !idRe.MatchString(r.ProjectID) {
		return "", fmt.Errorf("invalid project id")
	}
	if !slugRe.MatchString(r.Slug) {
		return "", fmt.Errorf("invalid slug")
	}
	matcher := "@p_" + r.ProjectID
	host := fmt.Sprintf("host %s.{$APPS_DOMAIN}", r.Slug)
	if r.Paused {
		return fmt.Sprintf("%s %s\nhandle %s {\n    respond \"This project is paused\" 503\n}\n", matcher, host, matcher), nil
	}
	switch r.RuntimeKind {
	case "node", "binary":
		if r.Port < 1 || r.Port > 65535 {
			return "", fmt.Errorf("invalid port")
		}
		return fmt.Sprintf("%s %s\nhandle %s {\n    reverse_proxy 127.0.0.1:%d\n}\n", matcher, host, matcher, r.Port), nil
	case "static":
		dir := r.StaticDir
		if dir == "" {
			dir = "."
		}
		clean := path.Clean(dir)
		if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
			return "", fmt.Errorf("invalid static dir")
		}
		root := fmt.Sprintf("/srv/apps/%s/current", r.ProjectID)
		if clean != "." {
			root += "/" + clean
		}
		if r.SPA {
			return fmt.Sprintf("%s %s\nhandle %s {\n    root * %s\n    try_files {path} {path}/ /index.html\n    file_server\n}\n",
				matcher, host, matcher, root), nil
		}
		return fmt.Sprintf("%s %s\nhandle %s {\n    root * %s\n    file_server\n}\n", matcher, host, matcher, root), nil
	default:
		return "", fmt.Errorf("invalid runtime kind")
	}
}
