package carrier

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/nodereach"
	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
)

type bridge struct {
	artifactsconnect.UnimplementedArtifactsServiceHandler
	asked *artifactsv1.ReturnFolderRequest
	no    error
}

func (b *bridge) ReturnFolder(_ context.Context, r *connect.Request[artifactsv1.ReturnFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	b.asked = r.Msg
	if b.no != nil {
		return nil, b.no
	}
	return connect.NewResponse(&artifactsv1.FolderTransferResponse{Transfer: &artifactsv1.FolderTransfer{Id: "t1", State: Waiting, Reason: "prepared"}}), nil
}

func start(t *testing.T) (*Carrier, *bridge, *httptest.Server) {
	t.Helper()
	b := &bridge{}
	mux := http.NewServeMux()
	mux.Handle(artifactsconnect.NewArtifactsServiceHandler(b))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &Carrier{Bridge: nodereach.New(nodereach.Config{ResolveBridgeURL: func(context.Context) (string, error) { return server.URL, nil }})}, b, server
}

func TestAPreparedReturnTellsTheOtherComputerWhenAndWhere(t *testing.T) {
	c, b, _ := start(t)
	end := time.Now().Add(time.Hour).Truncate(time.Second)
	got, err := c.Return(context.Background(), Return{Key: "k", NodeID: "n", There: Everything, Here: "/back", LeaveAt: end, Standby: "harbor", ExpectBytes: 9})
	if err != nil || got.GetId() != "t1" {
		t.Fatal(got, err)
	}
	if !b.asked.GetLeaveAt().AsTime().Equal(end) || b.asked.GetStandbyNodeId() != "harbor" || b.asked.GetExpectBytes() != 9 {
		t.Fatalf("%v", b.asked)
	}
	if _, err := c.Return(context.Background(), Return{Key: "k2", NodeID: "n"}); err != nil || b.asked.GetLeaveAt() != nil {
		t.Fatalf("a return for now has a time: %v (%v)", b.asked.GetLeaveAt(), err)
	}
}

// An app gives up on a final no and asks again after anything else. Mixing
// them up loses files, or asks for ever.
func TestAFinalNoDiffersFromABridgeThatIsAway(t *testing.T) {
	c, b, server := start(t)
	ask := func() *nodereach.Error {
		t.Helper()
		_, err := c.Return(context.Background(), Return{Key: "k", NodeID: "n"})
		var failed *nodereach.Error
		if !errors.As(err, &failed) {
			t.Fatalf("%v", err)
		}
		return failed
	}
	for code, final := range map[connect.Code]bool{
		connect.CodeInvalidArgument: true, connect.CodePermissionDenied: true, connect.CodeNotFound: true,
		connect.CodeUnauthenticated: false, connect.CodeInternal: false, connect.CodeUnavailable: false,
	} {
		b.no = connect.NewError(code, errors.New("why"))
		if failed := ask(); failed.Final != final || failed.Detail != "why" {
			t.Errorf("%v: final %v, %q", code, failed.Final, failed.Detail)
		}
	}
	server.Close()
	if ask().Final {
		t.Error("a Bridge that is away said no for good")
	}
}

// These texts end up on a page, so they hold no program's own words.
func TestWhatIsSaidWhenACopyCannotBeKept(t *testing.T) {
	k := &backupManager{}
	mux := http.NewServeMux()
	mux.Handle(keptconnect.NewKeptServiceHandler(k))
	server := httptest.NewServer(mux)
	defer server.Close()
	find := func(context.Context) (string, error) { return server.URL, nil }
	lost := errors.New(`exec: "vrooli": executable file not found in $PATH`)
	ask := func(find func(context.Context) (string, error)) error {
		_, err := (&Carrier{Backups: find}).KeptRoom(context.Background(), 1)
		return err
	}
	if err := ask(func(context.Context) (string, error) { return "", lost }); err == nil || err.Error() != "Data Backup Manager is not running" || !errors.Is(err, lost) {
		t.Errorf("not found: %v", err)
	}
	for code, want := range map[connect.Code]string{
		connect.CodeFailedPrecondition: "Data Backup Manager refused: why",
		connect.CodeInternal:           "Data Backup Manager could not do it just now",
	} {
		k.no = connect.NewError(code, errors.New("why"))
		if err := ask(find); err == nil || err.Error() != want || connect.CodeOf(err) != code {
			t.Errorf("%v: %v", code, err)
		}
	}
	server.Close()
	if err := ask(find); err == nil || err.Error() != "Data Backup Manager does not answer" {
		t.Errorf("away: %v", err)
	}
}

type backupManager struct {
	keptconnect.UnimplementedKeptServiceHandler
	no error
}

func (b *backupManager) CheckKeptRoom(context.Context, *connect.Request[keptv1.CheckKeptRoomRequest]) (*connect.Response[keptv1.CheckKeptRoomResponse], error) {
	return nil, b.no
}

func TestVerifyFindsAChangedFile(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "a")
	if err := os.WriteFile(file, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, _, err := folders.Scan(context.Background(), folder, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &Carrier{}
	if err := errors.Join(os.Chmod(file, 0o600), c.Verify(context.Background(), folder, d.Contents)); err != nil {
		t.Fatalf("other permissions made it another folder: %v", err)
	}
	if err := os.WriteFile(file, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, digest := range []string{d.Contents, ""} {
		if err := c.Verify(context.Background(), folder, digest); !errors.Is(err, ErrDifferent) {
			t.Fatalf("digest %q: %v", digest, err)
		}
	}
}

func TestMoreFilesLeaveEarlier(t *testing.T) {
	end := time.Now()
	if some, many := LeaveBy(end, 1<<30), LeaveBy(end, 20<<30); !many.Before(some) || !some.Before(end) || end.Sub(many) < 30*time.Minute {
		t.Fatalf("1 GB leaves %v before the end, 20 GB %v", end.Sub(some), end.Sub(many))
	}
}
