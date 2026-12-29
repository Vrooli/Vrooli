package sourcebuild

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRequestResolvesRelativePathAndValidates(t *testing.T) {
	req, err := BuildRequest("./repo", "demo", "1.2.3", "", "", "", "")
	if err != nil {
		t.Fatalf("BuildRequest() error = %v", err)
	}
	if !filepath.IsAbs(req.Repository) || req.Target != "package" {
		t.Fatalf("request = %+v", req)
	}
	if _, err := BuildRequest("", "demo", "1.2.3", "", "", "", ""); err == nil {
		t.Fatal("missing repository was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "main", "v1", "", ""); err == nil {
		t.Fatal("branch and tag together were accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "desktop", ""); err == nil {
		t.Fatal("desktop without platform was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "package", "linux"); err == nil {
		t.Fatal("package with platform was accepted")
	}
}

func TestRunPostsAuthorizedSourceBuildRequest(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "fixture")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	var gotMethod, gotPath string
	var got Request
	var output []byte
	commands := NewWithRequester(
		func(method, path string, _ url.Values, body any) ([]byte, error) {
			gotMethod, gotPath = method, path
			raw, _ := json.Marshal(body)
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			return []byte(`{"status":"source_built"}`), nil
		},
		func(format string, body []byte) {
			if format != "json" {
				t.Fatalf("format = %q, want json", format)
			}
			output = body
		},
	)
	err := commands.Run([]string{
		"--repository", repo, "--scenario", "demo", "--version", "1.2.3",
		"--branch", "release", "--target", "desktop", "--platform", "linux", "--format", "json",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if gotMethod != "POST" || gotPath != "/api/v1/source-builds" || got.Scenario != "demo" ||
		got.Version != "1.2.3" || got.Branch != "release" || got.Target != "desktop" || got.Platform != "linux" {
		t.Fatalf("request = %s %s %+v", gotMethod, gotPath, got)
	}
	if !strings.Contains(string(output), "source_built") {
		t.Fatalf("output = %s", output)
	}
}
