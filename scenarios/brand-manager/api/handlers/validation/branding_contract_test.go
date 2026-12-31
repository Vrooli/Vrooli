//go:build brand_manager_contract

package validation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"brand-manager/internal/workspace"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage/storagetest"
	"github.com/vrooli/maturity-go/assessment"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/brandlock"
	service "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

// Run from brand-manager/api with
// go test -tags=brand_manager_contract -count=1 -v ./handlers/validation -run '^TestBrandingContract$'
//
// Build both clients to catch incompatible wire responses, misleading
// summaries and incorrect shell exit codes across module boundaries.
func TestBrandingContract(t *testing.T) {
	storage := storagetest.IsolateStorage(t)
	contract, repo, err := repocontract.LoadDefaultFromEnvOrCWD()
	require.NoError(t, err)
	scenarios := filepath.Join(repo, contract.Layout().ScenarioDir)
	dir := t.TempDir()
	fixtures := filepath.Join(dir, "fixture apps")
	seedBrandingApps(t, fixtures)
	url := serveBranding(t, fixtures, filepath.Join(scenarios, "brand-manager"))
	env := []string{
		"HOME=" + dir, "VROOLI_STORAGE_ROOT=" + storage, "VROOLI_ROOT=" + repo,
		"API_BASE_URL=" + url, "BRAND_MANAGER_API_BASE_URL=" + url,
	}

	build := func(t *testing.T, folder string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = filepath.Join(scenarios, folder)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	cli := filepath.Join(dir, "brand-manager")
	build(t, "brand-manager/cli", "build", "-o", cli, ".")
	run := contractCLI(cli, dir, env)
	t.Run("cli", func(t *testing.T) { checkBrandingReports(t, run, fixtures) })
	t.Run("reviewed-repair", func(t *testing.T) { checkReviewedRepair(t, run, fixtures) })
	t.Run("test-genie", func(t *testing.T) {
		bin := filepath.Join(dir, "test-genie-phases")
		build(t, "test-genie/api", "test", "-c", "-tags=brand_manager_contract", "-o", bin, "./internal/orchestrator/phases")
		cmd := exec.CommandContext(t.Context(), bin, "-test.run=^TestBrandingConsumer$", "-test.timeout=30s", "-test.v")
		cmd.Dir = dir
		cmd.Env = append(env, "BRAND_MANAGER_CONTRACT_APPS="+fixtures)
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		require.NoError(t, err)
		require.Contains(t, string(out), "--- PASS: TestBrandingConsumer ")
		require.NotContains(t, string(out), "--- SKIP:")
	})
}

type providerCLI func(*testing.T, int, ...string) string

func contractCLI(cli, dir string, env []string) providerCLI {
	return func(t *testing.T, wantExit int, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cli, append([]string{"provider"}, args...)...)
		cmd.Dir, cmd.Env = dir, env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		require.NotNil(t, cmd.ProcessState, "start CLI: %v", err)
		require.Equal(t, wantExit, cmd.ProcessState.ExitCode(), "%v\n%s\n%s", args, stdout.String(), stderr.String())
		if stdout.Len() == 0 {
			return stderr.String()
		}
		return stdout.String()
	}
}

func checkBrandingReports(t *testing.T, run providerCLI, fixtures string) {
	for _, tc := range []struct {
		app, headline, decision, detail string
		checked, clear, exit            int
	}{
		{"partial", "Review needed · 3 warnings · 2 skipped", "PASSED", "issues_found", 3, 0, 0},
		{"blocked", "Release blocked · 3 errors · 2 skipped", "FAILED", "issues_found", 3, 0, 1},
		{"approved", "All checks clear", "PASSED", "passed", 5, 5, 0},
		{"unlinked", "Partial check · 1 skipped", "PASSED", "partial", 4, 4, 0},
		{"headless", "Branding checks skipped", "SKIPPED", "skipped", 0, 0, 0},
	} {
		t.Run(tc.app, func(t *testing.T) {
			text := run(t, tc.exit, "validate", tc.app, "--path", filepath.Join(fixtures, tc.app))
			require.Contains(t, text, tc.headline)
			require.Contains(t, text, fmt.Sprintf("%d of 5 checked · %d clear", tc.checked, tc.clear))
			if tc.clear != 5 {
				require.NotContains(t, text, "All checks clear")
			}
			raw := run(t, tc.exit, "validate", tc.app, "--json")
			var body struct {
				Scenario, Status string
				Native           struct {
					Status  string
					Summary struct{ Checked, Skipped, Errors, Warnings int }
				} `json:"native_detail"`
				Assessment struct{ Local struct{ Clean bool } }
			}
			require.NoError(t, json.Unmarshal([]byte(raw), &body))
			require.Equal(t, tc.app, body.Scenario)
			require.Equal(t, "VALIDATION_STATUS_"+tc.decision, body.Status)
			require.Equal(t, tc.detail, body.Native.Status)
			counts := body.Native.Summary
			require.Equal(t, tc.checked, counts.Checked)
			require.Equal(t, 5-tc.checked, counts.Skipped)
			require.Equal(t, tc.checked-tc.clear, counts.Errors+counts.Warnings)
			require.Equal(t, tc.clear == 5, body.Assessment.Local.Clean)
		})
	}
	for app, message := range map[string]string{
		"absent":    "Scenario folder not found",
		"missing":   "Missing .vrooli/service.json",
		"malformed": "Cannot read .vrooli/service.json",
		"broken":    "Cannot read ui/index.html",
	} {
		t.Run(app, func(t *testing.T) {
			out := run(t, 1, "validate", app)
			require.Contains(t, out, message)
			require.NotContains(t, out, fixtures)
		})
	}
}

func checkReviewedRepair(t *testing.T, run providerCLI, fixtures string) {
	// The same app is present in two checkouts. Only the explicit path may change.
	target := filepath.Join(fixtures, "repair")
	preview := func() string {
		text := run(t, 0, "fix", "partial", "--path", target, "--rule", "name")
		token := regexp.MustCompile(`--rule name --revision ([a-f0-9]{64})`).FindStringSubmatch(text)
		require.Contains(t, text, "fix-apply partial --path")
		require.Len(t, token, 2, "%s", text)
		return token[1]
	}
	apply := func(rule, revision string, exit int) string {
		return run(t, exit, "fix-apply", "partial", "--path", target, "--rule", rule, "--revision", revision)
	}
	revision := preview()
	require.Contains(t, apply("link", revision, 1), "aborted")
	const edited = "<head><title>Concurrent edit</title></head>"
	writeFile(t, target, "ui/index.html", edited)
	require.Contains(t, apply("name", revision, 1), "aborted")
	page, err := os.ReadFile(filepath.Join(target, "ui/index.html"))
	require.NoError(t, err)
	require.Equal(t, edited, string(page))
	apply("name", preview(), 0)
	require.Contains(t, run(t, 0, "validate", "partial", "--path", target), "3 of 5 checked · 1 clear")
	require.Contains(t, run(t, 0, "validate", "partial"), "3 of 5 checked · 0 clear")
}

// Copy the deployed descriptor but resolve even pathless CLI requests only
// against the temporary app directory. No registry lookup can reach real apps.
func serveBranding(t *testing.T, fixtures, source string) string {
	t.Helper()
	const descriptor = ".vrooli/test-genie.json"
	data, err := os.ReadFile(filepath.Join(source, descriptor))
	require.NoError(t, err)
	dir := filepath.Join(fixtures, "brand-manager")
	writeFile(t, dir, descriptor, string(data))
	describer, err := assessment.LoadDescriber(dir)
	require.NoError(t, err)
	path, handler := service.NewScenarioValidationServiceHandler(assessment.Serve(&Handler{scenarioDir: fixtures}, describer))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"status":"healthy"}`) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

func seedBrandingApps(t *testing.T, fixtures string) {
	t.Helper()
	home, err := workspace.Root()
	require.NoError(t, err)
	writeFile(t, home, "settings.json", `{"outside":["blocked","approved"]}`)
	for _, name := range []string{"brands/book/brand.json", "brands/book/versions/1/brand.json"} {
		writeFile(t, home, name, `{"id":"book","ver":1}`)
	}
	const manifest = `{"service":{"displayName":"Books","description":"Read a book"}}`
	const serviceFile = ".vrooli/service.json"
	for _, name := range []string{"partial", "blocked", "repair", "headless", "unlinked", "broken"} {
		writeFile(t, fixtures, name+"/"+serviceFile, manifest)
	}
	for _, name := range []string{"partial", "blocked", "repair"} {
		writeFile(t, fixtures, name+"/ui/index.html", "<head><title>Old</title></head>")
	}
	require.NoError(t, os.Mkdir(filepath.Join(fixtures, "missing"), 0700))
	writeFile(t, fixtures, "malformed/"+serviceFile, "{")
	require.NoError(t, os.MkdirAll(filepath.Join(fixtures, "broken/ui/index.html"), 0700))

	// Use real, decodable artwork with contrast on both tab backgrounds.
	img := image.NewRGBA(image.Rect(0, 0, 180, 180))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{66, 100, 206, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(40, 35, 140, 145), image.White, image.Point{}, draw.Src)
	var icon bytes.Buffer
	require.NoError(t, png.Encode(&icon, img))
	const artwork = "ui/public/book.png"
	const page = `<head><title>Books</title><meta name="application-name" content="Books">
<link rel="icon" href="/book.png"><meta property="og:title" content="Books">
<meta property="og:description" content="Read a book"><meta property="og:image" content="/book.png"></head>`
	for _, name := range []string{"unlinked", "approved", "drift"} {
		writeFile(t, fixtures, name+"/ui/index.html", page)
		writeFile(t, fixtures, name+"/"+artwork, icon.String())
	}
	release := brandlock.New("book", 1, map[string][]byte{artwork: icon.Bytes()})
	release.Blocking = true
	receipt, err := json.Marshal(release)
	require.NoError(t, err)
	for _, name := range []string{"approved", "drift"} {
		writeFile(t, fixtures, name+"/"+serviceFile, `{"service":{"displayName":"Books","description":"Read a book"},"branding":{"brand":"book","version":1}}`)
		writeFile(t, fixtures, name+"/"+brandlock.Path, string(receipt))
	}
	writeFile(t, fixtures, "drift/"+artwork, "changed")
}
