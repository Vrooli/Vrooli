package memoryclient

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"
)

type journalFixture struct {
	journalconnect.UnimplementedJournalServiceHandler
	requests chan *journal.RememberRequest
}

func (f journalFixture) Remember(_ context.Context, req *connect.Request[journal.RememberRequest]) (*connect.Response[journal.RememberResponse], error) {
	f.requests <- req.Msg
	response := &journal.RememberResponse{}
	if req.Msg.GetObservations()[0] != "no receipt" {
		response.Entries = []*journal.Entry{{Id: "entry-1"}}
	}
	return connect.NewResponse(response), nil
}

type fixedURL string

func (u fixedURL) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(u), nil
}

func TestRememberRequiresReceiptAndDeduplicatesExactReplays(t *testing.T) {
	requests := make(chan *journal.RememberRequest, 4)
	_, handler := journalconnect.NewJournalServiceHandler(journalFixture{requests: requests})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := New(server.Client(), fixedURL(server.URL))
	observation := Observation{Text: "observed failure", Evidence: "run-1", RoutingHint: "defect", RequestKey: "fixture/1"}
	for range 2 {
		if id, err := client.Remember(t.Context(), observation); id != "entry-1" || err != nil {
			t.Fatalf("remembered %q, %v", id, err)
		}
	}
	first, replay := <-requests, <-requests
	if !strings.HasPrefix(first.GetRequestKey(), "fixture/1/") || first.GetRequestKey() != replay.GetRequestKey() ||
		len(first.GetObservations()) != 1 || first.GetObservations()[0] != observation.Text ||
		first.GetEvidence() != observation.Evidence || first.GetRoutingHint() != observation.RoutingHint {
		t.Fatalf("unexpected request or replay: %v / %v", first, replay)
	}

	observation.Evidence = "run-2"
	if _, err := client.Remember(t.Context(), observation); err != nil {
		t.Fatal(err)
	}
	if revised := <-requests; revised.GetRequestKey() == first.GetRequestKey() {
		t.Fatal("revised evidence reused the earlier request key")
	}
	if id, err := client.Remember(t.Context(), Observation{Text: "no receipt"}); id != "" || connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("missing receipt confirmed as %q, %v", id, err)
	}
}
