package facts

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"testing"
	"time"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func TestDescribeRequestLogCarriesCorrelationAndGraphCacheEvidence(t *testing.T) {
	var output bytes.Buffer
	handler := &connectHandler{deps: Deps{Logger: log.New(&output, "", 0)}}
	request := &facts.DescribeCodeFactsRequest{
		Target:        &facts.CodeTarget{Kind: facts.TargetKind_TARGET_KIND_CONTROL_PLANE, RepoRoot: "/repo"},
		Include:       []facts.FactFamily{facts.FactFamily_FACT_FAMILY_FILE_METRICS},
		IncludeGraphs: true,
		UseCache:      true,
	}
	report := &facts.CodeFactsReport{Graphs: []*facts.LanguageGraph{{
		ParseUnit: &facts.ParseUnit{RootPath: "packages/proto"},
		GraphHash: "graph-hash",
		Cache:     &facts.CacheMetadata{State: "hit", GraphHash: "cache-hash"},
	}}}
	handler.logDescribeRequest("trace-123", request, report, time.Now().Add(-time.Millisecond), nil)

	var fields map[string]interface{}
	if err := json.Unmarshal(output.Bytes(), &fields); err != nil {
		t.Fatalf("log is not JSON: %v; output=%q", err, output.String())
	}
	if fields["request_id"] != "trace-123" || fields["target_kind"] != "TARGET_KIND_CONTROL_PLANE" || fields["target_repo_root"] != "/repo" {
		t.Fatalf("correlation or target fields missing: %#v", fields)
	}
	if fields["include_graphs"] != true || fields["use_cache"] != true || fields["result"] != "ok" {
		t.Fatalf("request/result fields missing: %#v", fields)
	}
	if got := fields["include"].([]interface{}); len(got) != 1 || got[0] != "FACT_FAMILY_FILE_METRICS" {
		t.Fatalf("include families = %#v", fields["include"])
	}
	if fields["elapsed_ms"] == nil || fields["graph_count"] != float64(1) || fields["graph_hashes"].(map[string]interface{})["packages/proto"] != "cache-hash" {
		t.Fatalf("elapsed/graph cache evidence missing: %#v", fields)
	}
	if fields["graph_cache_states"].(map[string]interface{})["hit"] != float64(1) {
		t.Fatalf("graph cache state missing: %#v", fields)
	}
}

func TestDescribeRequestLogClassifiesCancellation(t *testing.T) {
	var output bytes.Buffer
	handler := &connectHandler{deps: Deps{Logger: log.New(&output, "", 0)}}
	handler.logDescribeRequest("trace-cancel", &facts.DescribeCodeFactsRequest{}, nil, time.Now(), context.DeadlineExceeded)

	var fields map[string]interface{}
	if err := json.Unmarshal(output.Bytes(), &fields); err != nil {
		t.Fatalf("log is not JSON: %v; output=%q", err, output.String())
	}
	if fields["request_id"] != "trace-cancel" || fields["result"] != "deadline_exceeded" {
		t.Fatalf("deadline result missing: %#v", fields)
	}
}
