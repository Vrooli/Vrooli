//go:build image_tools_contract

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"image-tools/handlers/analysis"
	"image-tools/internal/access"
	internalanalysis "image-tools/internal/analysis"
	"image-tools/internal/jobactivity"
	"image-tools/internal/jobs"
	"image-tools/internal/storage"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/boottest"
	testdb "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/machineactivity"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// TestPackagedDesktop is run only against the private desktop supervisor
// session. Go through its UI proxy, the same route that the renderer uses.
func TestPackagedDesktop(t *testing.T) {
	base := os.Getenv("DESKTOP_TEST_URL")
	if base == "" {
		t.Skip("run make desktop-check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request := func(method, path string, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Errorf("%s %s: HTTP %d, expected %d, %.240s (%v)", method, path, resp.StatusCode, status, body, err)
		}
		return body
	}
	checkDesktopEntry(t, request)
	var info struct {
		Mode  string
		Guest *bool
	}
	if err := json.Unmarshal(request("GET", "/api/v1/access", 200), &info); err != nil || info.Mode != "personal_local" || info.Guest == nil || *info.Guest {
		t.Fatalf("unexpected new home install: %+v (%v)", info, err)
	}
	tools := request("GET", "/api/v1/tools", 200)
	if !bytes.Contains(tools, []byte(`"crop"`)) || bytes.Contains(tools, []byte("face_swap")) {
		t.Error("expected the projected desktop catalog")
	}
	request("POST", "/api/v1/ai/face_swap", 404)
	request("POST", "/api/v1/video/face-swap", 404)
	picture := filepath.Join(t.TempDir(), "test.png")
	writeSample(t, picture, "Tarazed")
	if _, _, err := convertSample(ctx, base, picture, ""); err != nil {
		t.Fatal(err)
	}
	data := os.Getenv("DESKTOP_TEST_DATA")
	log, err := os.ReadFile(filepath.Join(data, "logs", "api"))
	if err != nil {
		t.Fatal(err)
	}
	for _, warning := range []string{"output retention disabled", "open capacity broker", "repo-contract not_found"} {
		if bytes.Contains(log, []byte(warning)) {
			t.Errorf("packaged startup reported %q", warning)
		}
	}
	if info, err := os.Stat(filepath.Join(data, "state", "capacity.db")); err != nil || info.Size() == 0 {
		t.Errorf("missing private capacity ledger: %v", err)
	}
}

// Electron opens the root. A successful health reply there leaves users
// looking at JSON even when the API and the other UI routes are working.
func checkDesktopEntry(t *testing.T, request func(string, string, int) []byte) {
	t.Helper()
	doc := request("GET", "/", http.StatusOK)
	entry := regexp.MustCompile(`<script [^>]*src="\.?(/assets/[^"]+\.js)"`).FindSubmatch(doc)
	if !bytes.Contains(doc, []byte(`id="root"`)) || entry == nil {
		t.Fatalf("desktop root did not serve the renderer: %.240s", doc)
	}
	script := request("GET", string(entry[1]), http.StatusOK)
	if !bytes.Contains(script, []byte("document")) || bytes.HasPrefix(bytes.TrimSpace(script), []byte("<")) {
		t.Fatalf("desktop entry module %s did not serve JavaScript", entry[1])
	}
	t.Logf("desktop root and entry module %s loaded", entry[1])
}

// TestOutsideCallers builds the real clients before booting an isolated
// binary. A single deterministic edit supplies the job ID and opaque result
// for consumers that normally wait for model work. No model is downloaded.
func TestOutsideCallers(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	build := func(t *testing.T, folder string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = folder
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", folder, err, out)
		}
	}
	build(t, "../cli", "build", "-o", filepath.Join(dir, "image-tools"), ".")
	clients := []string{
		"brand-manager/api/internal/imagetools",
		"graphics-studio/api/internal/imageengine",
		"device-studio/api/internal/photographic",
		"nutrition-planner/api/internal/artwork",
		"asset-studio/api/internal/studio",
		"react-component-library/api/handlers/workspaces",
		"music-library/api/handlers/releases",
		"personal-planner/api/handlers/calendar",
		"storage-manager/api/internal/modelinventory",
		"system-monitor/api/internal/services",
		"signal-inbox/api/internal/enrichment",
	}
	var bins []string
	for _, client := range clients {
		name, _, _ := strings.Cut(client, "/")
		bin := filepath.Join(dir, name)
		build(t, filepath.Join(root, "scenarios", client), "test", "-tags=image_tools_contract", "-c", "-o", bin, ".")
		bins = append(bins, bin)
	}
	adapter := filepath.Join(dir, "modelvariant")
	build(t, filepath.Join(root, "packages/modelvariant/serving"), "test", "-tags=image_tools_contract", "-c", "-o", adapter, ".")
	bins = append(bins, adapter)
	for _, c := range []struct{ folder, pattern string }{
		{"scenarios/image-tools/api/internal/jobactivity", "TestPlannerLinksToActivityAndNeverReceivesSharedJobs"},
		{"packages/ai-provider-go/impact", "TestRealRegistriesContextFlipAndRestore"},
		{"scenarios/ai-gateway/api/internal/conformance", "TestScanProjectExcludesOwnerPolicyAndCatalogSurfaces"},
		{"packages/modelvariant/serving", "TestPlanImageAdapterHandoff"},
	} {
		t.Run(filepath.Base(c.folder), func(t *testing.T) {
			build(t, filepath.Join(root, c.folder), "test", "-count=1", "-run", "^"+c.pattern+"$", ".")
		})
	}
	one, two := filepath.Join(dir, "one.png"), filepath.Join(dir, "two.png")
	writeSample(t, one, "SAMPLE IMAGE")
	writeSample(t, two, "SAMPLE ART")
	env := contractEnv(dir, "personal_local")
	analysisURL, store, queue := localAnalysis(t)
	boottest.Run(t, boottest.Config{Service: "image-tools-api", Variant: "callercheck", StartupTimeout: 30 * time.Second, Env: env, AfterHealthy: func(ctx context.Context, api string) error {
		job, ref, err := convertSample(ctx, api, one, "")
		if err != nil {
			return err
		}
		// The analysis server has an isolated scheduler, so its probes cannot
		// compete with live model jobs. Give it the actual output by opaque ref.
		req, err := http.NewRequestWithContext(ctx, "GET", api+"/api/v1/blobs/"+ref, nil)
		if err != nil {
			return err
		}
		result, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer result.Body.Close()
		if result.StatusCode != 200 {
			return fmt.Errorf("read result: HTTP %d", result.StatusCode)
		}
		if err := store.Put(ctx, ref, result.Body, result.Header.Get("Content-Type")); err != nil {
			return err
		}
		// Give the synthetic job a long duration to exercise the planner
		// projection without running an expensive inference job.
		started := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		activity, err := json.Marshal(jobactivity.Activity(jobs.Job{ID: job, Operation: "convert", CreatedAt: started, StartedAt: &started, EstimatedSeconds: 600}, machineactivity.StateRunning, 50, 1, started.Add(5*time.Minute)))
		if err != nil {
			return err
		}
		runEnv := append(os.Environ(), env...)
		runEnv = append(runEnv, "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"IMAGE_TOOLS_CONTRACT_ACTIVITY="+string(activity), "IMAGE_TOOLS_CONTRACT_API="+api, "IMAGE_TOOLS_API_URL="+api, "API_BASE_URL="+api,
			"IMAGE_TOOLS_CONTRACT_ANALYSIS="+analysisURL, "IMAGE_TOOLS_CONTRACT_JOB="+job, "IMAGE_TOOLS_CONTRACT_REF="+ref,
			"IMAGE_TOOLS_CONTRACT_FILE="+one, "IMAGE_TOOLS_CONTRACT_SECOND="+two,
			"ASSET3D_IMAGE_TOOLS="+filepath.Join(dir, "image-tools"), "VROOLI_STORAGE_ROOT="+dir)
		for _, bin := range bins {
			t.Run(filepath.Base(bin), func(t *testing.T) {
				cmd := exec.CommandContext(ctx, bin, "-test.run=^TestImageToolsContract$", "-test.timeout=30s", "-test.v")
				cmd.Env, cmd.Dir = runEnv, dir
				if filepath.Base(bin) == "signal-inbox" {
					cmd.Env = append(cmd.Env, "IMAGE_TOOLS_API_URL="+analysisURL, "API_BASE_URL="+analysisURL)
				}
				if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("--- PASS: TestImageToolsContract")) {
					t.Errorf("%v\n%s", err, out)
				}
			})
		}
		t.Run("cli", func(t *testing.T) {
			cmd := exec.CommandContext(ctx, "python3", filepath.Join(root, "scenarios/image-tools/scripts/check_caller_commands.py"))
			cmd.Env, cmd.Dir = runEnv, dir
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Error(err)
			}
		})
		completed, err := queue.List(ctx, 10)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, job := range completed {
			if job.Caller.Kind == "app" && job.State == jobs.StateSucceeded {
				seen[job.Caller.App] = true
			}
		}
		for _, source := range []string{"asset-studio", "signal-inbox", "book-studio"} {
			if !seen[source] {
				t.Errorf("no completed analysis attributed to %s", source)
			}
		}
		return nil
	}})
}

// localAnalysis binds the production analysis handler, scheduler and local
// Tesseract implementation without installing PaddleOCR or modifying a model
// preference. No other scenario or networked model provider is needed.
func localAnalysis(t *testing.T) (string, *storage.Store, *jobs.Manager) {
	t.Helper()
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(t.Context(), jobs.Schema()+access.Schema()); err != nil {
		t.Fatal(err)
	}
	_, err := exec.LookPath("tesseract")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := internalanalysis.NewService(internalanalysis.Config{
		ModelInstalled: func(id string) bool { return id == "tesseract" },
	})
	if err != nil {
		t.Fatal(err)
	}
	queue := jobs.New(db, jobs.Config{
		Admit: svc.Admit,
		Runner: func(context.Context, jobs.Job, func(int, string)) (jobs.Result, error) {
			return jobs.Result{}, fmt.Errorf("OCR must use the registered analysis runner")
		},
	})
	if err := queue.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(queue.Close)
	router := mux.NewRouter()
	blobs := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	analysis.Module(svc, blobs, queue, nil).Mount(router)
	server := httptest.NewServer(access.New(db, access.Home).Handler(router))
	t.Cleanup(server.Close)
	return server.URL, blobs, queue
}

func writeSample(t *testing.T, name, text string) {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, 128, 86))
	draw.Draw(src, src.Bounds(), image.White, image.Point{}, draw.Src)
	label := font.Drawer{Dst: src, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(18, 46)}
	label.DrawString(text)
	dst := image.NewRGBA(image.Rect(0, 0, 768, 512))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	out, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, dst); err != nil {
		t.Fatal(err)
	}
}

func convertSample(ctx context.Context, api, input, token string) (string, string, error) {
	raw, err := os.ReadFile(input)
	if err != nil {
		return "", "", err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "fixture.png")
	if err != nil {
		return "", "", err
	}
	if _, err = file.Write(raw); err != nil {
		return "", "", err
	}
	if err = form.WriteField("params", `{"convert":{"format":"png"}}`); err != nil {
		return "", "", err
	}
	if err = form.Close(); err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+"/api/v1/ops/convert?output=bytes", &body)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	job, ref := resp.Header.Get("X-Image-Tools-Job-Id"), resp.Header.Get("X-Image-Tools-Result-Ref")
	if resp.StatusCode != 200 || job == "" || !strings.HasPrefix(ref, "out/") {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", "", fmt.Errorf("fixture creation: HTTP %d, job %q, result %q: %s", resp.StatusCode, job, ref, data)
	}
	if _, err := png.Decode(resp.Body); err != nil {
		return "", "", err
	}
	return job, ref, nil
}
