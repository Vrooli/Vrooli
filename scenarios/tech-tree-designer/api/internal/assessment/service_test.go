package assessment

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
	world "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

type catalog struct {
	t     *testing.T
	claim map[string]any
}

func (c catalog) LoadWorld(_ context.Context, q *world.LoadWorldRequest) (*world.LoadWorldResponse, error) {
	require.Equal(c.t, "release-check", q.Kind)
	require.Equal(c.t, "queue", q.Id)
	require.Equal(c.t, uint32(17), q.Revision)
	page := new(world.LoadWorldResponse)
	if c.claim != nil {
		content, err := json.Marshal(c.claim)
		require.NoError(c.t, err)
		page.Documents = []*world.Document{{Kind: q.Kind, Id: q.Id, Json: string(content)}}
	}
	return page, nil
}

func TestPinnedAssessment(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ name, mode, want string }{
		{"all controls agree", "", "supported"}, {"mandatory failure", "fail", "blocked"}, {"contradictory controls", "conflict", "disputed"},
		{"missing scope", "empty", "unknown"}, {"independent tests alone", "single", "unknown"}, {"partial coverage", "partial", "unknown"},
		{"reader upgraded", "changed", "unknown"}, {"other deployment", "other", "unknown"}, {"old observation", "expired", "unknown"},
		{"observation not yet known", "future", "unknown"}, {"upstream input changed", "drift", "unknown"},
		{"another producer", "producer", "unknown"}, {"changed producer operation", "operation", "unknown"},
		{"another owner", "owner", "unknown"}, {"another reader operation", "reader-op", "unknown"},
		{"missing scope on old receipt", "missing", "unknown"}, {"joint scope has duplicate", "duplicate", "unknown"},
		{"order has no meaning", "reorder", "supported"}, {"changed joint identity", "joint", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := map[string]any{"id": "receive", "operation": "read", "owner": "class", "revision": "v1"}
			joint := map[string]any{"id": "joint", "operation": "end to end", "owner": "class", "revision": "v2", "joint": true}
			observed := func(id, rev, result string) map[string]any {
				scope := map[string]any{"target": "queue", "producer": "server", "operation": "send", "readers": []any{
					map[string]any{"id": "receive", "operation": "read", "owner": "class", "revision": "v1"},
					map[string]any{"id": "joint", "operation": "end to end", "owner": "class", "revision": "v2", "joint": true},
				}}
				return map[string]any{"scope": scope, "readerId": id, "revision": rev, "subject": "proposal1", "source": "report", "environment": "test", "knownAt": "2026-12-01T00:00:00Z", "expiresAt": "2026-12-20T00:00:00Z", "result": result}
			}
			a, b := observed("receive", "v1", "pass"), observed("joint", "v2", "pass")
			data := map[string]any{"id": "queue", "producer": "server", "operation": "send", "subject": "proposal1", "environment": "test", "coverage": "complete", "readers": []any{reader, joint}, "observations": []any{a, b}}
			switch tc.mode {
			case "producer":
				data["producer"] = "other"
			case "operation":
				data["operation"] = "delete"
			case "owner":
				reader["owner"] = "other"
			case "reader-op":
				reader["operation"] = "another operation"
			case "missing":
				delete(a, "scope")
			case "duplicate":
				b["scope"].(map[string]any)["readers"] = []any{joint, joint}
			case "reorder":
				data["readers"] = []any{joint, reader}
			case "joint":
				joint["owner"] = "new integrator"
			case "empty":
				data = nil
			case "single":
				joint["joint"] = false
			case "fail":
				a["result"] = "fail"
			case "changed":
				reader["revision"] = "v3"
			case "conflict":
				data["observations"] = []any{a, b, observed("receive", "v1", "fail")}
			case "partial":
				data["coverage"] = "partial"
			case "other":
				a["environment"] = "simulation"
			case "expired":
				a["expiresAt"] = now.Format(time.RFC3339)
			case "future":
				b["knownAt"] = "2026-12-16T00:00:00Z"
			case "drift":
				a["subject"] = "proposal2"
			}
			s := Service{catalog{t, data}}
			res, err := s.Assess(t.Context(), &pb.AssessReleaseRequest{WorldId: "demo", Revision: 17, Target: "queue"}, now)
			require.NoError(t, err)
			require.Equal(t, tc.want, res.Outcome)
			if tc.mode == "owner" || tc.mode == "reader-op" || tc.mode == "joint" {
				require.Len(t, res.Readers[1].Excluded, 1, "joint check must also become stale")
			}
			if tc.mode == "future" {
				require.Empty(t, res.Readers[1].Considered)
				require.Empty(t, res.Readers[1].Excluded)
			}
			if tc.mode == "expired" {
				require.Len(t, res.Readers[0].Excluded, 1)
			}
			if tc.mode == "conflict" {
				require.Len(t, res.Readers[0].Considered, 2)
			}
		})
	}
}
func TestHandlerReplay(t *testing.T) {
	out, err := (Service{}).Assess(t.Context(), new(pb.AssessReleaseRequest), time.Time{})
	require.NoError(t, err)
	require.Equal(t, "partial", out.Coverage)
	require.Equal(t, "blocked", out.Outcome)
	require.Equal(t, "HTTP 200", out.Readers[0].Considered[0].Detail)
	require.Equal(t, "HTTP 503", out.Readers[1].Considered[0].Detail)
	require.Contains(t, out.Next, "Device Control")
}
