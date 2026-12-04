package projects

import (
	"context"
	"strings"
	"testing"
)

func TestValidateSlugShape(t *testing.T) {
	valid := []string{"blog", "blog-2026", "a", "a1", "x9-y"}
	for _, slug := range valid {
		if !SlugRe.MatchString(slug) {
			t.Errorf("expected valid: %q", slug)
		}
	}
	invalid := []string{"", "Blog", "-blog", "blog-", "blog--app", "blog_app", "blog.app",
		"this-slug-is-definitely-way-too-long-to-be-accepted"}
	for _, slug := range invalid {
		reason, err := ValidateSlug(context.Background(), nil, slug, nil)
		if err != nil {
			t.Fatalf("%q: %v", slug, err)
		}
		if reason != ReasonInvalid {
			t.Errorf("ValidateSlug(%q) = %q, want invalid", slug, reason)
		}
	}
	reserved := []string{"www", "api", "dashboard", "stranos"}
	for _, slug := range reserved {
		reason, err := ValidateSlug(context.Background(), nil, slug, nil)
		if err != nil {
			t.Fatalf("%q: %v", slug, err)
		}
		if reason != ReasonReserved {
			t.Errorf("ValidateSlug(%q) = %q, want reserved", slug, reason)
		}
	}
}

func TestValidateSlugExtraReserved(t *testing.T) {
	got, err := ValidateSlug(context.Background(), nil, "ops", []string{"admin", " Ops "})
	if err != nil {
		t.Fatal(err)
	}
	if got != ReasonReserved {
		t.Fatalf("got %q", got)
	}
}

func TestSuggest(t *testing.T) {
	cases := map[string]string{
		"My Blog":          "my-blog",
		"hello__world!!":   "hello-world",
		"---lead-trail---": "lead-trail",
		"UPPERCASE":        "uppercase",
	}
	for in, want := range cases {
		if got := Suggest(in); got != want {
			t.Errorf("Suggest(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"", "_", "   "} {
		if got := Suggest(in); !strings.HasPrefix(got, "app-") {
			t.Errorf("Suggest(%q) = %q, want app- prefix", in, got)
		}
	}
	if got := Suggest("a-very-long-repository-name-that-exceeds-the-limit"); len(got) > 40 {
		t.Fatalf("len = %d", len(got))
	}
}

func TestWithSuffix(t *testing.T) {
	got := WithSuffix("blog")
	if len(got) <= len("blog-") || got[:5] != "blog-" {
		t.Fatalf("got %q", got)
	}
	if got == WithSuffix("blog") {
		t.Fatal("suffixes should differ")
	}
	long := WithSuffix("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if len(long) > 40 {
		t.Fatalf("len = %d", len(long))
	}
}

func TestRuntimeForFramework(t *testing.T) {
	cases := map[string]string{
		"go": "binary", "static": "static", "nextjs": "node", "nuxt": "node",
	}
	for fw, want := range cases {
		if got := RuntimeForFramework(fw); got != want {
			t.Errorf("RuntimeForFramework(%q) = %q, want %q", fw, got, want)
		}
	}
}
