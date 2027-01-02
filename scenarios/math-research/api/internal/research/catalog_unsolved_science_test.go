package research

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
)

func TestUnsolvedScienceCatalogPinsProblemAndContext(t *testing.T) {
	const problem = "PHYS-0001"
	service := newTestResearchService(t, fixtureProofChecker(), schedule.NewFake(time.Now()))
	responses := map[string]string{
		unsolvedFlagship:   `[{"id":"PHYS-0001","title":"Quantum LDPC","status":"open","domain":"Physical Sciences","field":"Physics & Astronomy","statement":"Construct a family.","verification":{"tier":"tier1_formal","adapter":"exact_numeric_verifier","criteria":"Verify GF(2) rank","verifier_repo":"verifiers/phys-0001-qldpc"},"sources":[{"label":"IQOQI","url":"https://oqp.iqoqi.oeaw.ac.at/"}]}]`,
		unsolvedPhysical:   `[{"id":"PHYS-10001","title":"An additional physics problem","status":"open","statement":"Find solutions."}]`,
		unsolvedGraveyard:  `[{"id":"D1","problem_id":"PHYS-0001","approach":"Diagonal product","reason":"Low distance","category":"failed_attempt","source_submission":"submissions/graveyard/PHYS-0001/d1.json","submission_sha256":"abc"},{"id":"D2","problem_id":"PHYS-0002","approach":"Unrelated"}]`,
		unsolvedMilestones: `[{"id":"PHYS-0001.M1","parent_problem_id":"PHYS-0001","title":"Finite code","status":"open","verifier":"verify.py"}]`,
		unsolvedVerified:   `{"entries":[{"problem_id":"PHYS-0001.M1","title":"Known finite code","summary":"Finite code with d=6","kind":"machine","contribution_type":"milestone","submission_path":"s.json","submission_url":"https://example.org/s.json"},{"problem_id":"PHYS-0002","title":"Unrelated"}]}`,
	}
	calls := 0
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		body, ok := responses[req.URL.String()]
		if req.Method != http.MethodGet || !ok {
			t.Fatalf("unexpected publisher request: %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	preview, err := service.PreviewCatalogEntry(t.Context(), catalogUnsolvedScience, problem, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := preview.Source
	if source.Status != "open" || source.Verification == nil || source.Verification.Criteria != "Verify GF(2) rank" ||
		source.PageURL != "https://unsolvedscience.org/problems/#PHYS-0001" || len(source.References) != 1 {
		t.Fatalf("incorrect source: %#v", source)
	}
	wantRelated := []CatalogRelatedRecord{
		{ID: "D1", Relationship: "dead_end", Title: "Diagonal product", Description: "Low distance", Status: "failed_attempt", RecordURL: unsolvedScienceFiles + "submissions/graveyard/PHYS-0001/d1.json", ReportSHA256: "abc"},
		{ID: "PHYS-0001.M1", Relationship: "milestone", Title: "Finite code", Description: "verify.py", Status: "open", RecordURL: unsolvedMilestones},
		{ID: "s.json", Relationship: "verified_milestone", Title: "Known finite code", Description: "Finite code with d=6", Status: "machine", RecordURL: "https://example.org/s.json"},
	}
	if !reflect.DeepEqual(source.RelatedRecords, wantRelated) {
		t.Fatalf("incorrect related records: %#v", source.RelatedRecords)
	}
	graveyard := responses[unsolvedGraveyard]
	responses[unsolvedGraveyard] = strings.Replace(graveyard, "Low distance", "Corrected result", 1)
	if _, err := service.ImportCatalogEntry(t.Context(), catalogUnsolvedScience, problem, nil, preview.SHA256); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("changed graveyard passed hash check: %v", err)
	}
	responses[unsolvedGraveyard] = strings.Replace(graveyard, "Unrelated", "An unrelated update", 1)
	imported, err := service.ImportCatalogEntry(t.Context(), catalogUnsolvedScience, problem, nil, preview.SHA256)
	if err != nil || imported.ID != preview.ID {
		t.Fatalf("unrelated record changed the snapshot: %#v, %v", imported, err)
	}
	beforeGet := calls
	saved, err := service.GetCatalogSnapshot(t.Context(), preview.ID)
	if err != nil || !reflect.DeepEqual(saved, imported) || calls != beforeGet {
		t.Fatalf("snapshot did not round-trip offline: %#v, %v", saved, err)
	}
	other, err := service.PreviewCatalogEntry(t.Context(), catalogUnsolvedScience, "PHYS-10001", nil)
	if err != nil || other.Source.DataURL != unsolvedPhysical {
		t.Fatalf("physical sciences shard failed: %#v, %v", other, err)
	}
	if _, err := service.PreviewCatalogEntry(t.Context(), catalogUnsolvedScience, "PHYS-99999", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing problem returned %v", err)
	}
	responses[unsolvedVerified] = `{}`
	if _, err := service.PreviewCatalogEntry(t.Context(), catalogUnsolvedScience, problem, nil); !errors.Is(err, ErrCatalogUnavailable) {
		t.Fatalf("missing published results appeared as empty: %v", err)
	}
}
