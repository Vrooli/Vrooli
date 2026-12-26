package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"image-tools/internal/opid"
)

// The fixture stands in for the tagging worker. The HTTP handler reads its
// result from the same scoped blob store that holds the uploaded photo.
type catalogJob struct {
	input, operation, job string
	CategoryJobProvenance
}

func (j catalogJob) SubmitStoredAIJob(_ context.Context, ref, operation, tool, model string) (StoredAIJob, error) {
	if ref != j.input || operation != j.operation || tool != opid.Tagging || model != "qwen3-vl-4b" {
		return StoredAIJob{}, ErrInvalid
	}
	return StoredAIJob{JobID: j.job, ModelID: model}, nil
}

func (j catalogJob) VerifyCategoryJob(_ context.Context, job, input, model string) (CategoryJobProvenance, error) {
	if job != j.job || input != j.input || model != "qwen3-vl-4b" {
		return CategoryJobProvenance{}, ErrInvalid
	}
	return j.CategoryJobProvenance, nil
}

func TestCatalogCategoryUsesJobResultForThisPhotoOnly(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 42), 201, nil)
	b := f.upload("sea.png", solid(t, 43), 201, nil)
	j := catalogJob{input: a.BlobRef, operation: uuid.NewString(), job: uuid.NewString(),
		CategoryJobProvenance: CategoryJobProvenance{ResultRef: "out/tags.json", ModelVersion: "1", ArtifactIdentityStatus: "verified", ArtifactID: "artifact", ArtifactRevision: "r1", ArtifactDigestKind: "sha256", ArtifactDigest: "abc"}}
	path := "/assets/" + a.ID + "/categories/suggestions"
	jobs := path + "/jobs"
	request := fmt.Sprintf(`{"operation_id":%q}`, j.operation)
	f.call("POST", jobs, `{"operation_id":"bad"}`, 400, nil)
	f.call("POST", jobs, request, 503, nil)
	f.h.jobSubmitter = j
	var job StoredAIJob
	f.call("POST", jobs, request, 202, &job)
	if job.JobID != j.job {
		t.Fatal(job)
	}
	body := fmt.Sprintf(`{"model_id":%q,"source_job_id":%q,"evidence":{"travel":["forged"]}}`, job.ModelID, job.JobID)
	f.call("POST", path, body, 503, nil)
	f.h.jobVerifier = j
	f.call("POST", "/assets/"+b.ID+"/categories/suggestions", body, 400, nil)
	f.call("POST", path, body, 404, nil)
	for _, output := range []string{`{"tags":`, `{"tags":[{"tag":"unknown"}]}`} {
		f.must(f.h.blobs.Put(f.ctx, j.ResultRef, strings.NewReader(output), "application/json"))
		f.call("POST", path, body, 400, nil)
	}
	f.must(f.h.blobs.Put(f.ctx, j.ResultRef, strings.NewReader(`{"tags":[{"tag":"forest"},{"tag":"dog"}]}`), "application/json"))
	var result struct{ Suggestions []CategorySuggestion }
	f.call("POST", path, body, 201, &result)
	if len(result.Suggestions) != 2 || result.Suggestions[0].Category != "animals" || result.Suggestions[1].Category != "nature" {
		t.Fatal(result)
	}
	item := result.Suggestions[0]
	if !slices.Equal(item.EvidenceLabels, []string{"dog"}) || item.SourceJobID != j.job || item.ArtifactRevision != "r1" {
		t.Fatal(item)
	}
	f.checkCategoryRefresh(path, a.ID, item, j.CategoryJobProvenance)
}

func (f *galleryFixture) checkCategoryRefresh(path, asset string, item CategorySuggestion, p CategoryJobProvenance) {
	f.t.Helper()
	review := path + "/" + item.ID
	f.call("PATCH", review, `{"review_state":"automatic"}`, 400, nil)
	f.call("PATCH", review, `{"review_state":"accepted"}`, 200, nil)
	f.audit("category_suggestion_reviewed", item.ID, asset, 1, "accepted")
	p.ArtifactRevision = "r2"
	newJob := uuid.NewString()
	_, err := f.repo.SaveCategorySuggestions(f.ctx, f.owner, f.library, asset, item.ModelID, newJob, p, map[string][]string{"animals": {"cat"}, "nature": {"lake"}})
	f.must(err)
	var result struct{ Suggestions []CategorySuggestion }
	f.call("GET", path, "", 200, &result)
	catalogWant(f.t, len(result.Suggestions), 2)
	accepted, pending := result.Suggestions[0], result.Suggestions[1]
	if accepted.ID != item.ID || accepted.SourceJobID != item.SourceJobID || !slices.Equal(accepted.EvidenceLabels, item.EvidenceLabels) {
		f.t.Fatalf("lost reviewed evidence %+v", accepted)
	}
	if pending.SourceJobID != newJob || !slices.Equal(pending.EvidenceLabels, []string{"lake"}) {
		f.t.Fatalf("pending evidence did not refresh %+v", pending)
	}
	f.call("PATCH", path+"/"+pending.ID, `{"review_state":"rejected"}`, 200, nil)
	var observations struct {
		Aggregates                  []CategoryReviewAggregate
		CountsAreReviewObservations bool `json:"counts_are_review_observations"`
	}
	f.call("GET", "/category-review-aggregates", "", 200, &observations)
	catalogWant(f.t, observations.CountsAreReviewObservations, true)
	catalogWant(f.t, len(observations.Aggregates), 2)
	for i, row := range observations.Aggregates {
		catalogWant(f.t, row.TotalCount, 1)
		catalogWant(f.t, row.SuggestedCount, 0)
		catalogWant(f.t, row.AcceptedCount, 1-i)
		catalogWant(f.t, row.RejectedCount, i)
		catalogWant(f.t, row.ArtifactRevision, fmt.Sprintf("r%d", i+1))
	}
}

func TestCatalogCategoryInvalidEvidenceDoesNotPersist(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("photo.png", solid(t, 9), 201, nil)
	p := CategoryJobProvenance{ArtifactIdentityStatus: "unavailable"}
	save := func(evidence map[string][]string) {
		t.Helper()
		_, err := f.repo.SaveCategorySuggestions(f.ctx, f.owner, f.library, a.ID, "local", uuid.NewString(), p, evidence)
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v %+v: %v", p, evidence, err)
		}
	}
	for _, evidence := range []map[string][]string{nil, {"unlisted": {"tree"}}, {"nature": {}}, {"nature": {"  "}}, {"nature": {"tree\x00"}}, {"nature": {strings.Repeat("a", 201)}}} {
		save(evidence)
	}
	valid := map[string][]string{"nature": {"tree"}}
	p.ArtifactID = "unverifiable"
	save(valid)
	p.ArtifactIdentityStatus = "verified"
	save(valid)
	p.ArtifactRevision, p.ArtifactDigestKind, p.ArtifactDigest = "r1", "sha256", "   "
	save(valid)
	p.ArtifactIdentityStatus = "guess"
	save(valid)
	if rows, err := f.repo.ListCategorySuggestions(f.ctx, f.owner, f.library, a.ID); err != nil || len(rows) > 0 {
		t.Fatalf("persisted %+v %v", rows, err)
	}
}

func TestCatalogCategoryEvidenceFitsTransferRecord(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("forest.png", solid(t, 93), 201, nil)
	labels := make([]string, 100)
	for i := range labels {
		labels[i] = fmt.Sprintf("tree %d", i)
	}
	p := CategoryJobProvenance{ArtifactIdentityStatus: "unavailable"}
	save := func(values []string) ([]CategorySuggestion, error) {
		return f.repo.SaveCategorySuggestions(f.ctx, f.owner, f.library, a.ID, "local", uuid.NewString(), p, map[string][]string{"nature": values})
	}
	items, err := save(labels)
	f.must(err)
	catalogWant(t, len(items), 1)
	item := items[0]
	payload, err := json.Marshal(item)
	f.must(err)
	var record categoryLine
	f.must(json.Unmarshal(payload, &record))
	if !record.valid() || !slices.Equal(record.EvidenceLabels, labels) {
		t.Fatal("saved evidence cannot be transferred intact")
	}
	if _, err := save(append(labels, "overflow")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	current, err := f.repo.ListCategorySuggestions(f.ctx, f.owner, f.library, a.ID)
	f.must(err)
	catalogWant(t, len(current), 1)
	catalogWant(t, current[0].SourceJobID, item.SourceJobID)
}
