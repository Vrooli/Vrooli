package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseArgsAcceptsFlagsAfterPositionals(t *testing.T) {
	fs := newFS("test")
	name := fs.String("name", "", "name")
	verbose := fs.Bool("json", false, "json")
	count := fs.Int("count", 1, "count")
	if err := parseArgs(fs, []string{"first", "second", "--json", "--name", "x", "--count=3"}); err != nil {
		t.Fatal(err)
	}
	if fs.NArg() != 2 || fs.Arg(0) != "first" || fs.Arg(1) != "second" {
		t.Fatalf("positionals = %v", fs.Args())
	}
	if !*verbose || *name != "x" || *count != 3 {
		t.Fatalf("flags not parsed: json=%v name=%q count=%d", *verbose, *name, *count)
	}
}

func TestParseArgsPreservesValueTokensThatLookLikeFlags(t *testing.T) {
	fs := newFS("test")
	title := fs.String("title", "", "title")
	if err := parseArgs(fs, []string{"cmd", "--title", "--draft-title"}); err != nil {
		t.Fatal(err)
	}
	if fs.NArg() != 1 || fs.Arg(0) != "cmd" || *title != "--draft-title" {
		t.Fatalf("unexpected parse: args=%v title=%q", fs.Args(), *title)
	}
}

func TestGuidanceFromArgsReadsFileAndOverridesAmbition(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guidance.json")
	if err := os.WriteFile(path, []byte(`{"skills":["video-production"],"deviations":[{"note":"changed ground"}],"ambition":"old"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	guidance, err := guidanceFromArgs(path, "new ambition", "open")
	if err != nil {
		t.Fatal(err)
	}
	if guidance["posture"] != "open" || guidance["ambition"] != "new ambition" {
		t.Fatalf("unexpected guidance: %+v", guidance)
	}
	if list, ok := guidance["skills"].([]any); !ok || len(list) != 1 {
		t.Fatalf("guidance lost skills: %+v", guidance)
	}
	if _, err := guidanceFromArgs(filepath.Join(dir, "missing.json"), "", "open"); err == nil {
		t.Fatal("expected missing guidance file error")
	}
}

func TestAPIBasePrecedence(t *testing.T) {
	t.Setenv("VIDEO_STUDIO_API_URL", "http://example.test/")
	t.Setenv("API_PORT", "9999")
	apiOverride = ""
	base, err := apiBase()
	if err != nil {
		t.Fatal(err)
	}
	if base != "http://example.test" {
		t.Fatalf("base = %q", base)
	}
	t.Setenv("VIDEO_STUDIO_API_URL", "")
	t.Setenv("API_BASE_URL", "")
	base, err = apiBase()
	if err != nil || base != "http://127.0.0.1:9999" {
		t.Fatalf("port fallback = %q, %v", base, err)
	}
}
