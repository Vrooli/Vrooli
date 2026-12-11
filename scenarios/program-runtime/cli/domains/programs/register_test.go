package programs

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"

	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	programsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs/programs_v1connect"
)

func TestProgramListReportHasOneRowPerProgram(t *testing.T) {
	report := (&handlers{}).listReport(nil, &programsv1.ListProgramsResponse{Programs: []*programsv1.Program{{Id: "p1", SessionId: "s1"}, {Id: "p2", SessionId: "s2"}}})
	if len(report.Results) != 2 {
		t.Fatalf("results=%d, want 2", len(report.Results))
	}
}

func TestPortfolioReportShowsVerifiedShareAndEveryExclusion(t *testing.T) {
	report := (&handlers{}).portfolioReport(nil, &programsv1.PortfolioStatsResponse{
		EligibleRunDenominator: 4, VerifiedAgentRuns: 1,
		AgentIdentityAbsentRuns: 2, AgentIdentityPresentUnverifiedRuns: 1,
		AgentIdentityVerifiedRuns: 1, AgentIdentityInconsistentRuns: 1,
		EligibilityExclusions: []*programsv1.PortfolioEligibilityExclusion{
			{Reason: "test", Runs: 3}, {Reason: "ad_hoc", Runs: 2},
		},
		Rows:        []*programsv1.ProgramPortfolioRow{{Name: "test-genie.run-evidence", Runs: 5, AgentRuns: 3, OperatorRuns: 2}},
		WindowStart: "2026-10-26T00:00:00Z", WindowEnd: "2026-11-25T00:00:00Z",
		EligibilityScope: "frozen portfolio window",
	})

	joined := strings.Join(report.Summary, "\n")
	for _, expected := range []string{
		"Verified agent share: 1/4 eligible program invocations (25.0%).",
		"Agent caller identity: absent=2 present-but-unverified=1 verified=1 inconsistent=1.",
		"Eligibility exclusions: ad_hoc=2, test=3",
		"Eligibility scope: frozen portfolio window",
		"Window: 2026-10-26T00:00:00Z to 2026-11-25T00:00:00Z.",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("summary missing %q: %s", expected, joined)
		}
	}
	if len(report.Results) != 1 || !strings.Contains(report.Results[0], "test-genie.run-evidence") {
		t.Fatalf("program-scoped portfolio row=%v", report.Results)
	}
}

type portfolioRequestCapture struct {
	programsconnect.UnimplementedProgramServiceHandler
	request  *programsv1.PortfolioStatsRequest
	response *programsv1.PortfolioStatsResponse
}

func (s *portfolioRequestCapture) PortfolioStats(_ context.Context, req *connect.Request[programsv1.PortfolioStatsRequest]) (*connect.Response[programsv1.PortfolioStatsResponse], error) {
	s.request = req.Msg
	return connect.NewResponse(s.response), nil
}

func TestPortfolioPassesExactProgramFilterToReadOnlyService(t *testing.T) {
	for _, exactProgram := range []string{"test-genie.run-evidence"} {
		t.Run(exactProgram, func(t *testing.T) {
			service := &portfolioRequestCapture{response: &programsv1.PortfolioStatsResponse{
				ProgramsExecuted: 8, PortfolioRunCount: 8, EligibleRunDenominator: 5, VerifiedAgentRuns: 1,
				AgentIdentityAbsentRuns: 1, AgentIdentityPresentUnverifiedRuns: 1,
				AgentIdentityVerifiedRuns: 1, AgentIdentityInconsistentRuns: 1,
				EligibilityExclusions: []*programsv1.PortfolioEligibilityExclusion{{Reason: "ad_hoc", Runs: 0}, {Reason: "test", Runs: 1}, {Reason: "replay", Runs: 1}, {Reason: "unknown_provenance", Runs: 1}},
				Rows:                  []*programsv1.ProgramPortfolioRow{{Name: exactProgram, Runs: 8}},
				WindowStart:           "2026-10-26T12:00:00Z", WindowEnd: "2026-11-25T12:00:00Z",
			}}
			_, handler := programsconnect.NewProgramServiceHandler(service)
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := programsconnect.NewProgramServiceClient(server.Client(), server.URL)
			h := &handlers{client: client}
			ctx, err := cliapp.NewTestRunContextFromArgs(
				cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "window-days"}, {Name: "scenario"}, {Name: "program-name"}, {Name: "provenance"}, {Name: "include-ad-hoc", Bool: true}}},
				[]string{"--program-name", exactProgram, "--window-days", "30"}, nil, nil, nil,
			)
			if err != nil {
				t.Fatal(err)
			}
			response, err := h.portfolio(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if service.request == nil || service.request.GetProgramName() != exactProgram || service.request.GetWindowDays() != 30 {
				t.Fatalf("request=%v", service.request)
			}
			if response.GetEligibleRunDenominator() != 5 || response.GetVerifiedAgentRuns() != 1 || len(response.GetRows()) != 1 || response.GetRows()[0].GetName() != exactProgram {
				t.Fatalf("program-scoped response=%v", response)
			}
			report := h.portfolioReport(nil, response)
			joined := strings.Join(report.Summary, "\n")
			for _, expected := range []string{"Window: 2026-10-26T12:00:00Z to 2026-11-25T12:00:00Z.", "Verified agent share: 1/5 eligible program invocations", "ad_hoc=0, replay=1, test=1, unknown_provenance=1"} {
				if !strings.Contains(joined, expected) {
					t.Fatalf("CLI summary missing %q: %s", expected, joined)
				}
			}
		})
	}
}

type mineFailuresRequestCapture struct {
	programsconnect.UnimplementedProgramServiceHandler
	request  *programsv1.MineFailuresRequest
	response *programsv1.MineFailuresResponse
}

func (s *mineFailuresRequestCapture) MineFailures(_ context.Context, req *connect.Request[programsv1.MineFailuresRequest]) (*connect.Response[programsv1.MineFailuresResponse], error) {
	s.request = req.Msg
	return connect.NewResponse(s.response), nil
}

func TestMinePassesExactWindowAndReportsClassAndOwnerEvidence(t *testing.T) {
	service := &mineFailuresRequestCapture{response: &programsv1.MineFailuresResponse{
		WindowStart: "2026-11-24T18:09:20Z", WindowEnd: "2026-12-08T18:09:20Z",
		WindowRunCount: 12, RunDenominator: 10, FailedRunCount: 4, UnsettledRunCount: 2,
		AmbiguousIdentityRunCount: 1, TestRunsExcluded: 3, TestFailuresExcluded: 1,
		OtherProvenanceRunsExcluded: 2, TotalFailureClasses: 6, ClassTruncated: true,
		TotalFailureGroups: 8, Truncated: true,
		TopClasses: []*programsv1.FailureClassSummary{{Shape: "unresolved_name", Count: 3, FirstSeen: "2026-11-25T00:00:00Z", LastSeen: "2026-12-03T00:00:00Z"}},
		Shapes:     []*programsv1.FailureShape{{Shape: "unresolved_name", Count: 2, CallerRef: "verified-caller-01", Provenance: programsv1.Provenance_PROVENANCE_AGENT, EffectReceiptStatus: "unknown_no_domain_owner_receipt_joined", RetryRecoveryStatus: "unknown_no_linked_retry_or_recovery_record"}},
	}}
	_, handler := programsconnect.NewProgramServiceHandler(service)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := programsconnect.NewProgramServiceClient(server.Client(), server.URL)
	h := &handlers{client: client}
	ctx, err := cliapp.NewTestRunContextFromArgs(
		cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "include-operator", Bool: true}, {Name: "since"}, {Name: "until"}, {Name: "window-days"}, {Name: "top-limit"}}},
		[]string{"--since", "2026-11-24T18:09:20Z", "--until", "2026-12-08T18:09:20Z", "--top-limit", "5"}, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := h.mine(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if service.request == nil || service.request.GetSince() != "2026-11-24T18:09:20Z" || service.request.GetUntil() != "2026-12-08T18:09:20Z" || service.request.GetTopLimit() != 5 {
		t.Fatalf("request=%v", service.request)
	}
	report := h.failureReport(ctx, response)
	joined := strings.Join(report.Summary, "\n") + "\n" + strings.Join(report.Results, "\n")
	for _, expected := range []string{"Window: [2026-11-24T18:09:20Z, 2026-12-08T18:09:20Z).", "terminal denominator=10", "ambiguous identity=1", "class unresolved_name — count=3", "receipt=unknown_no_domain_owner_receipt_joined", "recovery=unknown_no_linked_retry_or_recovery_record"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("failure report missing %q: %s", expected, joined)
		}
	}
}

func TestMineRejectsIncompleteOrConflictingWindowFlags(t *testing.T) {
	h := &handlers{}
	for _, args := range [][]string{
		{"--since", "2026-11-24T18:09:20Z"},
		{"--until", "2026-12-08T18:09:20Z"},
		{"--since", "2026-11-24T18:09:20Z", "--until", "2026-12-08T18:09:20Z", "--window-days", "14"},
		{"--top-limit", "5"},
	} {
		ctx, err := cliapp.NewTestRunContextFromArgs(
			cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "include-operator", Bool: true}, {Name: "since"}, {Name: "until"}, {Name: "window-days"}, {Name: "top-limit"}}}, args, nil, nil, nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.mine(ctx); err == nil {
			t.Fatalf("args %v: expected invalid window", args)
		}
	}
}

func TestGroupName(t *testing.T) {
	if GroupName != "programs" {
		t.Fatal(GroupName)
	}
}

func TestProgramSourceReadsFileAndRejectsAmbiguousInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program.py")
	if err := os.WriteFile(path, []byte("print('file')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := programSource("", path)
	if err != nil || source != "print('file')\n" {
		t.Fatalf("source=%q err=%v", source, err)
	}
	if _, err := programSource("print('inline')", path); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("ambiguous source error=%v", err)
	}
}

func TestProgramSourceReadsStdin(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write.WriteString("print('stdin')"); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	previous := os.Stdin
	os.Stdin = read
	t.Cleanup(func() { os.Stdin = previous; _ = read.Close() })
	source, err := programSource("", "-")
	if err != nil || source != "print('stdin')" {
		t.Fatalf("source=%q err=%v", source, err)
	}
}

func TestProgramReportSummarisesLearningReceipt(t *testing.T) {
	receipt := `{"task_id":"t","attempt_id":"a","outcome":"verified_success","delivery":"delivered","attempts":[{"recall_status":"matched"}]}`
	report := (&handlers{}).programReport(nil, &programsv1.GetProgramResponse{Program: &programsv1.Program{Id: "p1", LearningJson: receipt}})
	if len(report.Summary) != 2 || report.Summary[1] != "Learning: outcome=verified_success delivery=delivered recall_status=matched." {
		t.Fatalf("summary=%q", report.Summary)
	}
	plain := (&handlers{}).programReport(nil, &programsv1.GetProgramResponse{Program: &programsv1.Program{Id: "p1"}})
	if len(plain.Summary) != 1 {
		t.Fatalf("summary=%q, want no learning line without a receipt", plain.Summary)
	}
	waited := (&handlers{}).waitReport(nil, &programsv1.WaitForProgramResponse{Terminal: true, Program: &programsv1.Program{Id: "p1", LearningJson: receipt}})
	if len(waited.Summary) != 2 || !strings.HasPrefix(waited.Summary[1], "Learning: ") {
		t.Fatalf("summary=%q", waited.Summary)
	}
}
