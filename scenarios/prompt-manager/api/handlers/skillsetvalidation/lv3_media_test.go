package skillsetvalidation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

const scoreATemporalReceiptSHA256 = "cc81cf92e89780cf7d7f70842979f23de4f144a20b650dd6b6416b401e645da6"

type lv3TemporalInventoryFixture struct {
	MasterSHA256                string                `json:"master_sha256"`
	SourceTemporalReceiptSHA256 string                `json:"source_temporal_receipt_sha256"`
	FPS                         float64               `json:"fps"`
	Events                      []lv3TemporalInterval `json:"events"`
	Windows                     []lv3TemporalWindow   `json:"windows"`
}

func loadRetainedLV3TemporalFixture(t *testing.T) lv3TemporalInventoryFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/lv3_score_a_temporal_inventory.json")
	if err != nil {
		t.Fatalf("read retained score-A temporal fixture: %v", err)
	}
	var fixture lv3TemporalInventoryFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode retained score-A temporal fixture: %v", err)
	}
	if fixture.MasterSHA256 != scoreAMasterSHA256 || fixture.FPS != expectedLV3TemporalFPS || fixture.SourceTemporalReceiptSHA256 != scoreATemporalReceiptSHA256 {
		t.Fatalf("fixture provenance does not bind expected master, frame rate, and source receipt")
	}
	return fixture
}

func TestValidateLV3TemporalInventoryMatchesRetainedScoreAFrames(t *testing.T) {
	fixture := loadRetainedLV3TemporalFixture(t)
	if err := validateLV3TemporalInventory(fixture.Events, fixture.Windows); err != nil {
		t.Fatalf("retained 14-event / 79-window inventory rejected: %v", err)
	}
}

func TestValidateLV3TemporalInventoryRejectsOneFrameEventTamper(t *testing.T) {
	fixture := loadRetainedLV3TemporalFixture(t)
	fixture.Events[7].LastFrame++
	if err := validateLV3TemporalInventory(fixture.Events, fixture.Windows); err == nil || !strings.Contains(err.Error(), "event 8") {
		t.Fatalf("one-frame event-bound tamper error = %v, want event 8 mismatch", err)
	}
}

func TestValidateLV3TemporalInventoryRejectsOneFrameWindowTamper(t *testing.T) {
	fixture := loadRetainedLV3TemporalFixture(t)
	fixture.Windows[0].FirstFrame++
	if err := validateLV3TemporalInventory(fixture.Events, fixture.Windows); err == nil || !strings.Contains(err.Error(), "timestamps do not match frame bounds") {
		t.Fatalf("one-frame raw-window tamper error = %v, want frame/time mismatch", err)
	}
}

func validLV3ReportFixture(t *testing.T) lv3Report {
	t.Helper()
	temporal := loadRetainedLV3TemporalFixture(t)
	data, err := os.ReadFile("testdata/lv3_positive_producer_report_matrix.json")
	if err != nil {
		t.Fatalf("read retained positive LV3 report fixture: %v", err)
	}
	var report lv3Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode valid LV3 report fixture: %v", err)
	}
	if report.ScoreA.MasterSHA256 != temporal.MasterSHA256 || report.ScoreA.TemporalReceiptSHA256 != temporal.SourceTemporalReceiptSHA256 {
		t.Fatalf("positive report fixture provenance differs from retained score-A temporal fixture")
	}
	return report
}

func TestValidateLV3ReportAcceptsCompleteRetainedMatrix(t *testing.T) {
	if err := validateLV3Report(validLV3ReportFixture(t)); err != nil {
		t.Fatalf("complete retained matrix rejected: %v", err)
	}
}

func TestValidateLV3ReportRejectsEveryComposedCaseMutation(t *testing.T) {
	names := make([]string, 0, len(expectedLV3Composed))
	for name := range expectedLV3Composed {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			report := validLV3ReportFixture(t)
			planted := expectedLV3Composed[name]
			gate := "source-stability"
			want := "fail"
			if len(planted) > 0 {
				gate = planted[0]
				if _, direct := report.SyntheticCases[0].Results[gate]; !direct {
					gate = "audio-and-plan-quality"
				}
				want = "pass"
			} else if strings.HasPrefix(name, "corpus-index-") {
				gate = "qr"
				want = "pass"
			}
			for i := range report.SyntheticCases {
				if report.SyntheticCases[i].Case == name {
					report.SyntheticCases[i].Results[gate] = want
					break
				}
			}
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("composed case %q gate %q", name, gate)) {
				t.Fatalf("single gate mutation error = %v, want case/gate-specific rejection", err)
			}
		})
	}
}

func TestValidateLV3ReportRejectsEveryAudioCaseMutation(t *testing.T) {
	names := make([]string, 0, len(expectedLV3Audio))
	for name := range expectedLV3Audio {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			report := validLV3ReportFixture(t)
			for i := range report.DecodedAudioCases {
				item := &report.DecodedAudioCases[i]
				if item.Case != name {
					continue
				}
				if len(expectedLV3Audio[name]) == 0 {
					item.Findings = append(item.Findings, struct {
						Gate   string `json:"gate"`
						Status string `json:"status"`
					}{Gate: "loop-similarity", Status: "fail"})
				} else {
					item.Findings[0].Status = "pass"
				}
			}
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("decoded audio case %q findings", name)) {
				t.Fatalf("single audio finding mutation error = %v, want case-specific rejection", err)
			}
		})
	}
}

func TestValidateLV3ReportRejectsEveryScoreAGateStatusMutation(t *testing.T) {
	names := make([]string, 0, len(expectedLV3ScoreA))
	for name := range expectedLV3ScoreA {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			report := validLV3ReportFixture(t)
			if expectedLV3ScoreA[name] == "pass" {
				report.ScoreA.Results[name] = "fail"
			} else {
				report.ScoreA.Results[name] = "pass"
			}
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("score-A gate %q status changed", name)) {
				t.Fatalf("single score-A status mutation error = %v, want gate-specific rejection", err)
			}
		})
	}
}

func TestValidateLV3ReportRejectsEachScoreAAudioPlanFindingTamper(t *testing.T) {
	for _, gate := range []string{"lufs", "seam-jump-db"} {
		t.Run(gate, func(t *testing.T) {
			report := validLV3ReportFixture(t)
			for i := range report.ScoreA.AudioPlanFindings {
				if report.ScoreA.AudioPlanFindings[i].Gate == gate {
					report.ScoreA.AudioPlanFindings[i].Status = "pass"
				}
			}
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("audio/plan finding %q", gate)) {
				t.Fatalf("single score-A audio finding mutation error = %v, want gate-specific rejection", err)
			}
		})
	}
}

func TestValidateLV3ReportRejectsEveryScoreATemporalEventTamper(t *testing.T) {
	for index := range expectedLV3TemporalIntervals {
		t.Run(fmt.Sprintf("event-%02d", index+1), func(t *testing.T) {
			report := validLV3ReportFixture(t)
			report.ScoreA.TemporalEvents[index].LastFrame++
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("event %d", index+1)) {
				t.Fatalf("one-frame temporal event mutation error = %v, want event-specific rejection", err)
			}
		})
	}
}

func TestValidateLV3ReportRejectsEveryScoreATemporalWindowTamper(t *testing.T) {
	for index := 0; index < expectedLV3TemporalWindowCount; index++ {
		t.Run(fmt.Sprintf("window-%02d", index+1), func(t *testing.T) {
			report := validLV3ReportFixture(t)
			report.ScoreA.TemporalWindows[index].FirstFrame++
			err := validateLV3Report(report)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("window %d", index+1)) {
				t.Fatalf("one-frame temporal window mutation error = %v, want window-specific rejection", err)
			}
		})
	}
}

func TestLV3RetainedEvidenceTrustBoundaryRejectsIdentityMutations(t *testing.T) {
	base := &scenariovalidationv1.RetainedEvidenceSet{Producer: "launch-video-production-gate-corpus", Target: "prompt-manager", ProducerReceiptId: "receipt-1", RunId: "run-1", CandidateIdentity: "ci:v1:known", CatalogDigest: "catalog-v1", Artifacts: []*commonv1.EvidenceRef{{Producer: "prompt-manager", ArtifactId: "artifact-1", Checksum: strings.Repeat("a", 64), SizeBytes: 1}}}
	tests := []struct {
		name string
		edit func(*scenariovalidationv1.RetainedEvidenceSet)
		want string
	}{
		{"producer", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.Producer = "foreign" }, "producer"},
		{"target", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.Target = "foreign" }, "target"},
		{"producer receipt ID", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.ProducerReceiptId = "" }, "receipt ID"},
		{"run ID", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.RunId = "" }, "run ID"},
		{"candidate identity", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.CandidateIdentity = "" }, "candidate identity"},
		{"catalog digest", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.CatalogDigest = "" }, "catalog digest"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := *base
			set.Artifacts = base.Artifacts
			tc.edit(&set)
			err := validateLV3EvidenceSetIdentity(&set)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("identity mutation error=%v, want field-specific %q", err, tc.want)
			}
		})
	}
}

func TestLV3RetainedEvidenceTrustBoundaryRejectsCatalogAndArtifactMutations(t *testing.T) {
	set := &scenariovalidationv1.RetainedEvidenceSet{CatalogDigest: "catalog-v1", Artifacts: []*commonv1.EvidenceRef{{Producer: "prompt-manager", ArtifactId: "report-1", Checksum: strings.Repeat("a", 64), SizeBytes: 3}}}
	for _, tc := range []struct {
		name    string
		catalog *runspb.ListRunArtifactsResponse
		want    string
	}{
		{"catalog digest", &runspb.ListRunArtifactsResponse{Digest: "catalog-tampered"}, "catalog digest"},
		{"legacy catalog", &runspb.ListRunArtifactsResponse{Digest: "catalog-v1", LegacyDiscovered: true}, "legacy-discovered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateLV3ArtifactCatalog(set, tc.catalog); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("catalog mutation error=%v, want %q", err, tc.want)
			}
		})
	}
	ref := set.Artifacts[0]
	if err := validateLV3CatalogArtifact(ref, &runspb.ArtifactRef{Id: ref.ArtifactId, SizeBytes: 2}); err == nil || !strings.Contains(err.Error(), "byte count") {
		t.Fatalf("catalog byte-count tamper error=%v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*commonv1.EvidenceRef)
		want string
	}{
		{"foreign artifact producer", func(r *commonv1.EvidenceRef) { r.Producer = "foreign" }, "producer"},
		{"missing artifact ID", func(r *commonv1.EvidenceRef) { r.ArtifactId = "" }, "artifact ID"},
		{"missing artifact digest", func(r *commonv1.EvidenceRef) { r.Checksum = "" }, "digest"},
		{"invalid artifact byte count", func(r *commonv1.EvidenceRef) { r.SizeBytes = -1 }, "byte count"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := *ref
			tc.edit(&changed)
			if err := validateLV3ArtifactReference(&changed); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("artifact mutation error=%v, want %q", err, tc.want)
			}
		})
	}
	if err := validateLV3ArtifactBytes(ref, []byte("bad")); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("artifact digest tamper error=%v", err)
	}
	tooShort := *ref
	tooShort.SizeBytes = 2
	if err := validateLV3ArtifactBytes(&tooShort, []byte("abc")); err == nil || !strings.Contains(err.Error(), "byte count") {
		t.Fatalf("artifact byte-count tamper error=%v", err)
	}
	good := []byte("abc")
	sum := sha256.Sum256(good)
	for _, label := range []string{"production-gate-test-report.json", "production-gate-retained-bundle.tar.gz"} {
		t.Run(label, func(t *testing.T) {
			valid := *ref
			valid.ArtifactId = label
			valid.Checksum = hex.EncodeToString(sum[:])
			valid.SizeBytes = int64(len(good))
			if err := validateLV3ArtifactBytes(&valid, good); err != nil {
				t.Fatalf("clean bytes rejected: %v", err)
			}
			if err := validateLV3ArtifactBytes(&valid, []byte("tampered")); err == nil || !strings.Contains(err.Error(), "byte count") {
				t.Fatalf("%s byte-count mutation error=%v", label, err)
			}
			if err := validateLV3ArtifactBytes(&valid, []byte("bad")); err == nil || !strings.Contains(err.Error(), "digest") {
				t.Fatalf("%s digest mutation error=%v", label, err)
			}
		})
	}
}

func TestLV3RequiredReportGateFieldsFailClosed(t *testing.T) {
	tests := []struct {
		name, want string
		mutate     func(*lv3Report)
	}{
		{"schema", "exact clean synthetic", func(r *lv3Report) { r.Schema = "" }},
		{"summary verdict", "exact clean synthetic", func(r *lv3Report) { r.Summary.Verdict = "" }},
		{"composed gate field", "composed case", func(r *lv3Report) { r.SyntheticCases[0].Results = nil }},
		{"audio gate field", "audio case count", func(r *lv3Report) { r.DecodedAudioCases = nil }},
		{"score-A gate field", "score-A gate status inventory", func(r *lv3Report) { r.ScoreA.Results = nil }},
		{"master identity", "master identity", func(r *lv3Report) { r.ScoreA.MasterSHA256 = "" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := validLV3ReportFixture(t)
			tc.mutate(&r)
			err := validateLV3Report(r)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("required-field mutation error=%v, want %q", err, tc.want)
			}
		})
	}
}

func TestLV3MediaPhaseFailsClosedWithoutTrustedProducerBinding(t *testing.T) {
	base := &scenariovalidationv1.RetainedEvidenceSet{Producer: "launch-video-production-gate-corpus", Target: "prompt-manager", ProducerReceiptId: "receipt:original", RunId: "run:original", CandidateIdentity: "ci:v1:original", CatalogDigest: "catalog", Artifacts: []*commonv1.EvidenceRef{{Producer: "prompt-manager", ArtifactId: "report", Checksum: strings.Repeat("a", 64), SizeBytes: 1}}}
	for _, tc := range []struct {
		name   string
		mutate func(*scenariovalidationv1.RetainedEvidenceSet)
	}{
		{"original valid-looking binding", func(*scenariovalidationv1.RetainedEvidenceSet) {}},
		{"candidate substitution", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.CandidateIdentity = "ci:v1:substituted" }},
		{"receipt substitution", func(s *scenariovalidationv1.RetainedEvidenceSet) { s.ProducerReceiptId = "receipt:substituted" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := *base
			tc.mutate(&set)
			req := connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "prompt-manager", Phase: lv3MediaPhase, IncludeExecution: true, RetainedEvidenceSets: []*scenariovalidationv1.RetainedEvidenceSet{&set}})
			_, err := (&handler{}).validateLV3Media(context.Background(), req)
			if err == nil || connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "no independently verifiable producer receipt and candidate identity binding") {
				t.Fatalf("untrusted binding returned err=%v; expected explicit fail-closed precondition", err)
			}
		})
	}
}
