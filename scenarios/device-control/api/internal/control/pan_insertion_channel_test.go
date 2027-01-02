package control

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fixturePanHelper struct {
	desktopv1connect.DesktopHelperServiceClient
	id       string
	inserted []string
	undid    []string
	stops    int
}

func (*fixturePanHelper) Open(_ context.Context, r *connect.Request[desktopv1.OpenRequest]) (*connect.Response[desktopv1.OpenResponse], error) {
	return connect.NewResponse(&desktopv1.OpenResponse{Lease: r.Msg.Lease}), nil
}

func (f *fixturePanHelper) SelectFocusedInsertion(_ context.Context, _ *connect.Request[desktopv1.SelectFocusedInsertionRequest]) (*connect.Response[desktopv1.FocusedInsertionTarget], error) {
	return connect.NewResponse(&desktopv1.FocusedInsertionTarget{SelectionId: f.id, Application: "fixture", Field: "editor", ExpiresAt: timestamppb.New(time.Now().Add(10 * time.Second))}), nil
}

func (f *fixturePanHelper) InsertFocusedText(_ context.Context, r *connect.Request[desktopv1.InsertFocusedTextRequest]) (*connect.Response[desktopv1.InsertFocusedTextResponse], error) {
	f.inserted = append(f.inserted, r.Msg.Text)
	return connect.NewResponse(&desktopv1.InsertFocusedTextResponse{}), nil
}

func (f *fixturePanHelper) UndoFocusedInsertion(_ context.Context, r *connect.Request[desktopv1.UndoFocusedInsertionRequest]) (*connect.Response[desktopv1.UndoFocusedInsertionResponse], error) {
	f.undid = append(f.undid, r.Msg.InsertionId)
	return connect.NewResponse(&desktopv1.UndoFocusedInsertionResponse{}), nil
}

func (f *fixturePanHelper) Stop(_ context.Context, _ *connect.Request[desktopv1.StopRequest]) (*connect.Response[desktopv1.StopResponse], error) {
	f.stops++
	return connect.NewResponse(&desktopv1.StopResponse{}), nil
}

func TestPanInsertionChannelScopesApprovalAndReleasesOnDisconnect(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Pan insertion requires the X11 helper")
	}
	svc, _ := testService(t)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	owner, err := NewLocalDesktopAdmission(svc, key, "fake", surface, func(context.Context) (desktophelper.Registration, error) {
		return desktophelper.Registration{Surface: surface, HelperID: "helper", SessionID: "x11", Epoch: 1}, nil
	})
	require.NoError(t, err)
	helper := &fixturePanHelper{id: uuid.NewString()}
	rpc := &desktopOwnerRPC{owner: owner, helper: helper, refresh: make(chan chan error)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		for {
			select {
			case reply := <-rpc.refresh:
				reply <- nil
			case <-ctx.Done():
				return
			}
		}
	}()
	stream, client := net.Pipe()
	defer client.Close()
	peer := admissionPeer(t)
	done := make(chan error, 1)
	go func() {
		done <- rpc.servePanInsertion(ctx, stream, peer, func(_ context.Context, pid uint32) error {
			if pid != uint32(os.Getpid()) {
				return os.ErrPermission
			}
			return nil
		})
	}()
	encoder, decoder := json.NewEncoder(client), json.NewDecoder(client)
	call := func(id uint64, operation, selection, text string) panInsertionReply {
		t.Helper()
		require.NoError(t, encoder.Encode(panInsertionRequest{ID: id, Operation: operation, SelectionID: selection, Text: text}))
		var reply panInsertionReply
		require.NoError(t, decoder.Decode(&reply))
		require.Equal(t, id, reply.ID)
		return reply
	}
	require.False(t, call(1, "insert", helper.id, "early").OK)
	require.True(t, call(2, "select", "", "").OK)
	require.False(t, call(3, "insert", uuid.NewString(), "wrong").OK)
	limit := 16 * 1024
	require.Equal(t, float64(limit), call(4, "capabilities", "", "").Value)
	require.False(t, call(5, "undo", helper.id, "").OK)
	text := strings.Repeat("日<", limit/4)
	require.False(t, call(6, "insert", helper.id, text+"x").OK)
	require.Equal(t, "inserted", call(7, "insert", helper.id, text).Value)
	require.False(t, call(8, "insert", helper.id, text).OK)
	require.True(t, call(9, "release", "", "").OK)
	require.True(t, call(10, "select", "", "").OK)
	require.False(t, call(11, "undo", helper.id, text).OK)
	require.Equal(t, "undone", call(12, "undo", helper.id, "").Value)
	require.False(t, call(13, "undo", helper.id, "").OK)
	require.NoError(t, client.Close())
	require.NoError(t, <-done)
	require.Equal(t, []string{text}, helper.inserted)
	require.Equal(t, []string{helper.id}, helper.undid)
	require.Equal(t, 2, helper.stops)
	require.Empty(t, svc.ListLiveSessions())
}
