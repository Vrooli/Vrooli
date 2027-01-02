package sourcebuild

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRequestResolvesRelativePathAndValidates(t *testing.T) {
	req, err := BuildRequest("./repo", "demo", "1.2.3", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("BuildRequest() error = %v", err)
	}
	if !filepath.IsAbs(req.Repository) || req.Target != "package" {
		t.Fatalf("request = %+v", req)
	}
	versionless, err := BuildRequest("./repo", "demo", "", "", "", "", "", "", "")
	if err != nil || versionless.Version != "" {
		t.Fatalf("versionless request = %+v err=%v", versionless, err)
	}
	if _, err := BuildRequest("", "demo", "1.2.3", "", "", "", "", "", ""); err == nil {
		t.Fatal("missing repository was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "main", "v1", "", "", "", ""); err == nil {
		t.Fatal("branch and tag together were accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", strings.Repeat("a", 40), "desktop", "", ""); err == nil {
		t.Fatal("commit with branch/tag was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "short", "", "", ""); err == nil {
		t.Fatal("short commit was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "", "desktop", "", ""); err == nil {
		t.Fatal("desktop without platform was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "", "package", "linux", ""); err == nil {
		t.Fatal("package with platform was accepted")
	}
	if _, err := BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "", "", "", "not-a-digest"); err == nil {
		t.Fatal("invalid execution review was accepted")
	}
	review := strings.Repeat("a", 64)
	req, err = BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", "", "", "", review)
	if err != nil || req.ExecutionReviewSHA256 != review {
		t.Fatalf("request with review = %+v err=%v", req, err)
	}
	commit := strings.Repeat("a", 40)
	req, err = BuildRequest("https://example.test/repo.git", "demo", "1.2.3", "", "", commit, "", "", "")
	if err != nil || req.Commit != commit || req.Branch != "" || req.Tag != "" {
		t.Fatalf("commit request = %+v err=%v", req, err)
	}
}

func TestRunInspectPostsInspectionWithoutExecutionReview(t *testing.T) {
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
			return []byte(`{"status":"inspected"}`), nil
		},
		func(format string, body []byte) {
			if format != "json" {
				t.Fatalf("format = %q, want json", format)
			}
			output = body
		},
	)
	err := commands.Run([]string{
		"--inspect", "--repository", repo, "--scenario", "demo", "--version", "1.2.3",
		"--branch", "release", "--target", "desktop", "--platform", "linux", "--format", "json",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if gotMethod != "POST" || gotPath != "/api/v1/source-builds/inspect" || got.Scenario != "demo" ||
		got.Version != "1.2.3" || got.Branch != "release" || got.Target != "desktop" || got.Platform != "linux" ||
		got.ExecutionReviewSHA256 != "" {
		t.Fatalf("request = %s %s %+v", gotMethod, gotPath, got)
	}
	if !strings.Contains(string(output), "inspected") {
		t.Fatalf("output = %s", output)
	}
}

func TestRunBindReadsLocalFilesAndPostsContentOnly(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "fixture")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	entryPath := filepath.Join(dir, "entry.signed.json")
	archivePath := filepath.Join(dir, "component.tar.gz")
	if err := os.WriteFile(entryPath, []byte(`{"entry":{"id":"demo"},"signature":{"signature":"sig"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	archiveBytes := []byte("archive-content")
	if err := os.WriteFile(archivePath, archiveBytes, 0600); err != nil {
		t.Fatal(err)
	}
	review := strings.Repeat("c", 64)
	var gotMethod, gotPath string
	var rawBody []byte
	commands := NewWithRequester(
		func(method, path string, _ url.Values, body any) ([]byte, error) {
			gotMethod, gotPath = method, path
			rawBody, _ = json.Marshal(body)
			return []byte(`{"status":"artifact_verified"}`), nil
		},
		func(format string, body []byte) {
			if format != "json" || !strings.Contains(string(body), "artifact_verified") {
				t.Fatalf("output = %q %s", format, body)
			}
		},
	)
	err := commands.Run([]string{
		"--bind", "--execution-review", review,
		"--signed-entry", entryPath, "--component-archive", archivePath,
		"--repository", repo, "--scenario", "demo", "--version", "1.2.3", "--format", "json",
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if gotMethod != "POST" || gotPath != "/api/v1/source-builds/bind" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	var body BindRequest
	if err := json.Unmarshal(rawBody, &body); err != nil {
		t.Fatal(err)
	}
	if body.Scenario != "demo" || body.Version != "1.2.3" || body.ExecutionReviewSHA256 != review ||
		!json.Valid(body.EntrySigned) || !strings.Contains(string(body.EntrySigned), "signature") {
		t.Fatalf("bind request = %+v entry=%s", body, body.EntrySigned)
	}
	decoded, err := base64.StdEncoding.DecodeString(body.ComponentArchiveB64)
	if err != nil || string(decoded) != string(archiveBytes) {
		t.Fatalf("archive content = %q err=%v", decoded, err)
	}
	bodyText := string(rawBody)
	if strings.Contains(bodyText, entryPath) || strings.Contains(bodyText, archivePath) || strings.Contains(bodyText, "signed_entry_path") {
		t.Fatalf("local paths leaked into bind request: %s", bodyText)
	}
	if err := commands.Run([]string{"--bind", "--repository", repo, "--scenario", "demo", "--version", "1.2.3"}); err == nil {
		t.Fatal("bind without review/files was accepted")
	}
}

func TestRunBuildRequiresAndPostsExplicitExecutionReview(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "fixture")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	review := strings.Repeat("b", 64)
	var gotMethod, gotPath string
	var got Request
	commands := NewWithRequester(
		func(method, path string, _ url.Values, body any) ([]byte, error) {
			gotMethod, gotPath = method, path
			raw, _ := json.Marshal(body)
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			return []byte(`{"status":"artifact_verified"}`), nil
		},
		func(format string, body []byte) {
			if format != "json" {
				t.Fatalf("format = %q, want json", format)
			}
			if !strings.Contains(string(body), "artifact_verified") {
				t.Fatalf("output = %s", body)
			}
		},
	)
	base := []string{"--repository", repo, "--scenario", "demo", "--version", "1.2.3", "--format", "json"}
	if err := commands.Run(base); err == nil || !strings.Contains(err.Error(), "--execution-review") {
		t.Fatalf("missing review error = %v", err)
	}
	if err := commands.Run(append([]string{"--execution-review", review}, base...)); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if gotMethod != "POST" || gotPath != "/api/v1/source-builds" || got.ExecutionReviewSHA256 != review ||
		got.Scenario != "demo" || got.Version != "1.2.3" || got.Target != "package" {
		t.Fatalf("request = %s %s %+v", gotMethod, gotPath, got)
	}
	if err := commands.Run([]string{"--inspect", "--execution-review", review, "--repository", repo, "--scenario", "demo", "--version", "1.2.3"}); err == nil {
		t.Fatal("--inspect with --execution-review was accepted")
	}
	commit := strings.Repeat("a", 40)
	if err := commands.Run(append([]string{"--commit", commit}, base...)); err == nil {
		t.Fatal("build without --execution-review was accepted")
	}
	if err := commands.Run(append([]string{"--inspect", "--commit", commit}, base...)); err != nil {
		t.Fatalf("commit inspect error = %v", err)
	}
	if got.Commit != commit || got.Branch != "" || got.Tag != "" {
		t.Fatalf("commit request = %+v", got)
	}
}
