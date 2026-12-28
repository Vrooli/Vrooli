package artifacts

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

type folderServer struct {
	artifactsconnect.UnimplementedArtifactsServiceHandler
	asked  *artifactsv1.ReturnFolderRequest
	states []artifactsv1.FolderState
}

func (s *folderServer) next() *connect.Response[artifactsv1.FolderTransferResponse] {
	state := s.states[0]
	s.states = s.states[1:]
	return connect.NewResponse(&artifactsv1.FolderTransferResponse{Transfer: &artifactsv1.FolderTransfer{Id: "t1", State: state, Reason: "source_missing"}})
}

func (s *folderServer) ReturnFolder(_ context.Context, r *connect.Request[artifactsv1.ReturnFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	s.asked = r.Msg
	return s.next(), nil
}

func (s *folderServer) GetFolderTransfer(context.Context, *connect.Request[artifactsv1.FolderTransferRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	return s.next(), nil
}

// A script that waits must be able to trust the exit code before it deletes
// the folder on the node.
func TestReturnFolderWaitsUntilTheFilesAreHome(t *testing.T) {
	pollEvery = time.Millisecond
	waiting, home, failed := artifactsv1.FolderState_FOLDER_STATE_WAITING, artifactsv1.FolderState_FOLDER_STATE_HOME, artifactsv1.FolderState_FOLDER_STATE_FAILED
	for _, last := range []artifactsv1.FolderState{home, failed} {
		s := &folderServer{states: []artifactsv1.FolderState{artifactsv1.FolderState_FOLDER_STATE_RETURNING, waiting, last}}
		mux := http.NewServeMux()
		mux.Handle(artifactsconnect.NewArtifactsServiceHandler(s))
		app := cliapptest.NewTestApp(t, mux)
		ctx, _ := cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "node-id"}, {Name: "there"}, {Name: "folder"}},
			Flags:       []cliapp.Flag{{Name: "if-there"}, {Name: "leave-at"}, {Name: "standby"}, {Name: "expect-bytes"}, {Name: "key"}, {Name: "leave-out-home", Bool: true}, {Name: "wait", Bool: true}},
		}, cliapptest.TestRunContextOptions{
			Positionals: map[string]string{"node-id": "n1", "there": "results", "folder": "back"},
			Flags:       map[string]string{"leave-at": "2026-12-25T18:00:00Z", "standby": "n2"},
			BoolFlags:   map[string]bool{"wait": true, "leave-out-home": true},
		})
		err := newHandlers(app).returnFolder(ctx)
		if last == home && err != nil || last == failed && (err == nil || !strings.Contains(err.Error(), "source_missing")) {
			t.Fatalf("%v: %v", last, err)
		}
		if s.asked.NodeId != "n1" || s.asked.TherePath != "results" || !filepath.IsAbs(s.asked.HerePath) || s.asked.StandbyNodeId != "n2" ||
			s.asked.LeaveAt.AsTime().Hour() != 18 || s.asked.IdempotencyKey == "" || !s.asked.LeaveOutHome || len(s.states) != 0 {
			t.Fatalf("%+v, %d answers unread", s.asked, len(s.states))
		}
	}
}
