package performance

import (
	"net/http/httptest"
	"testing"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"

	"scenario-to-cloud/cli/internal/testfakes"
	"scenario-to-cloud/cli/internal/transport"
)

func testCommands(t *testing.T) (Commands, *testfakes.Server) {
	t.Helper()
	fake := testfakes.NewServer()
	fake.Deployments.Performance = &deploymentsv1.DeploymentPerformanceSummary{
		SchemaVersion:        "1",
		WindowFrom:           "2026-01-01T00:00:00Z",
		WindowTo:             "2026-01-20T00:00:00Z",
		RunCount:             2,
		Duration:             &deploymentsv1.DeploymentDurationStats{Count: 2, AvgMs: 450000, MinMs: 300000, MaxMs: 600000},
		Downtime:             &deploymentsv1.DeploymentDurationStats{Count: 1, AvgMs: 30000, MinMs: 30000, MaxMs: 30000},
		DowntimeUnknownCount: 1,
	}
	srv := httptest.NewServer(fake.Mux)
	t.Cleanup(srv.Close)
	tr := transport.ForBaseURL(srv.URL)
	return Commands{Client: NewClient(tr)}, fake
}

// TestPerformanceCommandsDispatch proves each subcommand calls its own RPC and
// renders the answer without error.
func TestPerformanceCommandsDispatch(t *testing.T) {
	cases := []struct {
		verb string
		call string
	}{
		{"duration", "SummarizeDeploymentDuration"},
		{"downtime", "SummarizeDeploymentDowntime"},
		{"summary", "SummarizeDeploymentPerformance"},
	}
	for _, tc := range cases {
		t.Run(tc.verb, func(t *testing.T) {
			c, fake := testCommands(t)
			if err := c.Run([]string{tc.verb, "--window", "last_month", "--environment", "production"}); err != nil {
				t.Fatalf("%s: %v", tc.verb, err)
			}
			found := false
			for _, call := range fake.Deployments.Calls {
				if call == tc.call {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s did not call %s (calls: %v)", tc.verb, tc.call, fake.Deployments.Calls)
			}
		})
	}
}

// TestWindowTokenMapsToProto proves the canonical token becomes the structured
// TimeWindow message the server resolves deterministically.
func TestWindowTokenMapsToProto(t *testing.T) {
	if got := windowProto("this_week"); got.GetToken().String() != "TIME_WINDOW_TOKEN_THIS_WEEK" {
		t.Fatalf("this_week mapped to %v", got.GetToken())
	}
	if got := windowProto("bogus"); got != nil {
		t.Fatalf("bogus token should leave the window unset, got %v", got)
	}
	if got := windowProto(""); got.GetToken().String() != "TIME_WINDOW_TOKEN_THIS_MONTH" {
		t.Fatalf("empty token should default to this_month, got %v", got.GetToken())
	}
}

func TestPerformanceUsage(t *testing.T) {
	c, _ := testCommands(t)
	if err := c.Run(nil); err != nil {
		t.Fatalf("usage must exit 0: %v", err)
	}
	if err := c.Run([]string{"bogus"}); err == nil {
		t.Fatalf("unknown subcommand must error")
	}
}
