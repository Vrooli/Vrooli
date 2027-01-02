package capture

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"device-control/cli/browser/internal/appctx"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	captureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
)

type failedCaptureService struct {
	captureconnect.UnimplementedCaptureServiceHandler
}

func (failedCaptureService) Capture(context.Context, *connect.Request[capturev1.CaptureRequest]) (*connect.Response[capturev1.CaptureResponse], error) {
	return nil, connect.NewError(connect.CodeInternal, errors.New("driver session capacity reached"))
}

func TestFlagsFromContext_UsesProductionParser(t *testing.T) {
	rc, err := cliapp.NewTestRunContextFromArgs(captureArgSchema(), []string{
		"--url", "https://example.com", "--capture", "screenshot, console-logs", "--dimensions", "mobile", "--device-scale-factor", "2", "--dry-run",
	}, nil, nil, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	f, err := flagsFromContext(rc)
	if err != nil {
		t.Fatalf("flagsFromContext: %v", err)
	}
	if f.url != "https://example.com" || f.dimensions != "mobile" || !f.hasDeviceScale || f.deviceScaleFactor != 2 || !f.dryRun {
		t.Fatalf("unexpected flags: %+v", f)
	}
	if got := f.captures; len(got) != 2 || got[0] != "screenshot" || got[1] != "console-logs" {
		t.Fatalf("captures: %v", got)
	}
}

func TestBuildCaptureRequest_DimensionsAndExplicitOverride(t *testing.T) {
	f := captureFlags{url: "u", dimensions: "mobile", width: 1200, height: 800, hasWidth: true, hasHeight: true}
	req, err := buildCaptureRequest(f)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if req.Dimensions == nil {
		t.Fatal("dimensions nil")
	}
	if req.Dimensions.Width == nil || *req.Dimensions.Width != 1200 {
		t.Errorf("width: %+v", req.Dimensions.Width)
	}
	if req.Dimensions.Height == nil || *req.Dimensions.Height != 800 {
		t.Errorf("height: %+v", req.Dimensions.Height)
	}
	// Explicit wins → preset must remain UNSPECIFIED.
	if req.Dimensions.Preset != capturev1.DimensionsPreset_DIMENSIONS_PRESET_UNSPECIFIED {
		t.Errorf("preset should be unspecified when width/height given, got %v", req.Dimensions.Preset)
	}
}

func TestBuildCaptureRequest_ScreenshotBoundary(t *testing.T) {
	req, err := buildCaptureRequest(captureFlags{url: "u", screenshotSelector: "  [data-preview-sheet]  "})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if req.GetScreenshotSelector() != "[data-preview-sheet]" {
		t.Fatalf("screenshot selector = %q", req.GetScreenshotSelector())
	}
}

func TestBuildCaptureRequest_DimensionsPresetOnly(t *testing.T) {
	f := captureFlags{url: "u", dimensions: "mobile"}
	req, err := buildCaptureRequest(f)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if req.Dimensions == nil || req.Dimensions.Preset != capturev1.DimensionsPreset_DIMENSIONS_PRESET_MOBILE {
		t.Errorf("expected mobile preset, got %+v", req.Dimensions)
	}
}

func TestBuildCaptureRequest_WaitForVariants(t *testing.T) {
	cases := map[string]func(*capturev1.WaitFor) bool{
		"500":         func(w *capturev1.WaitFor) bool { return w.GetTimeoutMs() == 500 },
		"networkidle": func(w *capturev1.WaitFor) bool { return w.GetNetworkidle() },
		"#root":       func(w *capturev1.WaitFor) bool { return w.GetSelector() == "#root" },
	}
	for input, check := range cases {
		f := captureFlags{url: "u", waitFor: input}
		req, err := buildCaptureRequest(f)
		if err != nil {
			t.Fatalf("%q build: %v", input, err)
		}
		if req.WaitFor == nil || !check(req.WaitFor) {
			t.Errorf("wait-for %q produced %+v", input, req.WaitFor)
		}
	}
}

func TestBuildCaptureRequest_UnknownCaptureType(t *testing.T) {
	f := captureFlags{url: "u", captures: []string{"screenshot", "wat"}}
	if _, err := buildCaptureRequest(f); err == nil {
		t.Fatal("expected error for unknown capture type")
	}
}

func TestBuildCaptureRequest_DeviceScaleFactor(t *testing.T) {
	f := captureFlags{url: "u", deviceScaleFactor: 2, hasDeviceScale: true}
	req, err := buildCaptureRequest(f)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if req.Dimensions == nil || req.Dimensions.GetDeviceScaleFactor() != 2 {
		t.Fatalf("device scale factor: %+v", req.Dimensions)
	}
}

func TestProtoToJSON_Shape(t *testing.T) {
	w := int32(390)
	h := int32(844)
	resp := &capturev1.CaptureResponse{
		ExecutionId: "exec-1",
		OutDir:      "/tmp/x",
		DurationMs:  1234,
		Artifacts: []*capturev1.CaptureArtifact{{
			Type:      capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT,
			Path:      "/tmp/x/shot.png",
			SizeBytes: 4096,
			Metadata:  map[string]string{"width": "390", "height": "844"},
			Primary:   true,
		}},
	}
	_ = w
	_ = h
	m := protoToJSON(resp)
	if m["execution_id"] != "exec-1" {
		t.Errorf("execution_id wrong: %v", m["execution_id"])
	}
	arts, ok := m["artifacts"].([]map[string]interface{})
	if !ok || len(arts) != 1 || arts[0]["path"] != "/tmp/x/shot.png" {
		t.Errorf("artifacts shape wrong: %+v", m["artifacts"])
	}
	if m["primary_artifact_path"] != "/tmp/x/shot.png" {
		t.Errorf("primary_artifact_path = %v", m["primary_artifact_path"])
	}
}

func TestRunCaptureRC_FailedRPCReturnsCommandError(t *testing.T) {
	path, handler := captureconnect.NewCaptureServiceHandler(failedCaptureService{})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	configDir := t.TempDir()
	t.Setenv("BAS_CAPTURE_CLI_TEST_CONFIG", configDir)
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name:             "bas-capture-cli-test",
		DefaultAPIBase:   server.URL,
		APIPrefix:        "/",
		AllowAnonymous:   true,
		ConfigDirEnvVars: []string{"BAS_CAPTURE_CLI_TEST_CONFIG"},
	})
	if err != nil {
		t.Fatalf("new CLI app: %v", err)
	}

	var stdout bytes.Buffer
	rc, err := cliapp.NewTestRunContextFromArgs(captureArgSchema(), []string{"--url", "https://example.com"}, app, &stdout, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parse args: %v", err)
	}

	err = runCaptureRC(&appctx.Context{Core: app}, rc)
	if err == nil {
		t.Fatal("expected failed capture RPC to return a command error")
	}
	if got := err.Error(); !strings.Contains(got, "driver session capacity reached") {
		t.Fatalf("capture error must retain the server failure, got %q", got)
	}
}

func TestCaptureInteractionFlowFileUsesNativeRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "take.json")
	raw := `{"nodes":[{"id":"hold","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":500}}}]}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, err := cliapp.NewTestRunContextFromArgs(captureArgSchema(), []string{"--url", "http://localhost:24233", "--interaction-flow-file", path}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := flagsFromContext(rc)
	if err != nil {
		t.Fatal(err)
	}
	request, err := buildCaptureRequest(flags)
	if err != nil {
		t.Fatal(err)
	}
	if request.GetInteractionFlowJson() != raw {
		t.Fatal("interaction flow was not forwarded intact")
	}
}

func TestInteractionFlowFileRejectsInvalidAndOversizedInput(t *testing.T) {
	for _, raw := range []string{"", "not json", strings.Repeat(" ", 2<<20) + "{}"} {
		path := filepath.Join(t.TempDir(), "take.json")
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readInteractionFlow(path); err == nil {
			t.Fatal("invalid interaction input accepted")
		}
	}
	if _, err := readInteractionFlow(t.TempDir()); err == nil {
		t.Fatal("directory accepted as interaction flow")
	}
}

func TestCaptureRoutedModeMarksTargetTrafficOnly(t *testing.T) {
	rc, err := cliapp.NewTestRunContextFromArgs(captureArgSchema(), []string{"--url", "http://localhost:24233", "--routed-test-mode"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := flagsFromContext(rc)
	if err != nil {
		t.Fatal(err)
	}
	request, err := buildCaptureRequest(flags)
	if err != nil {
		t.Fatal(err)
	}
	if request.GetBrowserProfile().GetExtraHeaders()["X-Vrooli-Test-Mode"] != "1" {
		t.Fatal("target browser requests lost routed test mode")
	}
}
