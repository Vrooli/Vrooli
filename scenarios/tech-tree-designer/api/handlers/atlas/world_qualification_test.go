//go:build atlas_qualification

package atlas

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"tech-tree-designer/internal/graph"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	sda "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/graph"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
	draft "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func analyzerCapture(t *testing.T) *sda.DescribeInterfaceGraphResponse {
	bytes, err := os.ReadFile(os.Getenv("ATLAS_SDA"))
	require.NoError(t, err)
	captured := &sda.DescribeInterfaceGraphResponse{}
	require.NoError(t, protojson.Unmarshal(bytes, captured))
	require.NotEmpty(t, captured.GetGraph().GetNodes())
	require.NotEmpty(t, captured.GetGraph().GetEdges())
	return captured
}

// All inputs are local test records. The imported repository case preserves
// parallel directions, exact SDA evidence and errors. No graph RPC is emitted.
type cohort struct {
	world    string
	revision uint32
	hub      string
	degree   int
	names    []string
	edges    int
}

func (m *measurements) seed(profile string) cohort {
	t := m.t
	ctx := t.Context()
	w, err := m.world.CreateWorld(ctx, &pb.CreateWorldRequest{Name: profile, RequestId: "create"})
	require.NoError(t, err)
	cut := cohort{world: w.World.Id, revision: 1}
	hash := sha256.New()
	degrees := map[string]int{}
	var changes []*pb.Change
	flush := func() {
		if len(changes) == 0 {
			return
		}
		r, err := m.world.CommitWorld(ctx, &pb.CommitWorldRequest{WorldId: cut.world, RequestId: fmt.Sprintf("batch-%d", cut.revision), Message: "Import qualification cohort", ExpectedRevision: cut.revision, Changes: changes})
		require.NoError(t, err)
		cut.revision = r.World.Revision
		changes = nil
	}
	add := func(kind, id string, fields map[string]any) {
		fields["id"] = id
		raw, err := json.Marshal(fields)
		require.NoError(t, err)
		fmt.Fprintf(hash, "%s %s\n", kind, raw)
		changes = append(changes, &pb.Change{Kind: kind, Id: id, Json: string(raw)})
		if len(changes) == 1000 {
			flush()
		}
	}
	node := func(name, level, parent string) {
		cut.names = append(cut.names, name)
		add("tile", name, map[string]any{"name": name, "kind": level, "parent": parent})
	}
	edge := func(target, source string, evidence any) {
		cut.edges++
		degrees[target]++
		add("connection", fmt.Sprintf("edge-%06d", cut.edges), map[string]any{"target": target, "system": source, "sourceRecord": evidence, "relation": "compose", "status": "proposed", "rationale": "test cohort"})
	}
	metadata := map[string]any{"profile": profile}
	if profile == "repository" {
		captured := analyzerCapture(t)
		seen := map[string]bool{}
		for _, n := range captured.Graph.Nodes {
			node(n.Scenario, "sector", "")
			seen[n.Scenario] = true
		}
		flush()
		sources := map[string]bool{}
		samples := 0
		for _, e := range captured.Graph.Edges {
			require.True(t, seen[e.FromScenario])
			edge(e.FromScenario, e.ToScenario, e)
			for _, ev := range e.Evidence {
				samples++
				sources[e.FromScenario+"/"+ev.Path] = true
			}
		}
		metadata["computedAt"] = captured.ComputedAt
		metadata["extractionErrors"] = len(captured.Graph.Errors)
		metadata["sourcePaths"] = len(sources)
		metadata["sourceObservations"] = samples
	} else {
		id := func(i int) string { return fmt.Sprintf("tile-%05d", i) }
		node(id(0), "sector", "")
		for i := 1; i < 10; i++ {
			node(id(i), "domain", id(0))
		}
		for i := 10; i < 100; i++ {
			node(id(i), "capability", id(1+i%9))
		}
		for i := 100; i < 10000; i++ {
			node(id(i), "app", id(10+i%90))
		}
		for i := 0; i < 100000; i++ {
			target := i % 10000
			if profile == "skew" || profile == "constrained" {
				target = 1 + i%9999
				if i < 5000 {
					target = 0
				}
			}
			edge(id(target), fmt.Sprintf("system-%05d", i%9989), "synthetic")
		}
	}
	flush()
	hist := map[int]int{}
	for _, name := range cut.names {
		degree := degrees[name]
		hist[degree]++
		if degree > cut.degree {
			cut.degree = degree
			cut.hub = name
		}
	}
	require.NotEmpty(t, cut.hub)
	if profile == "skew" || profile == "constrained" {
		require.Equal(t, 5000, cut.degree)
	}
	metadata["nodes"] = len(cut.names)
	metadata["edges"] = cut.edges
	metadata["degreeHistogram"] = hist
	metadata["revisions"] = cut.revision
	metadata["documentSha256"] = fmt.Sprintf("%x", hash.Sum(nil))
	if profile != "repository" {
		require.GreaterOrEqual(t, int(cut.revision), 100)
		full := maxDraft(cut.world, cut.revision)
		full.Id, full.RequestId = "scope", "scope"
		_, err = m.proposals.ReviseProposal(ctx, full)
		require.NoError(t, err)
		var retained int
		require.NoError(t, m.db.QueryRow("SELECT sum(length(content)) FROM review_content").Scan(&retained))
		require.Equal(t, 64<<20, retained)
		metadata["artifactBytes"] = retained
		metadata["artifacts"] = len(full.Entries)
	}
	require.NoError(t, m.log.Encode(metadata))
	return cut
}

type observed struct {
	elapsed       time.Duration
	size, records int
	err           error
}

func queryPage(ctx context.Context, client rpc.AtlasServiceClient, r *pb.LoadWorldRequest, expected int) observed {
	start := time.Now()
	p, err := client.LoadWorld(ctx, connect.NewRequest(r))
	value := observed{elapsed: time.Since(start), err: err}
	if err != nil {
		return value
	}
	value.size = proto.Size(p.Msg)
	value.records = len(p.Msg.Documents)
	if value.size > 1<<20 || value.records == 0 || value.records > 100 || p.Msg.World.Id != r.WorldId || (r.Revision != 0 && p.Msg.World.Revision != r.Revision) || (expected >= 0 && int(p.Msg.Total) != expected) {
		value.err = fmt.Errorf("inconsistent response: %d/%d records at revision %d", value.records, p.Msg.Total, p.Msg.World.Revision)
	}
	return value
}

func (m *measurements) record(name string, v observed) {
	row := map[string]any{"workload": name, "us": v.elapsed.Microseconds(), "ok": v.err == nil, "records": v.records, "bytes": v.size}
	if v.err != nil {
		row["error"] = v.err.Error()
	}
	require.NoError(m.t, m.log.Encode(row))
	if v.err != nil {
		m.t.Error(v.err)
	}
}

func (m *measurements) round(client rpc.AtlasServiceClient, cut cohort, name string, i int) {
	ctx := m.t.Context()
	ready := make(chan struct{})
	var wg sync.WaitGroup
	var observations [5]observed
	// A foreground draft, a history reader and four clients start together.
	for k := 0; k < 4; k++ {
		wg.Go(func() {
			<-ready
			observations[k] = queryPage(ctx, client, &pb.LoadWorldRequest{WorldId: cut.world, Target: cut.hub, Revision: cut.revision}, cut.degree)
		})
	}
	wg.Go(func() {
		<-ready
		start := time.Now()
		r, err := client.ListHistory(ctx, connect.NewRequest(&pb.ListHistoryRequest{WorldId: cut.world}))
		observations[4] = observed{elapsed: time.Since(start), err: err}
		if err == nil {
			observations[4].records = len(r.Msg.Commits)
			observations[4].size = proto.Size(r.Msg)
		}
	})
	key := fmt.Sprintf("foreground-%s-%03d", name, i)
	r := &draft.ReviseProposalRequest{Id: key, RequestId: key, Title: "Concurrent revision", WorldId: cut.world, WorldRevision: cut.revision,
		Entries: []*draft.EntryInput{{Path: "docs/workspace-qualification.md", Text: proto.String("Compare the affected systems in this revision.")}}}
	close(ready)
	start := time.Now()
	_, err := m.proposals.ReviseProposal(ctx, r)
	m.sample(name+"-foreground-proposal", start, err, len(r.Entries[0].GetText()), 1)
	wg.Wait()
	for _, x := range observations[:4] {
		m.record(name+"-concurrent-neighborhood", x)
	}
	m.record(name+"-background-history", observations[4])
}

func TestWorkspaceQualification(t *testing.T) {
	m := setupTrial(t)
	ctx := t.Context()
	cut := m.seed(os.Getenv("ATLAS_PROFILE"))
	router := mux.NewRouter()
	Module(m.world).Mount(router)
	srv := httptest.NewServer(router)
	defer srv.Close()
	browser := srv.Client()
	client := rpc.NewAtlasServiceClient(browser, srv.URL, connect.WithProtoJSON())
	// Verify complete high-degree traversal and continuity, beyond page one.
	got := map[string]bool{}
	query := &pb.LoadWorldRequest{WorldId: cut.world, Target: cut.hub, Limit: 500}
	pages := 0
	for {
		page, err := client.LoadWorld(ctx, connect.NewRequest(query))
		require.NoError(t, err)
		require.Equal(t, cut.revision, page.Msg.World.Revision)
		require.Equal(t, cut.degree, int(page.Msg.Total))
		require.LessOrEqual(t, len(page.Msg.Documents), 500)
		pages++
		for _, item := range page.Msg.Documents {
			require.False(t, got[item.Id])
			got[item.Id] = true
		}
		if page.Msg.NextCursor == "" {
			break
		}
		query.Cursor = page.Msg.NextCursor
	}
	require.Equal(t, cut.degree, len(got))
	require.NoError(t, m.log.Encode(map[string]int{"neighborhoodPages": pages, "distinctConnections": len(got)}))
	sort.Strings(cut.names)
	for _, phase := range []string{"cold", "warm"} {
		reset := func() {
			if phase == "cold" {
				m.db.SetMaxIdleConns(0)
				m.db.SetMaxIdleConns(1)
				browser.CloseIdleConnections()
			}
		}
		for i := 0; i < m.trials; i++ {
			id := cut.names[(i*73)%len(cut.names)]
			reset()
			m.record(phase+"-first-page", queryPage(ctx, client, &pb.LoadWorldRequest{WorldId: cut.world, Parent: proto.String("")}, -1))
			reset()
			m.record(phase+"-adjacency", queryPage(ctx, client, &pb.LoadWorldRequest{WorldId: cut.world, Target: cut.hub}, cut.degree))
			reset()
			m.record(phase+"-search", queryPage(ctx, client, &pb.LoadWorldRequest{WorldId: cut.world, Kind: "tile", Query: id}, -1))
			reset()
			m.record(phase+"-pinned-record", queryPage(ctx, client, &pb.LoadWorldRequest{WorldId: cut.world, Kind: "tile", Id: cut.names[0], Revision: cut.revision}, 1))
			reset()
			m.round(client, cut, phase, i)
		}
	}
}

type degradedSource struct {
	data        *sda.DescribeInterfaceGraphResponse
	unavailable bool
}

func (s degradedSource) DescribeInterfaceGraph(ctx context.Context, _ graph.SDAInterfaceGraphRequest) (*graph.SDAInterfaceGraphResponse, error) {
	if s.unavailable {
		return nil, errors.New("injected owner outage")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(250 * time.Millisecond):
		return &graph.SDAInterfaceGraphResponse{Graph: s.data.Graph, ComputedAt: s.data.ComputedAt}, nil
	}
}

func TestDegradedQualification(t *testing.T) {
	m := setupTrial(t)
	ctx := t.Context()
	data := analyzerCapture(t)
	makeSource := func(off bool) *graph.Service { return graph.NewService(graph.NewSDASource(degradedSource{data, off})) }
	slow, off := makeSource(false), makeSource(true)
	arrivals := make(chan struct{}, 16)
	release := make(chan struct{})
	srv := httptest.NewServer(bounded(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { arrivals <- struct{}{}; <-release })))
	defer srv.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(release)
	client := rpc.NewAtlasServiceClient(srv.Client(), srv.URL)
	for range 16 {
		wg.Go(func() { _, _ = client.ListWorlds(ctx, connect.NewRequest(&pb.ListWorldsRequest{})) })
	}
	for range 16 {
		<-arrivals
	}
	for _, phase := range []string{"cold", "warm"} {
		for i := 0; i < m.trials; i++ {
			if phase == "cold" {
				slow, off = makeSource(false), makeSource(true)
				srv.Client().CloseIdleConnections()
				m.db.SetMaxIdleConns(0)
				m.db.SetMaxIdleConns(1)
			}
			start := time.Now()
			_, err := client.ListWorlds(ctx, connect.NewRequest(&pb.ListWorldsRequest{}))
			if connect.CodeOf(err) != connect.CodeResourceExhausted {
				m.sample(phase+"-overload", start, fmt.Errorf("expected explicit overload, received %v", err))
			}
			m.sample(phase+"-overload", start, nil)
			start = time.Now()
			failed, err := off.Describe(ctx, graph.SourceRequest{})
			if err == nil && (len(failed.Errors) == 0 || !strings.Contains(failed.Errors[0].Message, "outage")) {
				err = errors.New("source loss appeared healthy")
			}
			m.sample(phase+"-unavailable", start, err)
			start = time.Now()
			result, err := slow.Describe(ctx, graph.SourceRequest{})
			if err == nil && (len(result.Nodes) == 0 || len(result.Errors) != len(data.Graph.Errors) || result.ComputedAt != data.ComputedAt) {
				err = errors.New("incomplete source attribution after slow response")
			}
			m.sample(phase+"-source-250ms", start, err, proto.Size(result), len(result.GetNodes()))

			// Hold the only SQLite connection, observe that the request has
			// joined the queue, then time acknowledgement from cancellation.
			lock, err := m.db.Conn(ctx)
			require.NoError(t, err)
			before := m.db.Stats().WaitCount
			pending, cancel := context.WithCancel(ctx)
			resultErr := make(chan error, 1)
			go func() { _, err := m.world.ListWorlds(pending, &pb.ListWorldsRequest{}); resultErr <- err }()
			deadline := time.Now().Add(time.Second)
			for m.db.Stats().WaitCount == before && time.Now().Before(deadline) {
				runtime.Gosched()
			}
			waiting := m.db.Stats().WaitCount > before
			start = time.Now()
			cancel()
			err = <-resultErr
			if waiting && errors.Is(err, context.Canceled) {
				err = nil
			} else {
				err = fmt.Errorf("cancellation not observed while blocked: %v", err)
			}
			m.sample(phase+"-cancel", start, err)
			require.NoError(t, lock.Close())
		}
	}
}
