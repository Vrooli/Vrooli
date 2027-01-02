package continuity

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	continuityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/continuity"
	model "web-console/internal/continuity"
)

func TestSafeUTF8PreservesReadableTextAndReplacesMalformedBytes(t *testing.T) {
	got := safeUTF8("plan-manager\xff continuity")
	if got != "plan-manager\uFFFD continuity" {
		t.Fatalf("safeUTF8() = %q", got)
	}
}

type recordingSearch struct {
	Service
	options model.SearchOptions
}

func (s *recordingSearch) Search(_ context.Context, options model.SearchOptions) ([]model.SearchMatch, bool, int64, int64, error) {
	s.options = options
	return nil, false, 0, 0, nil
}

func TestContinuitySearchPassesCombinedFilters(t *testing.T) {
	service := &recordingSearch{}
	h := &handler{service: service}
	req := connect.NewRequest(&continuityv1.SearchRequest{
		Query: "release", Role: "user", AgentType: "antigravity", LifecycleState: "any", CreatedAfter: "2026-01-01T00:00:00Z", Limit: 100,
	})
	if _, err := h.Search(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	want := model.SearchOptions{Query: "release", Role: "user", AgentType: "antigravity", State: "any", CreatedAfter: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Limit: 100}
	if service.options != want {
		t.Fatalf("got %+v, want %+v", service.options, want)
	}
	req.Msg.CreatedAfter = "invalid"
	if _, err := h.Search(context.Background(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid cutoff error = %v", err)
	}
}
