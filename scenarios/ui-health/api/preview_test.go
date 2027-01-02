package main

import (
	"log"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/devrouting"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	reindexv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/reindex"
	reindexconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/reindex/reindex_v1connect"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/search/search_v1connect"
)

func leasePreview(t *testing.T) *httptest.Server {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	routes := previewRoutes(log.Default(), repo)(devrouting.Workspace{DataDir: t.TempDir()})
	if routes == nil {
		t.Fatal("preview requires a readable local UI manifest and component inventory")
	}
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	return server
}

func TestLeasePreviewSearchAndDryRun(t *testing.T) {
	s := leasePreview(t)
	search := searchconnect.NewSearchServiceClient(s.Client(), s.URL)
	result, err := search.Search(t.Context(), connect.NewRequest(&searchv1.SearchRequest{Query: "card"}))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range result.Msg.Results {
		if hit.Scenario != "ui-health" {
			t.Fatalf("foreign search result: %s", hit.Scenario)
		}
		found = found || hit.DisplayName == "ResultCard"
	}
	if !found || result.Msg.ModeUsed != searchv1.Mode_MODE_TEXT {
		t.Fatalf("missing local ResultCard in text search: %v", result.Msg)
	}
	jobs := reindexconnect.NewReindexServiceClient(s.Client(), s.URL)
	job, err := jobs.Reindex(t.Context(), connect.NewRequest(&reindexv1.ReindexRequest{Scenario: "ui-health", DryRun: true}))
	if err != nil || job.Msg.GetJobId() == "" || !job.Msg.GetDryRun() {
		t.Fatalf("dry run missing: %v %v", job, err)
	}
	status := connect.NewRequest(&reindexv1.ReindexStatusRequest{JobId: job.Msg.JobId})
	deadline := time.Now().Add(3 * time.Second)
	for {
		report, err := jobs.ReindexStatus(t.Context(), status)
		if err != nil {
			t.Fatal(err)
		}
		switch report.Msg.State {
		case "succeeded":
		case "queued", "running":
			if time.Now().After(deadline) {
				t.Fatal("local dry run did not terminate")
			}
			time.Sleep(10 * time.Millisecond)
			continue
		default:
			t.Fatalf("unexpected status: %v", report.Msg)
		}
		break
	}
	next := leasePreview(t)
	_, err = reindexconnect.NewReindexServiceClient(next.Client(), next.URL).ReindexStatus(t.Context(), status)
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("other lease can read the job: %v", err)
	}
}

func TestLeasePreviewDeniesCrossScenarioAndWrites(t *testing.T) {
	s := leasePreview(t)
	jobs := reindexconnect.NewReindexServiceClient(s.Client(), s.URL)
	for _, req := range []*reindexv1.ReindexRequest{{Scenario: "ui-health"}, {Scenario: "foreign", DryRun: true}, {DryRun: true}} {
		_, err := jobs.Reindex(t.Context(), connect.NewRequest(req))
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("%v got %v", req, err)
		}
	}
	if _, err := jobs.ReindexCancel(t.Context(), connect.NewRequest(&reindexv1.ReindexCancelRequest{JobId: "other"})); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("cancel mounted: %v", err)
	}
	validation := validationconnect.NewScenarioValidationServiceClient(s.Client(), s.URL)
	for _, req := range []*validationv1.ValidateScenarioRequest{{Scenario: "ui-health", IncludeExecution: true}, {Scenario: "foreign"}, {Scenario: "ui-health", Path: "/tmp"}} {
		_, err := validation.ValidateScenario(t.Context(), connect.NewRequest(req))
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("%v got %v", req, err)
		}
	}
}
