package evidence

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"scenario-to-desktop-api/captures"
	"scenario-to-desktop-api/smoketest"
	"strings"
)

type fakeEvidenceClient struct {
	request *evidencev1.ReportTargetVerdictRequest
	err     error
	missing bool
}

type fakeClientUpdateReceiptClient struct {
	request *releasesv1.RecordClientUpdateReceiptRequest
}

func (f *fakeClientUpdateReceiptClient) RecordClientUpdateReceipt(_ context.Context, req *connect.Request[releasesv1.RecordClientUpdateReceiptRequest]) (*connect.Response[releasesv1.RecordClientUpdateReceiptResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(&releasesv1.RecordClientUpdateReceiptResponse{ReleaseId: req.Msg.GetReleaseId(), Accepted: true}), nil
}

func (f *fakeEvidenceClient) ReportTargetVerdict(_ context.Context, req *connect.Request[evidencev1.ReportTargetVerdictRequest]) (*connect.Response[evidencev1.ReportTargetVerdictResponse], error) {
	f.request = req.Msg
	if f.err != nil {
		return nil, f.err
	}
	if f.missing {
		return nil, nil
	}
	return connect.NewResponse(&evidencev1.ReportTargetVerdictResponse{Verdict: req.Msg.Verdict}), nil
}

func TestProducerMappersRoundTripAllContractFields(t *testing.T) {
	created := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	capture := captures.Capture{ID: "journey-1", Type: captures.CaptureJourney, FileSizeBytes: 123, Checksum: "sha256:abc", CreatedAt: created}
	ref := CaptureToEvidenceRef(capture)
	if ref.Producer != "scenario-to-desktop" || ref.ArtifactId != capture.ID || ref.Kind != string(capture.Type) || ref.SizeBytes != 123 || ref.Checksum != capture.Checksum || !ref.CreatedAt.AsTime().Equal(created) {
		t.Fatalf("capture mapper dropped fields: %#v", ref)
	}
	node, job := "node-1", "job-1"
	target := TargetToEvidenceTarget(&domainv1.EvidenceTarget{Kind: domainv1.EvidenceTarget_KIND_BRIDGE_NODE, BridgeNodeId: &node, BridgeJobId: &job}, "Windows")
	if target.Ramp != "scenario-to-desktop" || target.Platform != "desktop" || target.Os != "windows" || target.DeviceKind != commonv1.DeviceKind_DEVICE_KIND_PHYSICAL || target.GetBridgeNodeId() != node || target.GetBridgeJobId() != job {
		t.Fatalf("target mapper dropped fields: %#v", target)
	}
}

func privateJourney() smoketest.EvidenceReportInput {
	observed := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	return smoketest.EvidenceReportInput{
		ProfileID: "profile-1", GitCommit: "deadbeef", ScenarioName: "demo",
		ArtifactDigest: "sha256:" + strings.Repeat("1", 64), Platform: "linux-x64", RunID: "run-1", Disposition: "pass",
		Target: &domainv1.EvidenceTarget{Kind: domainv1.EvidenceTarget_KIND_LOCAL},
		Captures: []captures.Capture{
			{ID: "journey-1", ScenarioName: "demo", SourceSession: "smoke-test:run-1", Type: captures.CaptureJourney, FileSizeBytes: 10, Checksum: "sha256:" + strings.Repeat("a", 64), CreatedAt: observed, Filename: "/private/path"},
			{ID: "recording-1", ScenarioName: "demo", SourceSession: "smoke-test:run-1", Type: captures.CaptureRecording, FileSizeBytes: 20, Checksum: "sha256:" + strings.Repeat("b", 64), CreatedAt: observed.Add(time.Second)},
		},
	}
}

func TestReporterRetainsMeasuredJourneyOnly(t *testing.T) {
	for _, status := range []string{"pass", "degraded"} {
		input := privateJourney()
		input.Disposition = status
		fake := &fakeEvidenceClient{}
		if err := NewConnectReporter(fake).ReportJourney(context.Background(), input); err != nil {
			t.Fatal(err)
		}
		got := fake.request.GetVerdict()
		if got.GetEvidenceClass() != "desktop-journey" || got.GetCandidateId() != "" || got.GetTarget().GetOs() != "linux" || got.GetTarget().GetArchitecture() != "amd64" ||
			(got.GetDisposition() == commonv1.Disposition_DISPOSITION_PASSED) != (status == "pass") ||
			len(got.GetRefs()) != 2 || !got.GetCompletedAt().AsTime().Equal(input.Captures[1].CreatedAt) ||
			strings.Contains(got.String(), "/private/path") || !strings.Contains(got.GetDetail(), input.ArtifactDigest) {
			t.Fatalf("unexpected reported verdict: %v", got)
		}
	}
}
func TestReporterUnreachableFailsClosed(t *testing.T) {
	failure := errors.New("connection refused")
	reporter := NewConnectReporter(&fakeEvidenceClient{err: failure})
	if err := reporter.ReportJourney(context.Background(), privateJourney()); !errors.Is(err, failure) {
		t.Fatalf("expected unreachable deployment-manager error, got %v", err)
	}
	if err := NewConnectReporter(&fakeEvidenceClient{missing: true}).ReportJourney(context.Background(), privateJourney()); err == nil {
		t.Fatal("absent acknowledgement was accepted")
	}
}
func TestReporterRejectsUnmeasuredOrForeignReferences(t *testing.T) {
	for name, mutate := range map[string]func(*smoketest.EvidenceReportInput){
		"no digest":      func(i *smoketest.EvidenceReportInput) { i.ArtifactDigest = "" },
		"wrong platform": func(i *smoketest.EvidenceReportInput) { i.Platform = "unknown" },
		"wrong session":  func(i *smoketest.EvidenceReportInput) { i.Captures[0].SourceSession = "smoke-test:another" },
		"wrong scenario": func(i *smoketest.EvidenceReportInput) { i.Captures[0].ScenarioName = "other" },
		"no checksum":    func(i *smoketest.EvidenceReportInput) { i.Captures[1].Checksum = "" },
		"no timestamp":   func(i *smoketest.EvidenceReportInput) { i.Captures[1].CreatedAt = time.Time{} },
		"no bytes":       func(i *smoketest.EvidenceReportInput) { i.Captures[1].FileSizeBytes = 0 },
		"private path":   func(i *smoketest.EvidenceReportInput) { i.Captures[1].ID = "../private" },
		"stale":          func(i *smoketest.EvidenceReportInput) { i.Captures[0].VoidedAt = &i.Captures[0].CreatedAt },
		"only recording": func(i *smoketest.EvidenceReportInput) { i.Captures = i.Captures[1:] },
		"only journey":   func(i *smoketest.EvidenceReportInput) { i.Captures = i.Captures[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeEvidenceClient{}
			input := privateJourney()
			mutate(&input)
			if err := NewConnectReporter(fake).ReportJourney(context.Background(), input); err == nil || fake.request != nil {
				t.Fatalf("invalid request reached transport: %v", fake.request)
			}
		})
	}
}
func TestReporterRoutesFinalizedClientUpdateReceipt(t *testing.T) {
	client := &fakeClientUpdateReceiptClient{}
	reporter := &ConnectReporter{releases: client}
	observedAt := time.Now().UTC().Truncate(time.Second)
	if err := reporter.ReportClientUpdateReceipt(context.Background(), ClientUpdateReceiptInput{
		ReleaseID: "release-1", CandidateID: "candidate-1", PredecessorRef: "desktop-1.0", SuccessorDigest: "sha256:successor",
		TargetID: "linux-x64", VerifiedVersion: "2.0.0", ExternalReceipt: "update-1", ObservedAt: observedAt,
	}); err != nil {
		t.Fatal(err)
	}
	if client.request == nil || client.request.GetReceipt().GetOutcome() != releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_VERIFIED || client.request.GetReceipt().GetSuccessorDigest() != "sha256:successor" {
		t.Fatalf("unexpected owner receipt request: %v", client.request)
	}
}

func TestWindowsReportedOnlyAfterRestoredTaskReadback(t *testing.T) {
	client := &fakeClientUpdateReceiptClient{}
	reporter := &ConnectReporter{releases: client}
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	input := ClientUpdateReceiptInput{ReleaseID: "r", CandidateID: "c", TargetID: "win-x64", PredecessorRef: sha("0"), SuccessorDigest: sha("1"), VerifiedVersion: "1.1.0", ExternalReceipt: "receipt", ObservedAt: time.Now().UTC()}
	report := func() error { return reporter.ReportClientUpdateReceipt(context.Background(), input) }
	if report() == nil || client.request != nil {
		t.Fatal("reported an unbound update")
	}
	input.Windows = &releasesv1.WindowsClientReadback{
		FromVersion: "1.0.0", Installer: sha("1"), Download: "sha512:" + strings.Repeat("A", 86) + "==",
		InstallerBytes: 12, Executable: sha("2"), Uninstaller: sha("3"), Payload: sha("4"), Bytes: 99, Files: 7, SavedTask: sha("5"),
	}
	if report() == nil || client.request != nil {
		t.Fatal("reported before reopening work")
	}
	input.Windows.ReopenedTask = sha("5")
	if err := report(); err != nil || client.request.GetReceipt().GetWindows().GetPayload() != sha("4") {
		t.Fatal(err, client.request)
	}
}
