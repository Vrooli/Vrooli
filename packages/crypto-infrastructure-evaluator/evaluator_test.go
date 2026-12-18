package evaluator

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chainforensics "github.com/vrooli/chain-forensics"
)

func TestEvaluateUsesSharedCaseValidationAndPacketSerializer(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	r, err := Evaluate(c)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != Version || !r.Valid || !r.PrivatePacket || r.PacketSHA256 == "" {
		t.Fatalf("expected valid private packet report, got %+v", r)
	}
	if r.CaseID != c.ID || r.SourceCount != len(c.Sources) || r.OccurrenceCount != len(c.Occurrences) || r.EdgeCount != len(c.Edges) {
		t.Fatalf("report inventory diverged from shared case: %+v", r)
	}
	if r.GradeCounts[string(chainforensics.GradeObserved)] == 0 || r.LegalClaimCount == 0 {
		t.Fatalf("expected observed flows and separately counted claim, got %+v", r)
	}
	if len(r.ResidualRisks) == 0 || !strings.Contains(strings.Join(r.ResidualRisks, " "), "claims") {
		t.Fatalf("expected claim boundary to remain explicit, got %+v", r.ResidualRisks)
	}
}

func TestEvaluatePacketChecksSharedCanonicalDigest(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	p, err := chainforensics.BuildPrivatePacket(c)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		PacketJSON string `json:"packet_json"`
		SHA256     string `json:"sha256"`
	}
	response.PacketJSON, response.SHA256 = base64.StdEncoding.EncodeToString(p.Bytes), p.SHA256
	b, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	r, err := EvaluatePacket(bytes.NewReader(b))
	if err != nil || r.PacketSHA256 != p.SHA256 {
		t.Fatalf("expected package-backed packet check, report=%+v err=%v", r, err)
	}
	response.SHA256 = strings.Repeat("0", 64)
	b, _ = json.Marshal(response)
	if _, err := EvaluatePacket(bytes.NewReader(b)); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected tamper rejection, got %v", err)
	}
}

func TestEvaluatePacketAcceptsLargeRetainedEvidenceEnvelope(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	// Several per-source-bounded history pages can make the base64-wrapped
	// owner response exceed the former 16 MiB ceiling.
	body := bytes.Repeat([]byte{'x'}, 4<<20)
	digest := sha256.Sum256(body)
	for i := 0; i < 4; i++ {
		c.Sources = append(c.Sources, chainforensics.Source{
			ID: fmt.Sprintf("large-evidence-%d", i), Name: "Bounded history fixture",
			URL: fmt.Sprintf("https://example.invalid/history/%d", i), Retrieved: c.Sources[0].Retrieved,
			SHA256: hex.EncodeToString(digest[:]), ResultBody: body,
		})
	}
	p, err := chainforensics.BuildPrivatePacket(c)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		PacketJSON string `json:"packet_json"`
		SHA256     string `json:"sha256"`
	}
	response.PacketJSON = base64.StdEncoding.EncodeToString(p.Bytes)
	response.SHA256 = p.SHA256
	b, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) <= 16<<20 {
		t.Fatalf("fixture envelope did not exceed the former cap: %d bytes", len(b))
	}
	r, err := EvaluatePacket(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("evaluate large retained evidence packet: %v", err)
	}
	if !r.Valid || r.PacketSHA256 != p.SHA256 || r.SourceCount != len(c.Sources) {
		t.Fatalf("large packet digest or evidence inventory changed: %+v", r)
	}
}

func TestEvaluateFailsClosedOnTamperedSourceBytes(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	c.Sources[0].ResultBody = append(c.Sources[0].ResultBody, 'x')
	if _, err := Evaluate(c); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected shared validator to reject tampered source, got %v", err)
	}
}

func TestCaptureIngestHashesRetainedEvidenceAndReportsUnknownLayers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "gateway.json"), []byte(`{"status":200}`), 0600); err != nil {
		t.Fatal(err)
	}
	receipts, coverage, err := IngestCaptures(root, CaptureEvidence{ID: "sandbox-upload", Files: []CaptureFile{{ID: "gateway-response", Layer: "gateway", Observer: "public sandbox gateway", Path: "gateway.json"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 1 || receipts[0].Bytes == 0 || len(receipts[0].SHA256) != 64 {
		t.Fatalf("invalid receipt: %+v", receipts)
	}
	risk := LayerResiduals(coverage)
	if !strings.Contains(risk["gateway"], "completeness") || !strings.Contains(risk["payment"], "unknown") {
		t.Fatalf("residual layer risk missing: %+v", risk)
	}
	if _, _, err := IngestCaptures(root, CaptureEvidence{ID: "escape", Files: []CaptureFile{{ID: "outside", Layer: "gateway", Observer: "x", Path: "../outside"}}}); err == nil {
		t.Fatal("capture path traversal accepted")
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape-link.json")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := IngestCaptures(root, CaptureEvidence{ID: "symlink-escape", Files: []CaptureFile{{ID: "escape-link", Layer: "gateway", Observer: "x", Path: "escape-link.json"}}}); err == nil {
		t.Fatal("capture symlink escaped evidence root")
	}
}

func TestPhase10MetadataFixtureFindsEverySeededJoinAndNegativeControl(t *testing.T) {
	var pairs []MetadataPair
	b, err := os.ReadFile("testdata/privacy-phase10-pairs.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &pairs); err != nil {
		t.Fatal(err)
	}
	got, err := EvaluateMetadataPairs(pairs)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("expected all five phase-10 pairs, got %d", len(got))
	}
	links, misses := 0, 0
	for _, result := range got {
		if result.Linked {
			links++
		} else {
			misses++
		}
	}
	if links != 4 || misses != 1 {
		t.Fatalf("seeded leak set not fully distinguished: %+v", got)
	}
	if got[3].MatchedFields[0] != "content_digest" || !strings.Contains(got[0].Interpretation, "does not establish human identity") {
		t.Fatalf("phase-10 interpretation or seeded content-only join lost: %+v", got)
	}
}

func TestCaptureAssessmentScoresCoverageAndKeepsSeedFindingsSeparate(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "receipt.json"), []byte(`{"id":"public-item"}`), 0600)
	pairs := []MetadataPair{{ID: "seeded-link", Left: map[string]string{"signer_pseudonym": "a", "item_id": "x", "content_digest": "d"}, Right: map[string]string{"signer_pseudonym": "b", "item_id": "y", "content_digest": "d"}}}
	r, err := EvaluateCaptureAssessment(root, CaptureEvidence{ID: "retained", Files: []CaptureFile{{ID: "receipt", Layer: "gateway", Observer: "gateway", Path: "receipt.json"}}}, pairs)
	if err != nil {
		t.Fatal(err)
	}
	if r.LayerCoverageScore != 1.0/7 || r.CoveredLayerCount != 1 || !r.SeededLinkFindings[0].Linked || !strings.Contains(r.SeededLinkSource, "independent of capture receipts") || len(r.ResidualRiskByLayer) != 7 {
		t.Fatalf("incomplete capture assessment: %+v", r)
	}
}

func TestUnavailableEvidenceDoesNotCountAsDeploymentLayerCoverage(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "unavailable.json"), []byte(`{"verdict":"unavailable"}`), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := EvaluateCaptureAssessment(root, CaptureEvidence{ID: "qemu-readiness", Files: []CaptureFile{{ID: "qemu-unavailable", Layer: "compute", Observer: "Scenario-to-Cloud QEMU lane", Status: "unavailable", Path: "unavailable.json"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.CoveredLayerCount != 0 || r.LayerCoverageScore != 0 || r.Receipts[0].Status != "unavailable" || !strings.Contains(r.ResidualRiskByLayer["compute"], "availability failure evidence") {
		t.Fatalf("unavailable evidence inflated deployment coverage: %+v", r)
	}
}

func TestPrivacyPhases13And16RetainedFixtures(t *testing.T) {
	var phase13 struct {
		Scope string `json:"scope"`
		Cases []struct {
			Case     string `json:"case"`
			Marker   bool   `json:"synthetic_marker_seen_by_receiver"`
			Accepted bool   `json:"accepted"`
		} `json:"cases"`
	}
	b, err := os.ReadFile("testdata/privacy-phase13-browser-observer.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &phase13); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(phase13.Scope, "loopback-only synthetic") || len(phase13.Cases) != 4 {
		t.Fatalf("phase13 fixture scope/cases changed: %+v", phase13)
	}
	for _, c := range phase13.Cases {
		if !c.Accepted {
			t.Fatalf("phase13 case not accepted: %+v", c)
		}
		if c.Case == "unsafe-control" && !c.Marker {
			t.Fatalf("phase13 leak-positive control no longer exposes marker: %+v", c)
		}
		if c.Case != "unsafe-control" && c.Marker {
			t.Fatalf("phase13 policy case unexpectedly exposes marker: %+v", c)
		}
	}
	var phase16 struct {
		Status  string `json:"status"`
		Current struct {
			WithinTTL bool `json:"within_ttl"`
			Fresh     bool `json:"fresh_chain_confirmation"`
			Matches   bool `json:"matches_prior_A16_chain_target"`
		} `json:"current_live_turbo_observation"`
		G8way struct {
			HTTP    any `json:"http_response"`
			Retries int `json:"http_retries"`
		} `json:"g8way_attempt"`
		Freshness []struct {
			Surface   string `json:"surface"`
			WithinTTL bool   `json:"within_ttl"`
		} `json:"freshness"`
	}
	b, err = os.ReadFile("testdata/privacy-phase16-offline-analysis.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &phase16); err != nil {
		t.Fatal(err)
	}
	if phase16.Status != "offline-retained-evidence-reconciled" || !phase16.Current.WithinTTL || phase16.Current.Fresh || !phase16.Current.Matches || phase16.G8way.HTTP != "none" || phase16.G8way.Retries != 0 {
		t.Fatalf("phase16 boundaries changed: %+v", phase16)
	}
	if len(phase16.Freshness) != 2 || !phase16.Freshness[0].WithinTTL || phase16.Freshness[1].WithinTTL {
		t.Fatalf("phase16 retained freshness comparison changed: %+v", phase16.Freshness)
	}
	response, err := os.ReadFile("testdata/privacy-phase16-turbo-response.json")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(response)
	if hex.EncodeToString(h[:]) != "2c536debb97f5809267d3f4f3afb45dfd1d7e24b8335be0d693efee5e1d33f7a" {
		t.Fatal("phase16 exact resolver bytes changed")
	}
}

func TestRetainedPrivacyScoringProducesPersonaObservations(t *testing.T) {
	open := func(path string) *os.File {
		f, e := os.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		return f
	}
	a, b, c := open("testdata/privacy-phase13-browser-observer.json"), open("testdata/privacy-phase16-turbo-response.json"), open("testdata/privacy-phase16-turbo-receipt.json")
	defer a.Close()
	defer b.Close()
	defer c.Close()
	r, err := EvaluateRetainedPrivacyFixtures(a, b, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ReferrerCases) != 4 || r.ReferrerCases[0].Case != "unsafe-control" || !r.ReferrerCases[0].PathOrQueryVisible || !r.ReferrerCases[0].SyntheticMarkerVisible {
		t.Fatalf("phase13 disclosure case not scored: %+v", r.ReferrerCases)
	}
	if !r.Resolver.WithinTTL || r.Resolver.HTTPStatus != 200 || r.Resolver.Retries != 0 || r.Resolver.PublicName != "ardrive" || r.Resolver.TargetID == "" {
		t.Fatalf("phase16 observed resolver not scored: %+v", r.Resolver)
	}
	a, b, c = open("testdata/privacy-phase13-browser-observer.json"), open("testdata/privacy-phase16-turbo-response.json"), open("testdata/privacy-phase16-turbo-receipt.json")
	defer a.Close()
	defer b.Close()
	defer c.Close()
	badBody, _ := io.ReadAll(b)
	if _, err := EvaluateRetainedPrivacyFixtures(a, bytes.NewReader(append(badBody, ' ')), c); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("tampered resolver capture passed receipt binding: %v", err)
	}
}

func TestSeededDeploymentSuiteRunsReproducibleLinkageAttacks(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := SeededDeployments(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(deployments) != 3 {
		t.Fatalf("expected three deployment targets, got %d", len(deployments))
	}
	var reports []LinkabilityReport
	for _, d := range deployments {
		r, err := EvaluateDeployment(c, d)
		if err != nil {
			t.Fatalf("evaluate %s: %v", d.ID, err)
		}
		if !r.InventoryComplete || r.LayerCount != 7 || r.CoverageScore != 1 {
			t.Fatalf("incomplete layer inventory: %+v", r)
		}
		reports = append(reports, r)
	}
	if reports[0].MatchedAttackCount == 0 || reports[1].MatchedAttackCount == 0 || reports[2].MatchedAttackCount != 0 {
		t.Fatalf("seeded exact/coarse joins and negative control did not separate as expected: %+v", reports)
	}
	negative := deployments[2].Attacks[0]
	negativeAddress, ok := negative.ObservedFields["address"]
	if !ok || len(negative.ObservedFields) != 1 {
		t.Fatalf("negative control must use one supported address field, got %+v", negative.ObservedFields)
	}
	start, err := parseUTC(negative.TimeWindow.StartUTC)
	if err != nil {
		t.Fatal(err)
	}
	end, err := parseUTC(negative.TimeWindow.EndUTC)
	if err != nil {
		t.Fatal(err)
	}
	for _, occurrence := range c.Occurrences {
		observedAt, err := parseUTC(occurrence.Timestamp)
		if err != nil {
			t.Fatal(err)
		}
		if !observedAt.Before(start) && !observedAt.After(end) && fieldsMatch(map[string]string{"address": negativeAddress}, occurrence) {
			t.Fatalf("negative-control address unexpectedly matches in-window occurrence %q", occurrence.ID)
		}
	}
	if reports[2].Attacks[0].Outcome != "no_exact_field_link_found" {
		t.Fatalf("expected absent supported address to produce bounded negative result: %+v", reports[2].Attacks[0])
	}
	for i, d := range deployments {
		r2, err := EvaluateDeployment(c, d)
		if err != nil {
			t.Fatal(err)
		}
		b1, _ := json.Marshal(reports[i])
		b2, _ := json.Marshal(r2)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("evaluation of %s was not byte deterministic", d.ID)
		}
	}
	if !strings.Contains(reports[0].Attacks[0].ResidualUncertainty, "does not establish person") {
		t.Fatalf("report overstates the field join: %+v", reports[0].Attacks[0])
	}
}

func TestSeededSuiteSkipsUntimedOccurrencesAndReportsCoverageGap(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Occurrences) < 2 {
		t.Fatal("fixture needs at least two occurrences to test timestamp selection")
	}
	c.Occurrences[0].Timestamp = ""
	deployments, err := SeededDeployments(c)
	if err != nil {
		t.Fatalf("seed using a later timestamped occurrence: %v", err)
	}
	if deployments[0].Attacks[0].TimeWindow.StartUTC == "" {
		t.Fatal("seeded attack used an occurrence with no UTC timestamp")
	}
	r, err := EvaluateDeployment(c, deployments[0])
	if err != nil {
		t.Fatalf("evaluate packet with an untimed occurrence: %v", err)
	}
	attack := r.Attacks[0]
	if attack.UnverifiableOccurrenceCount == 0 || !strings.Contains(attack.ResidualUncertainty, "excluded from this bounded window") {
		t.Fatalf("untimed occurrence was not reported as excluded evidence: %+v", attack)
	}
	for _, id := range attack.MatchedOccurrences {
		if id == c.Occurrences[0].ID {
			t.Fatalf("untimed occurrence %q contributed a match", id)
		}
	}
}

func TestSeededDeploymentsRequiresAtLeastOneTimestampedOccurrence(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.Occurrences {
		c.Occurrences[i].Timestamp = ""
	}
	if _, err := SeededDeployments(c); err == nil || !strings.Contains(err.Error(), "valid UTC timestamp") {
		t.Fatalf("expected explicit timestamp requirement, got %v", err)
	}
}

func TestEvaluateDeploymentFailsClosedOnMissingLayerAndAttackContext(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := SeededDeployments(c)
	if err != nil {
		t.Fatal(err)
	}
	d := deployments[0]
	d.Layers = d.Layers[:len(d.Layers)-1]
	if _, err := EvaluateDeployment(c, d); err == nil || !strings.Contains(err.Error(), "missing required layer") {
		t.Fatalf("expected missing layer rejection, got %v", err)
	}
	d = deployments[0]
	d.Attacks[0].TimeWindow.StartUTC = "bad-time"
	if _, err := EvaluateDeployment(c, d); err == nil || !strings.Contains(err.Error(), "invalid start_utc") {
		t.Fatalf("expected malformed time window rejection, got %v", err)
	}
	d = deployments[0]
	d.Layers[0].Observers = nil
	if _, err := EvaluateDeployment(c, d); err == nil || !strings.Contains(err.Error(), "explicitly inventory") {
		t.Fatalf("expected unspecified observer inventory rejection, got %v", err)
	}
	deployments, err = SeededDeployments(c)
	if err != nil {
		t.Fatal(err)
	}
	d = deployments[0]
	d.Attacks[0].ObservedFields["unmodeled_field"] = "value"
	if _, err := EvaluateDeployment(c, d); err == nil || !strings.Contains(err.Error(), "unsupported observed field") {
		t.Fatalf("expected unsupported attack field rejection, got %v", err)
	}
}

func TestBoundedAttackDoesNotMatchOutOfWindowOccurrence(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := SeededDeployments(c)
	if err != nil {
		t.Fatal(err)
	}
	d := deployments[0]
	d.Attacks[0].TimeWindow = TimeInterval{StartUTC: "2000-01-01T00:00:00Z", EndUTC: "2000-01-02T00:00:00Z"}
	r, err := EvaluateDeployment(c, d)
	if err != nil {
		t.Fatal(err)
	}
	if r.MatchedAttackCount != 0 || r.Attacks[0].Outcome != "no_exact_field_link_found" {
		t.Fatalf("out-of-window record matched bounded attack: %+v", r.Attacks[0])
	}
}

func TestAttackRequiresDeclaredLayerVantage(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := SeededDeployments(c)
	if err != nil {
		t.Fatal(err)
	}
	d := deployments[0]
	d.Attacks[0].Vantage = "undeclared payment observer"
	if _, err := EvaluateDeployment(c, d); err == nil || !strings.Contains(err.Error(), "not declared as an observer") {
		t.Fatalf("expected undeclared vantage rejection, got %v", err)
	}
}

func TestPacketSeededSuiteConsumesCanonicalPrivatePacket(t *testing.T) {
	c, err := chainforensics.ExampleCase()
	if err != nil {
		t.Fatal(err)
	}
	p, err := chainforensics.BuildPrivatePacket(c)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		PacketJSON string `json:"packet_json"`
		SHA256     string `json:"sha256"`
	}
	response.PacketJSON, response.SHA256 = base64.StdEncoding.EncodeToString(p.Bytes), p.SHA256
	b, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	suite, err := EvaluatePacketSeededSuite(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if suite.CaseEvidence.CaseID != c.ID || len(suite.Deployments) != 3 {
		t.Fatalf("expected packet-backed case evidence and three deployment reports, got %+v", suite)
	}
}
