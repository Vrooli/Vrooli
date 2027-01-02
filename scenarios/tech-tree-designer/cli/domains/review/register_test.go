package review

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review/review_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type capture struct {
	rpc.UnimplementedReviewServiceHandler
	request *pb.ReviseProposalRequest
}

func (c *capture) ReviseProposal(ctx context.Context, req *connect.Request[pb.ReviseProposalRequest]) (*connect.Response[pb.Proposal], error) {
	c.request = req.Msg
	return connect.NewResponse(&pb.Proposal{Summary: &pb.ProposalSummary{Title: req.Msg.Title, Revision: 2, Id: req.Msg.Id}}), nil
}

func TestProposalCLITransportsPinnedRevision(t *testing.T) {
	c := &capture{}
	server := http.NewServeMux()
	server.Handle(rpc.NewReviewServiceHandler(c))
	core := cliapptest.NewTestApp(t, server)
	httpClient, url := cliapp.NewConnectHTTPClient(core)
	h := handlers{rpc.NewReviewServiceClient(httpClient, url)}
	file := filepath.Join(t.TempDir(), "proposal.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"id":"seat-return","requestId":"k","expectedRevision":1,"worldId":"school","worldRevision":7,"title":"Seat return","entries":[{"path":"docs/return.md","text":"Line\n"}]}`), 0600))
	run, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "from-file"}}}, cliapptest.TestRunContextOptions{JSON: true, Flags: map[string]string{"from-file": file}})
	require.NoError(t, h.revise(run))
	require.Equal(t, uint32(7), c.request.WorldRevision)
	require.Equal(t, "Line\n", c.request.Entries[0].GetText())
	var p pb.Proposal
	require.NoError(t, protojson.Unmarshal(out.Bytes(), &p))
	require.Equal(t, uint32(2), p.Summary.Revision)
	require.NoError(t, os.WriteFile(file, []byte(`{"grant":true}`), 0600))
	require.Error(t, h.revise(run))
}

func TestRegisterReviewOperations(t *testing.T) {
	b, err := os.ReadFile("../../manifest.json")
	require.NoError(t, err)
	group, err := Register(&cliapp.ScenarioApp{}, b)
	require.NoError(t, err)
	require.Equal(t, GroupName, group.Name)
	require.Len(t, group.Subcommands, 6)
}
