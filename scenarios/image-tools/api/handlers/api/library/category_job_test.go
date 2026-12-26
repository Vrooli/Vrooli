package library

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"image-tools/internal/ai"
	"image-tools/internal/jobs"
	"image-tools/internal/library"
	"image-tools/internal/opid"
)

func TestOnlyMatchingCompletedLocalJobSuppliesLibraryEvidence(t *testing.T) {
	for _, operation := range []string{opid.Tagging, opid.ObjectDetection} {
		t.Run(operation, func(t *testing.T) {
			p := ai.Payload{Operation: operation, InputKey: "original", ModelID: "model", Route: &ai.RouteState{Choice: "local"}}
			job := jobs.Job{State: jobs.StateSucceeded, Operation: operation, ResultRef: "result", Meta: map[string]string{"model": "v1", "gateway_artifact_id": "weights", "gateway_artifact_revision": "r", "gateway_artifact_digest_kind": "sha256"}}
			lookup := categoryJobVerifier(func(ctx context.Context, id string) (jobs.Job, error) {
				if id != "done" {
					return jobs.Job{}, jobs.ErrNotFound
				}
				job.Payload, _ = json.Marshal(p)
				return job, nil
			})
			verify := func(id, input, model string) error {
				if operation == opid.Tagging {
					_, err := lookup.VerifyCategoryJob(t.Context(), id, input, model)
					return err
				}
				_, _, err := lookup.VerifyObjectDetectionJob(t.Context(), id, input, model)
				return err
			}
			if err := verify("unknown", "original", "model"); !errors.Is(err, library.ErrNotFound) {
				t.Fatal(err)
			}
			if err := verify("done", "original", "model"); err != nil {
				t.Fatal(err)
			}
			if err := verify("done", "changed", "model"); err == nil {
				t.Fatal("accepted other input")
			}
			if err := verify("done", "original", "other"); err == nil {
				t.Fatal("accepted other model")
			}
			if operation == opid.Tagging {
				record, err := lookup.VerifyCategoryJob(t.Context(), "done", "original", "model")
				if err != nil || record.ArtifactIdentityStatus != "unavailable" || record.ArtifactID != "" || record.ModelVersion != "v1" {
					t.Fatal(record, err)
				}
				job.Meta["gateway_artifact_digest"] = "abc"
				record, err = lookup.VerifyCategoryJob(t.Context(), "done", "original", "model")
				if err != nil || record.ArtifactIdentityStatus != "verified" || record.ModelVersion != "v1@sha256:abc" {
					t.Fatal(record, err)
				}
			}
			for _, alter := range []func(){
				func() { job.State = jobs.StateRunning }, func() { job.ResultRef = "" }, func() { job.Operation = "other" },
				func() { p.Operation = "other" }, func() { p.AllowBYOK = true }, func() { p.AutoAcquire = true }, func() { p.Route = nil },
				func() { p.Route = &ai.RouteState{Choice: "cloud"} }, func() { p.Route = &ai.RouteState{Choice: "local", Fallback: true} },
			} {
				prev, old := job, p
				alter()
				if err := verify("done", "original", "model"); !errors.Is(err, library.ErrInvalid) {
					t.Errorf("accepted mismatched evidence: %v", err)
				}
				job, p = prev, old
			}
		})
	}
}
