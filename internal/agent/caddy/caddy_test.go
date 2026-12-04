package caddy

import (
	"strings"
	"testing"
)

const testID = "01JABCDEFGHJKMNPQRSTVWXYZ0"

func TestSnippetNode(t *testing.T) {
	out, err := Snippet(Route{ProjectID: testID, Slug: "blog", RuntimeKind: "node", Port: 3000})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"@p_" + testID, "host blog.{$APPS_DOMAIN}", "reverse_proxy 127.0.0.1:3000"} {
		if !strings.Contains(out, want) {
			t.Errorf("snippet missing %q\n%s", want, out)
		}
	}
}

func TestSnippetPaused(t *testing.T) {
	for _, kind := range []string{"node", "binary", "static"} {
		out, err := Snippet(Route{ProjectID: testID, Slug: "blog", RuntimeKind: kind, Port: 3000, Paused: true})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !strings.Contains(out, "respond \"This project is paused\" 503") {
			t.Errorf("%s: paused snippet missing 503\n%s", kind, out)
		}
		if strings.Contains(out, "reverse_proxy") || strings.Contains(out, "file_server") {
			t.Errorf("%s: paused snippet still serves traffic\n%s", kind, out)
		}
	}
}

func TestSnippetStatic(t *testing.T) {
	out, err := Snippet(Route{ProjectID: testID, Slug: "site", RuntimeKind: "static", StaticDir: "dist", SPA: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/srv/apps/" + testID + "/current/dist", "try_files {path} {path}/ /index.html"} {
		if !strings.Contains(out, want) {
			t.Errorf("snippet missing %q\n%s", want, out)
		}
	}
	out, err = Snippet(Route{ProjectID: testID, Slug: "site", RuntimeKind: "static", StaticDir: "."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "root * /srv/apps/"+testID+"/current\n") || strings.Contains(out, "try_files") {
		t.Errorf("plain static snippet wrong\n%s", out)
	}
}

func TestSnippetRejectsBadInput(t *testing.T) {
	cases := []Route{
		{ProjectID: "bad", Slug: "blog", RuntimeKind: "node", Port: 3000},
		{ProjectID: testID, Slug: "Bad_Slug", RuntimeKind: "node", Port: 3000},
		{ProjectID: testID, Slug: "blog", RuntimeKind: "node", Port: 0},
		{ProjectID: testID, Slug: "blog", RuntimeKind: "ruby", Port: 3000},
		{ProjectID: testID, Slug: "site", RuntimeKind: "static", StaticDir: "../etc"},
		{ProjectID: testID, Slug: "site", RuntimeKind: "static", StaticDir: "/etc"},
	}
	for _, r := range cases {
		if _, err := Snippet(r); err == nil {
			t.Errorf("Snippet(%+v) succeeded, want error", r)
		}
	}
}
