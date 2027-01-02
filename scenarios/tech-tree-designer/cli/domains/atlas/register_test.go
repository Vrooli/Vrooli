package atlas

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	test "github.com/vrooli/cli-core/cliapptest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type received struct {
	rpc.UnimplementedAtlasServiceHandler
	load    *pb.LoadWorldRequest
	create  *pb.CreateWorldRequest
	commit  *pb.CommitWorldRequest
	history *pb.ListHistoryRequest
}

func world() *pb.World { return &pb.World{Id: "lab", Name: "Laboratory", Revision: 6} }
func (s *received) ListWorlds(_ context.Context, _ *connect.Request[pb.ListWorldsRequest]) (*connect.Response[pb.ListWorldsResponse], error) {
	return connect.NewResponse(&pb.ListWorldsResponse{Worlds: []*pb.World{world()}, NextCursor: "next"}), nil
}
func (s *received) CreateWorld(_ context.Context, req *connect.Request[pb.CreateWorldRequest]) (*connect.Response[pb.CreateWorldResponse], error) {
	s.create = req.Msg
	return connect.NewResponse(&pb.CreateWorldResponse{World: world()}), nil
}
func (s *received) LoadWorld(_ context.Context, req *connect.Request[pb.LoadWorldRequest]) (*connect.Response[pb.LoadWorldResponse], error) {
	s.load = req.Msg
	return connect.NewResponse(&pb.LoadWorldResponse{World: world(), Documents: []*pb.Document{{Kind: "tile", Id: "a", Revision: 2, Json: `{"id":"a"}`}}, Total: 1}), nil
}
func (s *received) CommitWorld(_ context.Context, req *connect.Request[pb.CommitWorldRequest]) (*connect.Response[pb.CommitWorldResponse], error) {
	s.commit = req.Msg
	return connect.NewResponse(&pb.CommitWorldResponse{World: world(), Commit: &pb.Commit{Revision: 6, RequestId: req.Msg.RequestId, Message: req.Msg.Message}}), nil
}
func (s *received) ListHistory(_ context.Context, req *connect.Request[pb.ListHistoryRequest]) (*connect.Response[pb.ListHistoryResponse], error) {
	s.history = req.Msg
	return connect.NewResponse(&pb.ListHistoryResponse{Commits: []*pb.Commit{{Revision: 6, Message: "Linked test"}}}), nil
}

func TestWorldCommands(t *testing.T) {
	server := &received{}
	_, handler := rpc.NewAtlasServiceHandler(server)
	core := test.NewTestApp(t, handler)
	g, err := Register(core, test.ReadManifest(t))
	require.NoError(t, err)
	run := func(name string, args ...string) string {
		t.Helper()
		output, err := test.RunCommand(t, test.FindCommand(t, []cliapp.SubcommandGroup{g}, GroupName, name), core, args...)
		require.NoError(t, err)
		return output
	}
	list := run("list", "--limit", "1")
	require.Contains(t, list, "Laboratory")
	require.Contains(t, list, "--cursor next")
	run("create", "Alternative", "--from", "lab", "--source-revision", "6", "--request-id", "fork")
	require.True(t, proto.Equal(&pb.CreateWorldRequest{Name: "Alternative", SourceWorldId: "lab", SourceRevision: 6, RequestId: "fork"}, server.create))
	run("create", "Imported", "--import-ontology", "--request-id", "snapshot")
	require.True(t, server.create.ImportOntology)
	var page pb.LoadWorldResponse
	wire := run("load", "lab", "--revision", "6", "--kind", "tile", "--parent", "a", "--query", "hello", "--limit", "12", "--cursor", "after", "--json")
	require.NoError(t, protojson.Unmarshal([]byte(wire), &page))
	require.Equal(t, uint32(2), page.Documents[0].Revision)
	require.True(t, proto.Equal(&pb.LoadWorldRequest{WorldId: "lab", Revision: 6, Kind: "tile", Parent: proto.String("a"), Query: "hello", Limit: 12, Cursor: "after"}, server.load))
	run("load", "lab", "--kind", "tile", "--parent", "")
	require.Equal(t, proto.String(""), server.load.Parent, "explicit root filter must survive CLI normalization")
	path := filepath.Join(t.TempDir(), "batch.json")
	require.NoError(t, os.WriteFile(path, []byte(`[{"kind":"thought","id":"t","data":{ "id":"t","number":9007199254740993 }},{"kind":"tile","id":"u","remove":true}]`), 0600))
	result := run("commit", "lab", "--expected-revision", "5", "--request-id", "edit", "--message", "Review scope", "--from-file", path)
	require.Contains(t, result, "Review scope")
	require.Equal(t, "lab", server.commit.WorldId)
	require.Equal(t, uint32(5), server.commit.ExpectedRevision)
	require.Equal(t, "edit", server.commit.RequestId)
	require.Len(t, server.commit.Changes, 2)
	require.Equal(t, `{ "id":"t","number":9007199254740993 }`, server.commit.Changes[0].Json)
	require.True(t, server.commit.Changes[1].Remove)
	require.Contains(t, run("history", "lab", "--kind", "thought", "--id", "t"), "Linked test")
	require.True(t, proto.Equal(&pb.ListHistoryRequest{WorldId: "lab", Kind: "thought", Id: "t"}, server.history))
}

func TestMalformedChangeFiles(t *testing.T) {
	for _, text := range []string{`[]`, `[{}] []`, `{}`, `[{"data":{},"json":"{}"}]`, `[{"delete":true}]`} {
		_, err := normalizeChanges([]byte(text))
		require.Error(t, err)
	}
}
