package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestPickFormatRetainsPinsByDefault(t *testing.T) {
	base := apiOverride
	defer func() { apiOverride = base }()
	for _, hook := range []string{"", "contrarian"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			pins, present := body["pins"]
			if hook == "" && present || hook != "" && asObject(pins)["hook_archetype"] != hook {
				t.Errorf("hook %q sent unexpected body %v", hook, body)
			}
			io.WriteString(w, "{}")
		}))
		err := cmdProductions([]string{"pick-format", "press", "--seed", "73", "--api-url", srv.URL, "--hook", hook})
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestQualityPromptCopiesAssignment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/quality/prompt" || r.URL.Query().Get("production") != "film-one" || r.URL.Query().Get("research") != "local" {
			t.Errorf("unexpected prompt request %s", r.URL)
		}
		io.WriteString(w, `{"prompt":"Film one\nvideo-studio productions show film-one --json\n"}`)
	}))
	defer srv.Close()
	out, err := os.CreateTemp(t.TempDir(), "assignment")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout, base := os.Stdout, apiOverride
	defer func() { os.Stdout, apiOverride = stdout, base }()
	os.Stdout = out
	if err := cmdQuality([]string{"prompt", "--production", "film-one", "--research", "local", "--api-url", srv.URL}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out.Name())
	if err != nil || string(b) != "Film one\nvideo-studio productions show film-one --json\n" {
		t.Fatalf("assignment %q, error %v", b, err)
	}
}

func TestBorrowedCutSurvivesInlineAndFileGuidance(t *testing.T) {
	const raw = `{"references":[{"version_id":"ink-v1","sha256":"abc"}]}`
	path := t.TempDir() + "/choice.json"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{raw, path} {
		g, err := guidanceFromArgs(input, "Invent the rest.", "")
		if err != nil {
			t.Fatal(err)
		}
		refs := asArray(g["references"])
		if len(refs) != 1 || asObject(refs[0])["version_id"] != "ink-v1" || g["ambition"] != "Invent the rest." {
			t.Fatal(g)
		}
	}
	if _, err := guidanceFromArgs("{bad", "", ""); err == nil {
		t.Fatal("invalid guidance accepted")
	}
}
