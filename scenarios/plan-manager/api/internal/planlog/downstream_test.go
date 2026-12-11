package planlog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/memoryclient"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"

	planmodel "plan-manager/internal/planmodel"
)

type staticURLResolver map[string]string

func (r staticURLResolver) ResolveScenarioURLDefault(_ context.Context, scenario string) (string, error) {
	if u := r[scenario]; u != "" {
		return u, nil
	}
	return "", errors.New("missing scenario URL")
}

func TestMemoryBugReporterPreservesPlanEvidenceAndReceipt(t *testing.T) {
	owner := &rememberOwner{}
	path, handler := journalconnect.NewJournalServiceHandler(owner)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	reporter := NewMemoryBugReporter(server.Client(), staticURLResolver{memoryclient.Scenario: server.URL})
	entry := Entry{
		ID: "entry-1", CreatedAt: "2026-08-22T23:54:44.636107174Z", Title: "cache drift",
		Evidence: []string{"run://cache-test"},
		Bug:      planmodel.BugReportPayload{SignalType: "regression", Severity: "major", Repro: []string{"start service"}, Expected: "fresh cache", Actual: "stale cache", Description: "details", Context: map[string]string{"scenario": "plan-manager"}, HonestyFlags: []string{"minimal-context"}},
	}
	ref, err := reporter.FileBug(context.Background(), entry)
	if err != nil {
		t.Fatal(err)
	}
	got := owner.got
	if len(got.Observations) != 1 || !strings.Contains(got.Observations[0], "Observed: stale cache") || !strings.Contains(got.Observations[0], "Expected: fresh cache") {
		t.Fatalf("unexpected observation: %v", got)
	}
	if !strings.HasPrefix(got.RequestKey, "plan-manager/plan-log/entry-1/") || got.RoutingHint != "defect" {
		t.Fatalf("capture identity or hint lost: %v", got)
	}
	for _, item := range []string{"2026-08-22T23:54:44.636107174Z", "run://cache-test", "regression", "start service", "minimal-context"} {
		if !strings.Contains(got.Evidence, item) {
			t.Fatalf("evidence lost %q: %s", item, got.Evidence)
		}
	}
	if ref.System != memoryclient.Scenario || ref.Kind != "observation" || ref.Reference != "mem-1" {
		t.Fatalf("reference = %#v", ref)
	}
	replay, err := reporter.FileBug(context.Background(), entry)
	if err != nil || replay.Reference != ref.Reference || owner.got.RequestKey != got.RequestKey {
		t.Fatalf("exact retry changed the memory identity: ref=%#v err=%v", replay, err)
	}
}

type rememberOwner struct {
	journalconnect.UnimplementedJournalServiceHandler
	got *journal.RememberRequest
	err error
}

func (h *rememberOwner) Remember(_ context.Context, req *connect.Request[journal.RememberRequest]) (*connect.Response[journal.RememberResponse], error) {
	if h.err != nil {
		return nil, h.err
	}
	h.got = req.Msg
	return connect.NewResponse(&journal.RememberResponse{Entries: []*journal.Entry{{Id: "mem-1"}}}), nil
}

func TestMemoryBugReporterPreservesOwnerFailureDisposition(t *testing.T) {
	for _, test := range []struct {
		name        string
		code        connect.Code
		unavailable bool
	}{
		{"unavailable", connect.CodeUnavailable, true},
		{"deadline", connect.CodeDeadlineExceeded, true},
		{"rejected observation", connect.CodeInvalidArgument, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			owner := &rememberOwner{err: connect.NewError(test.code, errors.New("owner diagnosis"))}
			path, handler := journalconnect.NewJournalServiceHandler(owner)
			mux := http.NewServeMux()
			mux.Handle(path, handler)
			server := httptest.NewServer(mux)
			defer server.Close()
			ref, err := NewMemoryBugReporter(server.Client(), staticURLResolver{memoryclient.Scenario: server.URL}).FileBug(context.Background(), Entry{ID: "same-entry"})
			var unavailable ErrDownstreamUnavailable
			if err == nil || errors.As(err, &unavailable) != test.unavailable || ref.Reference != "" {
				t.Fatalf("owner failure became ref=%#v err=%v", ref, err)
			}
		})
	}
}

func TestSwarmRecordWriterForwardsClassificationAndPublishedDisposition(t *testing.T) {
	var got recordCaptureRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/records/capture" || r.Method != http.MethodPost {
			t.Fatalf("request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(recordCaptureResponse{Disposition: "published", Record: recordResponse{ID: "rec-1"}})
	}))
	defer server.Close()

	ref, err := NewSwarmRecordWriter(server.Client(), staticURLResolver{swarmManagerSystem: server.URL}).WriteRecord(context.Background(), Entry{ID: "entry-1", Record: planmodel.RecordPayload{Kind: "refactor", Scenario: "swarm-manager", Trigger: "test failure", Approach: "repair", Evidence: "go test", Outcome: "partial", CreatedBy: "agent-7"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "refactor" || got.Scenario != "swarm-manager" || got.Outcome != "partial" || got.CreatedBy != "agent-7" {
		t.Fatalf("classification was reshaped: %#v", got)
	}
	if ref.Reference != "rec-1" || ref.Capture.State != "published" {
		t.Fatalf("capture = %#v", ref)
	}
}

func TestDownstreamAdaptersMapResolutionFailureToUnavailable(t *testing.T) {
	_, err := NewMemoryBugReporter(http.DefaultClient, staticURLResolver{}).FileBug(context.Background(), Entry{ID: "entry-1"})
	var unavailable ErrDownstreamUnavailable
	if !errors.As(err, &unavailable) {
		t.Fatalf("FileBug error = %T %[1]v", err)
	}
	_, err = NewSwarmRecordWriter(http.DefaultClient, staticURLResolver{}).WriteRecord(context.Background(), Entry{ID: "entry-1"})
	if !errors.As(err, &unavailable) {
		t.Fatalf("WriteRecord error = %T %[1]v", err)
	}
}
