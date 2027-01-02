package projectcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/project"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func TestParseStatusRequestRejectsConflictingFilters(t *testing.T) {
	if _, err := ParseStatusRequest([]string{"--resources", "--scenarios"}); err == nil {
		t.Fatal("expected conflict error")
	}
}

func TestParseSetupOptionsAcceptsFlags(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"--environment", "minimal", "--resources", "none", "--yes", "yes", "--sudo-mode", "skip", "--result-file", "/tmp/setup-result.json", "--dry-run", "--bootstrap-only", "--maintenance-window"})
	if err != nil {
		t.Fatalf("ParseSetupOptions: %v", err)
	}
	want := projectsetup.Options{
		Environment:       "minimal",
		Resources:         "none",
		Yes:               "yes",
		SudoMode:          "skip",
		MaintenanceWindow: true,
		ResultPath:        "/tmp/setup-result.json",
		DryRun:            true,
		BootstrapOnly:     true,
	}
	if opts != want {
		t.Fatalf("opts = %+v, want %+v", opts, want)
	}
}

func TestParseSetupOptionsProfileCanonicalizesAndValidates(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"--profile", "presence"})
	if err != nil {
		t.Fatalf("ParseSetupOptions(profile): %v", err)
	}
	if opts.Profile != projectsetup.ProfileMinimal {
		t.Fatalf("Profile = %q, want %q", opts.Profile, projectsetup.ProfileMinimal)
	}
	if _, err := ParseSetupOptions([]string{"--profile", "staging"}); err == nil {
		t.Fatal("unknown setup profile was accepted")
	}
}

func TestSetupHelpDescribesCurrentPrivilegeBoundaries(t *testing.T) {
	help := SetupHelpText()
	for _, want := range []string{
		"Linux uses a lazy",
		"typed session",
		"other safeguards may",
		"one password prompt is not assured",
		"macOS retains per-operation sudo",
		"Windows requires Administrator",
		"--profile minimal",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("setup help missing %q", want)
		}
	}
	for _, stale := range []string{"in-process", "whole", "outside the onboarding flow"} {
		if strings.Contains(help, stale) {
			t.Errorf("setup help contains stale privilege claim %q", stale)
		}
	}
}

func TestParseDevelopOptionsAcceptsAPIOnlyRestart(t *testing.T) {
	opts, err := ParseDevelopOptions([]string{"--restart-api", "--resources", "none", "--scenarios", "none"})
	if err != nil {
		t.Fatalf("ParseDevelopOptions: %v", err)
	}
	if !opts.RestartAPI || opts.Resources != "none" || opts.Scenarios != "none" {
		t.Fatalf("options = %+v, want API-only restart with other services left selected as none", opts)
	}
	if _, err := ParseSetupOptions([]string{"--restart-api"}); err == nil {
		t.Fatal("setup must not accept the develop-only --restart-api flag")
	}
}

func TestParseSetupOptionsMaintenanceWindowDefaultsFalse(t *testing.T) {
	opts, err := ParseSetupOptions(nil)
	if err != nil {
		t.Fatalf("ParseSetupOptions: %v", err)
	}
	if opts.MaintenanceWindow {
		t.Fatal("MaintenanceWindow = true without --maintenance-window")
	}
}

func TestParseSetupProfilesSubcommand(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"profiles", "--json"})
	if err != nil {
		t.Fatalf("ParseSetupOptions(profiles): %v", err)
	}
	if opts.Subcommand != "profiles" || !opts.JSON {
		t.Fatalf("opts = %+v, want profiles with JSON", opts)
	}
	if _, err := ParseSetupOptions([]string{"profiles", "--unexpected"}); err == nil {
		t.Fatal("profiles accepted an unexpected option")
	}
}

func TestParseSetupOptionsStatusSubcommand(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"status", "--environment", "minimal"})
	if err != nil {
		t.Fatalf("ParseSetupOptions(status): %v", err)
	}
	if opts.Subcommand != "status" {
		t.Fatalf("Subcommand = %q, want status", opts.Subcommand)
	}
	if opts.Environment != "minimal" {
		t.Fatalf("Environment = %q", opts.Environment)
	}
}

func TestParseSetupScenarioScopedHostRequirements(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"scenario", "scenario-to-cloud", "--dry-run", "--include-optional", "--sudo-mode", "ask"})
	if err != nil {
		t.Fatalf("ParseSetupOptions: %v", err)
	}
	if opts.Subcommand != "scenario" || opts.ScenarioName != "scenario-to-cloud" || !opts.DryRun || !opts.IncludeOptional || opts.SudoMode != "ask" {
		t.Fatalf("unexpected setup scenario options: %+v", opts)
	}
	if _, err := ParseSetupOptions([]string{"scenario", "scenario-to-cloud", "--sudo-mode", "root"}); err == nil {
		t.Fatal("expected invalid sudo mode to be rejected")
	}
}

func TestParseSetupBrokerHasNarrowOptions(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"broker", "--sudo-mode=ask", "--dry-run", "--json"})
	if err != nil || opts.Subcommand != "broker" || opts.SudoMode != "ask" || !opts.DryRun || !opts.JSON {
		t.Fatalf("opts=%+v err=%v", opts, err)
	}
	for _, args := range [][]string{{"broker", "--scenarios=all"}, {"broker", "--bootstrap-only"}, {"broker", "--sudo-mode=anything"}} {
		if _, err := ParseSetupOptions(args); err == nil {
			t.Fatalf("broker accepted wider setup args %v", args)
		}
	}
}

func TestParseSetupOptionsExplainRequiresName(t *testing.T) {
	if _, err := ParseSetupOptions([]string{"explain"}); err == nil {
		t.Fatal("expected explain to require a name")
	}
}

func TestParseSetupOptionsExplainAcceptsName(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"explain", "mcelog"})
	if err != nil {
		t.Fatalf("ParseSetupOptions(explain mcelog): %v", err)
	}
	if opts.Subcommand != "explain" {
		t.Fatalf("Subcommand = %q", opts.Subcommand)
	}
	if opts.ExplainName != "mcelog" {
		t.Fatalf("ExplainName = %q", opts.ExplainName)
	}
}

func TestParseSetupOptionsExplainAcceptsProfileAndSelectors(t *testing.T) {
	opts, err := ParseSetupOptions([]string{"explain", "mcelog", "--profile", "presence", "--include-optional"})
	if err != nil {
		t.Fatalf("ParseSetupOptions(explain profile): %v", err)
	}
	if opts.ExplainName != "mcelog" || opts.Profile != projectsetup.ProfileMinimal || !opts.IncludeOptional {
		t.Fatalf("explain options = %+v", opts)
	}
	if _, err := ParseSetupOptions([]string{"explain", "mcelog", "--profile", "staging"}); err == nil {
		t.Fatal("explain accepted an unknown profile")
	}
}

func TestParseCleanupRequestRejectsUnknownTarget(t *testing.T) {
	if _, err := ParseCleanupRequest([]string{"bogus"}); err == nil {
		t.Fatal("expected cleanup target error")
	}
}

func TestParseCleanupRequestAcceptsTemplateValidationTarget(t *testing.T) {
	req, err := ParseCleanupRequest([]string{"template-validation", "--dry-run", "--older-than", "24h", "--include-retained", "--run", "run-1"})
	if err != nil {
		t.Fatalf("ParseCleanupRequest: %v", err)
	}
	if req.Target != "template-validation" {
		t.Fatalf("target = %q", req.Target)
	}
	args := strings.Join(req.Args, " ")
	for _, want := range []string{"--dry-run", "--older-than 24h", "--include-retained", "--run run-1"} {
		if !strings.Contains(args, want) {
			t.Fatalf("args = %q, want %q", args, want)
		}
	}
}

func TestParseDiagnosePortRequestRejectsInvalidPort(t *testing.T) {
	if _, err := ParseDiagnosePortRequest([]string{"bogus"}); err == nil {
		t.Fatal("expected invalid port error")
	}
}

func TestParseDiagnosePortRequestRejectsOutOfRange(t *testing.T) {
	for _, v := range []string{"0", "-1", "65536", "99999"} {
		if _, err := ParseDiagnosePortRequest([]string{v}); err == nil {
			t.Fatalf("expected out-of-range port error for %q", v)
		}
	}
}

func TestParseDiagnosePortRequestAcceptsBoundaries(t *testing.T) {
	for _, v := range []string{"1", "65535"} {
		if _, err := ParseDiagnosePortRequest([]string{v}); err != nil {
			t.Fatalf("unexpected error for port %q: %v", v, err)
		}
	}
}

func TestParseOrphansRequestDryRunRequiresKill(t *testing.T) {
	if _, err := ParseOrphansRequest([]string{"--dry-run"}); err == nil {
		t.Fatal("expected error: --dry-run alone should be rejected")
	}
}

func TestParseOrphansRequestKillWithDryRun(t *testing.T) {
	req, err := ParseOrphansRequest([]string{"kill", "--dry-run"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !req.Kill || !req.DryRun {
		t.Fatalf("req = %+v, want Kill=true DryRun=true", req)
	}
}

func TestRenderOrphansResponseDryRunHumanListsPIDs(t *testing.T) {
	var stdout bytes.Buffer
	err := RenderOrphansResponse(&stdout, cliout.FormatHuman, OrphansResponse{
		List:   []maintenance.SystemProcess{{PID: 999, PPID: 1, Command: "scenario-api"}},
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("RenderOrphansResponse: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, "[dry-run]") {
		t.Fatalf("stdout = %q", output)
	}
	if !strings.Contains(output, "999") {
		t.Fatalf("stdout missing pid: %q", output)
	}
	if !strings.Contains(output, "Re-run without --dry-run") {
		t.Fatalf("stdout missing re-run hint: %q", output)
	}
}

func TestRenderOrphansResponseHumanEmpty(t *testing.T) {
	var stdout bytes.Buffer
	if err := RenderOrphansResponse(&stdout, cliout.FormatHuman, OrphansResponse{}); err != nil {
		t.Fatalf("RenderOrphansResponse: %v", err)
	}
	if !strings.Contains(stdout.String(), "No orphaned Vrooli processes found.") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRenderOrphansResponseHumanHandlesKillReport(t *testing.T) {
	var stdout bytes.Buffer
	err := RenderOrphansResponse(&stdout, cliout.FormatHuman, OrphansResponse{
		KillReport: &control.StopReport{
			Stopped: []control.ResultItem{control.Stopped("123", "sleep 30")},
		},
	})
	if err != nil {
		t.Fatalf("RenderOrphansResponse: %v", err)
	}
	if got := stdout.String(); !strings.Contains(got, "Stopped orphan PID 123") {
		t.Fatalf("stdout = %q", got)
	}
}

func TestRenderDoctorReportJSONIncludesChecks(t *testing.T) {
	var stdout bytes.Buffer
	report := project.DoctorReport{
		Checks: []project.DoctorCheck{{Name: "jq", Status: "ok"}},
	}
	if err := RenderDoctorReport(&stdout, cliout.FormatJSON, report); err != nil {
		t.Fatalf("RenderDoctorReport: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, stdout.String())
	}
	if decoded["success"] != true {
		t.Fatalf("success: want true, got %v", decoded["success"])
	}
	if _, ok := decoded["checks"].([]any); !ok {
		t.Fatalf("checks missing/wrong type: %v", decoded["checks"])
	}
}

func TestRenderStopReportHumanIncludesFailures(t *testing.T) {
	var stdout bytes.Buffer
	report := control.StopReport{
		Stopped: []control.ResultItem{control.Stopped("alpha", "Stopped successfully")},
		Failed:  []control.ResultItem{control.Failed("beta", errors.New("boom"))},
	}
	if err := RenderStopReport(&stdout, cliout.FormatHuman, report); err != nil {
		t.Fatalf("RenderStopReport: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, "Stopped alpha") || !strings.Contains(output, "Failed beta: boom") {
		t.Fatalf("stdout = %q", output)
	}
}

func TestRenderLocksResponseHidesExpiredClaimsUnlessShowAll(t *testing.T) {
	resp := LocksResponse{
		RuntimeClaims: []maintenance.RuntimeClaimInfo{
			{Port: 21234, Scenario: "alpha", ClaimStatus: "bound"},
			{Port: 21235, Scenario: "beta", ClaimStatus: "expired"},
			{Port: 21236, Scenario: "gamma", ClaimStatus: "expired"},
		},
	}

	var hidden bytes.Buffer
	if err := RenderLocksResponse(&hidden, cliout.FormatHuman, resp); err != nil {
		t.Fatalf("RenderLocksResponse: %v", err)
	}
	output := hidden.String()
	if strings.Contains(output, "21235") || strings.Contains(output, "21236") {
		t.Fatalf("expired claims should be hidden by default: %q", output)
	}
	if !strings.Contains(output, "(+2 expired claims hidden — use --all)") {
		t.Fatalf("missing hidden-count footer: %q", output)
	}

	resp.ShowAll = true
	var all bytes.Buffer
	if err := RenderLocksResponse(&all, cliout.FormatHuman, resp); err != nil {
		t.Fatalf("RenderLocksResponse(--all): %v", err)
	}
	if !strings.Contains(all.String(), "21235") || !strings.Contains(all.String(), "21236") {
		t.Fatalf("--all must show expired claims: %q", all.String())
	}
	if strings.Contains(all.String(), "hidden") {
		t.Fatalf("--all must not print a hidden footer: %q", all.String())
	}

	// JSON output must carry the full set regardless of ShowAll.
	resp.ShowAll = false
	var asJSON bytes.Buffer
	if err := RenderLocksResponse(&asJSON, cliout.FormatJSON, resp); err != nil {
		t.Fatalf("RenderLocksResponse(json): %v", err)
	}
	var decoded struct {
		RegistryClaims []map[string]any `json:"registry_claims"`
	}
	if err := json.Unmarshal(asJSON.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, asJSON.String())
	}
	if len(decoded.RegistryClaims) != 3 {
		t.Fatalf("JSON must never be filtered: got %d claims, want 3", len(decoded.RegistryClaims))
	}
}

func TestParseLocksRequestAcceptsAllFlag(t *testing.T) {
	req, err := ParseLocksRequest([]string{"--all"})
	if err != nil {
		t.Fatalf("ParseLocksRequest(--all): %v", err)
	}
	if !req.ShowAll || req.Clean {
		t.Fatalf("req = %#v", req)
	}
	req, err = ParseLocksRequest(nil)
	if err != nil {
		t.Fatalf("ParseLocksRequest(): %v", err)
	}
	if req.ShowAll {
		t.Fatal("ShowAll must default to false")
	}
}

func TestParseLocksRequestRejectsAllWithClean(t *testing.T) {
	if _, err := ParseLocksRequest([]string{"clean", "--all"}); err == nil {
		t.Fatal("expected --all with `clean` to be rejected; clean filters nothing")
	}
	// `clean` alone stays valid.
	req, err := ParseLocksRequest([]string{"clean"})
	if err != nil {
		t.Fatalf("ParseLocksRequest(clean): %v", err)
	}
	if !req.Clean || req.ShowAll {
		t.Fatalf("req = %#v", req)
	}
}

func TestStopAndLocksReportPreserveObservationsWithoutStoppedClaim(t *testing.T) {
	report := control.StopReport{Observed: []control.ResultItem{{Name: "model", Message: "skipped idle-unload: target changed"}}, Message: control.StopSummary(0, 0)}
	for _, mode := range []string{"stop", "locks"} {
		for _, format := range []cliout.Format{cliout.FormatJSON, cliout.FormatHuman} {
			t.Run(mode+"/"+string(format), func(t *testing.T) {
				var out bytes.Buffer
				var err error
				if mode == "stop" {
					err = RenderStopReport(&out, format, report)
				} else {
					err = RenderLocksResponse(&out, format, LocksResponse{CleanReport: &report})
				}
				if err != nil {
					t.Fatal(err)
				}
				if format == cliout.FormatJSON {
					var payload struct {
						Data struct {
							Stopped  []any                            `json:"stopped"`
							Observed []struct{ Name, Message string } `json:"observed"`
						}
					}
					if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
						t.Fatal(err)
					}
					if len(payload.Data.Stopped) != 0 || len(payload.Data.Observed) != 1 || payload.Data.Observed[0].Message != report.Observed[0].Message {
						t.Fatalf("observation dropped/misclassified: %s", out.String())
					}
				} else if !strings.Contains(out.String(), "Observed model: skipped idle-unload: target changed") || strings.Contains(out.String(), "Stopped model") || strings.Contains(out.String(), "No stale registry state") {
					t.Fatalf("misleading human report: %s", out.String())
				}
			})
		}
	}
}
