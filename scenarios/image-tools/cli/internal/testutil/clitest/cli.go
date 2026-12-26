// Package clitest drives registered commands against a local HTTP fixture.
// Tests use the production argument parser, Connect codec and output renderer.
package clitest

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"google.golang.org/protobuf/proto"
)

type Register func(*cliapp.ScenarioApp, []byte) (cliapp.SubcommandGroup, error)

// Unary expects exactly one typed RPC. A nil reply simulates a denied call.
func Unary[Request, Response any, P interface {
	*Request
	proto.Message
}](t *testing.T, mux *http.ServeMux, path string, want P, reply *Response) {
	t.Helper()
	var calls atomic.Int32
	mux.Handle(path, connect.NewUnaryHandler(path, func(_ context.Context, r *connect.Request[Request]) (*connect.Response[Response], error) {
		calls.Add(1)
		if !proto.Equal(P(r.Msg), want) {
			t.Errorf("%s got %v, want %v", path, r.Msg, want)
		}
		if reply == nil {
			return nil, connect.NewError(connect.CodePermissionDenied, os.ErrPermission)
		}
		return connect.NewResponse(reply), nil
	}))
	t.Cleanup(func() {
		if n := calls.Load(); n != 1 {
			t.Errorf("%s called %d times, want once", path, n)
		}
	})
}

// Check includes the command line in failures and checks both status and output.
func Check(t *testing.T, register Register, server http.Handler, command, wantError string, contains ...string) string {
	t.Helper()
	core := cliapptest.NewTestApp(t, server)
	group, err := register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Fields(command)
	cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, group.Name, argv[0])
	out, err := cliapptest.RunCommand(t, cmd, core, argv[1:]...)
	if (wantError == "" && err != nil) || (wantError != "" && (err == nil || !strings.Contains(err.Error(), wantError))) {
		t.Errorf("%s returned %v, want error containing %q, output %s", command, err, wantError, out)
	}
	for _, want := range contains {
		if !strings.Contains(out, want) {
			t.Errorf("%s lacks %q in %s", command, want, out)
		}
	}
	return out
}

// RPC covers commands with a single service call.
func RPC[R, S any, P interface {
	*R
	proto.Message
}](t *testing.T, register Register, command, path string, want P, reply *S, contains ...string) {
	t.Helper()
	t.Run(command, func(t *testing.T) {
		mux := http.NewServeMux()
		Unary(t, mux, path, want, reply)
		Check(t, register, mux, command, "", contains...)
	})
}
