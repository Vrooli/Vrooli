package resourcecli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/resources"
)

func TestWriteStatusHumanIncludesCoreMetadata(t *testing.T) {
	healthy := false
	status := resources.Status{
		Resource: resources.Resource{
			Name:        "fixture",
			Enabled:     true,
			ControlMode: "manifest-native",
			Driver:      "external-cli",
		},
		Installed:  true,
		Running:    false,
		Healthy:    &healthy,
		Message:    "available",
		ProbeError: "probe failed",
	}

	var stdout bytes.Buffer
	if err := WriteStatus(&stdout, cliout.FormatHuman, status); err != nil {
		t.Fatalf("WriteStatus: %v", err)
	}
	output := stdout.String()
	for _, want := range []string{"fixture", "manifest-native", "external-cli", "Probe Error"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in output:\n%s", want, output)
		}
	}
}

func TestWriteControlReportJSONIncludesEnvelope(t *testing.T) {
	var stdout bytes.Buffer
	report := control.StopReport{
		Stopped: []control.ResultItem{control.Stopped("fixture", "Stopped successfully")},
	}
	if err := WriteControlReport(&stdout, cliout.FormatJSON, "report", "Stopped", report, report.Stopped, nil); err != nil {
		t.Fatalf("WriteControlReport: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, `"success": true`) || !strings.Contains(output, `"report":`) {
		t.Fatalf("output = %s", output)
	}
}

func TestWriteBlueprintSearchHumanIncludesRows(t *testing.T) {
	var stdout bytes.Buffer
	err := WriteBlueprintSearch(&stdout, cliout.FormatHuman, "cache", []resources.Blueprint{{
		Name:     "redis",
		Category: "storage",
		Status:   "ready",
		Summary:  "cache",
	}})
	if err != nil {
		t.Fatalf("WriteBlueprintSearch: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, "redis") || !strings.Contains(output, "storage") {
		t.Fatalf("output = %s", output)
	}
}

func TestWriteSchemaValidationReportHumanIncludesMissingReferences(t *testing.T) {
	var stdout bytes.Buffer
	report := resources.ResourceSchemaValidationReport{
		Passed:        false,
		ResourceCount: 1,
		MissingReferences: []resources.ScenarioResourceReference{{
			Scenario:     "alpha",
			Resource:     "n8n",
			ManifestPath: "/repo/scenarios/alpha/.vrooli/service.json",
		}},
	}
	if err := WriteSchemaValidationReport(&stdout, cliout.FormatHuman, report); err != nil {
		t.Fatalf("WriteSchemaValidationReport: %v", err)
	}
	output := stdout.String()
	for _, want := range []string{"Resource schema validation failed", "alpha", "n8n"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in output:\n%s", want, output)
		}
	}
}

func TestCommandHelpTextIncludesStandardLifecycleCommands(t *testing.T) {
	for _, command := range []CommandID{CommandInstall, CommandUninstall, CommandStart, CommandRestart, CommandStop, CommandLogs} {
		text := CommandHelpText(command)
		if !strings.Contains(strings.ToLower(text), "vrooli resource "+strings.ToLower(string(command))) {
			t.Fatalf("help for %s missing usage line:\n%s", command, text)
		}
		if !strings.Contains(strings.ToLower(text), "<name>") {
			t.Fatalf("help for %s missing positional help:\n%s", command, text)
		}
	}
}

func TestResourceNoReclaimCommandScope(t *testing.T) {
	for _, args := range [][]string{{"songgen", "--no-reclaim"}, {"--no-reclaim", "songgen"}} {
		req, err := ParseControlRequest("start", args)
		if err != nil || req.Name != "songgen" || !req.NoReclaim {
			t.Fatalf("parse %v = %+v, %v", args, req, err)
		}
	}
	for _, action := range []string{"restart", "stop", "logs", "uninstall"} {
		if _, err := ParseControlRequest(action, []string{"songgen", "--no-reclaim"}); err == nil {
			t.Errorf("accepted start-only policy on %s", action)
		}
	}
}

func TestResourceStartClaimReuseRequiresStrictAdmission(t *testing.T) {
	for _, tc := range []struct {
		args      []string
		wantID    string
		wantMin   int64
		wantError bool
	}{
		{args: []string{"ollama", "--no-reclaim", "--capacity-claim-id", "claim-123", "--capacity-claim-min-bytes", "1024"}, wantID: "claim-123", wantMin: 1024},
		{args: []string{"ollama", "--no-reclaim", "--capacity-claim-id", "claim-123"}, wantError: true},
		{args: []string{"ollama", "--capacity-claim-id", "claim-123"}, wantError: true},
		{args: []string{"ollama", "--capacity-claim-min-bytes", "1024"}, wantError: true},
	} {
		req, err := ParseControlRequest("start", tc.args)
		if (err != nil) != tc.wantError || (err == nil && (req.CapacityClaimID != tc.wantID || req.CapacityClaimMinBytes != tc.wantMin)) {
			t.Fatalf("parse %v = %+v, %v", tc.args, req, err)
		}
	}
	if _, err := ParseControlRequest("restart", []string{"ollama", "--no-reclaim", "--capacity-claim-id", "claim-123"}); err == nil {
		t.Fatal("accepted owner claim reuse on restart")
	}
}
