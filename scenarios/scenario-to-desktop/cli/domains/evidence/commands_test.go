package evidence

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

func TestOfferDeskPublisherKeepsRequestedInstance(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "commands.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "ResolveScenarioAPIBaseURL" || len(call.Args) < 2 {
			return true
		}
		options, ok := call.Args[1].(*ast.CompositeLit)
		if !ok {
			return true
		}
		target := ""
		fallback := false
		for _, element := range options.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := field.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "Target":
				if value, ok := field.Value.(*ast.BasicLit); ok {
					target = value.Value
				}
			case "AllowLiveFallback":
				if value, ok := field.Value.(*ast.Ident); ok && value.Name == "true" {
					fallback = true
				}
			}
		}
		if target == `"offer-desk"` && !fallback {
			found = true
		}
		return true
	})
	if !found {
		t.Fatal("Offer Desk publisher must resolve the offer-desk target without opting into live fallback")
	}
}

type fakeRPC struct {
	listRequest    *domainv1.ListEvidenceCapturesRequest
	getRequest     *domainv1.GetEvidenceCaptureRequest
	summaryRequest *domainv1.ListEvidenceCapturesRequest
}

func (f *fakeRPC) ListEvidenceCaptures(_ context.Context, req *connect.Request[domainv1.ListEvidenceCapturesRequest]) (*connect.Response[domainv1.ListEvidenceCapturesResponse], error) {
	f.listRequest = req.Msg
	return connect.NewResponse(&domainv1.ListEvidenceCapturesResponse{Captures: []*domainv1.EvidenceCapture{{CaptureId: "capture-1", Kind: "journey"}}}), nil
}

func (f *fakeRPC) GetEvidenceCapture(_ context.Context, req *connect.Request[domainv1.GetEvidenceCaptureRequest]) (*connect.Response[domainv1.GetEvidenceCaptureResponse], error) {
	f.getRequest = req.Msg
	return connect.NewResponse(&domainv1.GetEvidenceCaptureResponse{Content: []byte(`{"disposition":"pass","steps":[{"name":"click","action":"pointer_click","disposition":"passed","before_capture_id":"before","after_capture_id":"after"}]}`)}), nil
}

func (f *fakeRPC) GetEvidenceCapturesSummary(_ context.Context, req *connect.Request[domainv1.ListEvidenceCapturesRequest]) (*connect.Response[domainv1.EvidenceCapturesSummary], error) {
	f.summaryRequest = req.Msg
	return connect.NewResponse(&domainv1.EvidenceCapturesSummary{Count: 1, TotalBytes: 42}), nil
}

func (f *fakeRPC) VoidEvidenceCapture(_ context.Context, req *connect.Request[domainv1.VoidEvidenceCaptureRequest]) (*connect.Response[domainv1.EvidenceCapture], error) {
	return connect.NewResponse(&domainv1.EvidenceCapture{CaptureId: req.Msg.GetCaptureId()}), nil
}

func TestEvidencePrimitivesUseTypedScenarioRequests(t *testing.T) {
	fake := &fakeRPC{}
	commands := &Commands{rpc: fake}

	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario", Required: true}}, Flags: []cliapp.Flag{{Name: "pipeline"}, {Name: "session"}, {Name: "kind"}}}
	listModes := cliapptest.RunPrimitiveHandlerModes(t, commands.listPrimitive(), schema, []string{"demo"}, nil)
	if listModes.HumanErr != nil || listModes.JSONErr != nil {
		t.Fatalf("list primitive errors: human=%v json=%v", listModes.HumanErr, listModes.JSONErr)
	}
	if fake.listRequest.GetScenarioName() != "demo" {
		t.Fatalf("list request scenario = %q, want demo", fake.listRequest.GetScenarioName())
	}

	summaryModes := cliapptest.RunPrimitiveHandlerModes(t, commands.summaryPrimitive(), schema, []string{"demo"}, nil)
	if summaryModes.HumanErr != nil || summaryModes.JSONErr != nil {
		t.Fatalf("summary primitive errors: human=%v json=%v", summaryModes.HumanErr, summaryModes.JSONErr)
	}
	if fake.summaryRequest.GetScenarioName() != "demo" {
		t.Fatalf("summary request scenario = %q, want demo", fake.summaryRequest.GetScenarioName())
	}

	journeyModes := cliapptest.RunPrimitiveHandlerModes(t, commands.journeyPrimitive(), schema, []string{"demo"}, nil)
	if journeyModes.HumanErr != nil || journeyModes.JSONErr != nil {
		t.Fatalf("journey primitive errors: human=%v json=%v", journeyModes.HumanErr, journeyModes.JSONErr)
	}
	if fake.getRequest.GetScenarioName() != "demo" || fake.getRequest.GetCaptureId() != "capture-1" {
		t.Fatalf("journey request = %#v, want demo/capture-1", fake.getRequest)
	}
}

func TestEvidenceCommandsRequireScenario(t *testing.T) {
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario", Required: true}}}
	if _, err := cliapptest.NewTestRunContextFromArgs(schema, nil, nil, nil, nil); err == nil {
		t.Fatal("missing scenario should fail production argument parsing")
	}
}

func TestReadDesktopBuildFactUsesDurableRecordTimestamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop_records_v2.json")
	content := `[{"scenario_name":"web-console","updated_at":"2026-09-01T11:00:00Z"},{"scenario_name":"web-console","updated_at":"2026-09-01T12:00:00Z"}]`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	fact, err := readDesktopBuildFact(path, "web-console", 30)
	if err != nil {
		t.Fatal(err)
	}
	if fact.GetValue() != 1 || fact.GetDimension() != "producer:scenario-to-desktop" {
		t.Fatalf("fact = %v/%s", fact.GetValue(), fact.GetDimension())
	}
	if got := fact.GetObservedAt().AsTime(); !got.Equal(time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("observed_at = %s", got)
	}
}

func TestReadDesktopBuildFactRejectsUnknownScenario(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop_records_v2.json")
	if err := os.WriteFile(path, []byte(`[{"scenario_name":"other","updated_at":"2026-09-01T12:00:00Z"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDesktopBuildFact(path, "web-console", 30); err == nil {
		t.Fatal("unknown scenario was accepted")
	}
}

func TestDesktopRecordsPathUsesInjectedEnvironmentAndHome(t *testing.T) {
	commands := &Commands{
		envLookup: func(key string) (string, bool) {
			return "/configured/records.json", key == "SCENARIO_TO_DESKTOP_RECORDS_PATH"
		},
		userHome: func() (string, error) { return "/home/tester", nil },
	}
	if got := commands.desktopRecordsPath(); got != "/configured/records.json" {
		t.Fatalf("configured records path = %q", got)
	}
	commands.envLookup = func(string) (string, bool) { return "", false }
	if got := commands.desktopRecordsPath(); got != "/home/tester/.vrooli/data/vrooli/scenario-to-desktop/desktop_records_v2.json" {
		t.Fatalf("home records path = %q", got)
	}
}

func TestWindowsImportUploadsPackAndRendersReceipt(t *testing.T) {
	packPath := filepath.Join(t.TempDir(), "pack.zip")
	if err := os.WriteFile(packPath, []byte("synthetic zip bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	uploadedScenario, uploadedPath := "", ""
	commands := &Commands{
		upload: func(_ context.Context, _ cliapp.OperationContext, scenario, path string) ([]byte, error) {
			uploadedScenario, uploadedPath = scenario, path
			return []byte(`{
				"run_id":"win-hello-desktop-20261229-120000",
				"scenario":"hello-desktop",
				"pack_sha256":"sha256:` + strings.Repeat("a", 64) + `",
				"summary_capture_id":"summary-capture",
				"authority":"private_capture_only",
				"proof_authority":false,
				"recordings":[{"recording_id":"rec-install","kind":"install","capture_id":"capture-1"}]
			}`), nil
		},
	}
	modes := cliapptest.RunPrimitiveHandlerModes(t, commands.windowsImportPrimitive(), windowsImportSchema(), []string{"hello-desktop", "--pack", packPath}, nil)
	if modes.HumanErr != nil || modes.JSONErr != nil {
		t.Fatalf("windows-import errors: human=%v json=%v", modes.HumanErr, modes.JSONErr)
	}
	if uploadedScenario != "hello-desktop" || uploadedPath != packPath {
		t.Fatalf("upload target = %q/%q", uploadedScenario, uploadedPath)
	}
	if !strings.Contains(modes.Human, "win-hello-desktop-20261229-120000") || !strings.Contains(modes.Human, "proof authority: false") {
		t.Fatalf("human output = %q", modes.Human)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(modes.JSON), &decoded); err != nil {
		t.Fatalf("json output: %v (%q)", err, modes.JSON)
	}
	if decoded["run_id"] != "win-hello-desktop-20261229-120000" || decoded["proof_authority"] != false {
		t.Fatalf("json receipt = %#v", decoded)
	}
}

func TestWindowsImportRejectsMissingPack(t *testing.T) {
	commands := &Commands{}
	modes := cliapptest.RunPrimitiveHandlerModes(t, commands.windowsImportPrimitive(), windowsImportSchema(), []string{"hello-desktop", "--pack", filepath.Join(t.TempDir(), "missing.zip")}, nil)
	if modes.HumanErr == nil || !strings.Contains(modes.HumanErr.Error(), "open evidence pack") {
		t.Fatalf("missing pack error = %v", modes.HumanErr)
	}
}
