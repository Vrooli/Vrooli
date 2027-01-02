package kept

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"

	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestEveryCallHasACommand(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	cliapp.RequireProtoServiceCoverage(t, manifest, keptv1.File_data_backup_manager_v1_kept_kept_proto, "KeptService")
	if _, err := Register(&cliapp.ScenarioApp{}, manifest); err != nil {
		t.Fatal(err)
	}
}

type server struct {
	keptconnect.UnimplementedKeptServiceHandler
	asked  *keptv1.KeepFolderRequest
	states []keptv1.KeptState
}

func (s *server) KeepFolder(_ context.Context, r *connect.Request[keptv1.KeepFolderRequest]) (*connect.Response[keptv1.KeptCopyResponse], error) {
	s.asked = r.Msg
	return connect.NewResponse(&keptv1.KeptCopyResponse{Copy: &keptv1.KeptCopy{Id: "c1", State: keptv1.KeptState_KEPT_STATE_COPYING}}), nil
}

func (s *server) GetKeptCopy(context.Context, *connect.Request[keptv1.KeptCopyRequest]) (*connect.Response[keptv1.KeptCopyResponse], error) {
	state := s.states[0]
	s.states = s.states[1:]
	return connect.NewResponse(&keptv1.KeptCopyResponse{Copy: &keptv1.KeptCopy{Id: "c1", State: state, Reason: "corrupt"}}), nil
}

// A script that waits must be able to trust the exit code before it deletes
// the original.
func TestKeepWaitsAndFailsWhenTheCopyDoes(t *testing.T) {
	for last, fails := range map[keptv1.KeptState]bool{keptv1.KeptState_KEPT_STATE_KEPT: false, keptv1.KeptState_KEPT_STATE_FAILED: true} {
		s := &server{states: []keptv1.KeptState{keptv1.KeptState_KEPT_STATE_CHECKING, last}}
		mux := http.NewServeMux()
		mux.Handle(keptconnect.NewKeptServiceHandler(s))
		app := cliapptest.NewTestApp(t, mux)
		h := newHandlers(app)
		h.clock = scheduletest.New(time.Time{})
		ctx, _ := cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "folder"}}, Flags: []cliapp.Flag{{Name: "days"}, {Name: "name"}, {Name: "key"}, {Name: "wait", Bool: true}},
		}, cliapptest.TestRunContextOptions{Positionals: map[string]string{"folder": "work"}, Flags: map[string]string{"days": "7"}, BoolFlags: map[string]bool{"wait": true}})
		err := h.keep(ctx)
		if (err != nil) != fails || fails && !strings.Contains(err.Error(), "corrupt") {
			t.Fatalf("%v: %v", last, err)
		}
		if !filepath.IsAbs(s.asked.Folder) || s.asked.Days != 7 || s.asked.IdempotencyKey == "" {
			t.Fatalf("%+v", s.asked)
		}
	}
}
