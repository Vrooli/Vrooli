package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	connectrpc "connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

func shortSocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "dc-cli-sock-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDesktopCLIAccountAuthorityNeverFallsBack(t *testing.T) {
	dir := shortSocketDir(t)
	socket := filepath.Join(dir, "owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	var calls atomic.Int32
	_, account := desktopv1connect.NewDesktopAccountServiceHandler(desktopCLIAccount{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != desktopv1connect.DesktopAccountServiceGetSavedFlowProcedure {
			t.Error("account operation used local authority namespace")
			http.Error(w, "wrong namespace", http.StatusForbidden)
			return
		}
		account.ServeHTTP(w, r)
	})}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); <-done })
	request := filepath.Join(dir, "request.json")
	require.NoError(t, os.WriteFile(request, []byte(`{"id":"saved","version":2}`), 0o600))
	token := filepath.Join(dir, "access-token")
	require.NoError(t, os.WriteFile(token, []byte("fixture-token\n"), 0o600))
	result, err := desktopCallAuthorized(context.Background(), socket, "get-saved-flow", request, "", token)
	require.NoError(t, err)
	require.EqualValues(t, 2, result.(*desktopv1.SavedDesktopFlow).Version)
	require.NoError(t, os.WriteFile(token, []byte("invalid-token"), 0o600))
	_, err = desktopCallAuthorized(context.Background(), socket, "get-saved-flow", request, "", token)
	require.Equal(t, connectrpc.CodePermissionDenied, connectrpc.CodeOf(err))
	require.NotContains(t, err.Error(), "private-fixture-token")
	require.EqualValues(t, 2, calls.Load(), "denial must not retry through local authority")
	require.NoError(t, os.Chmod(token, 0o644))
	_, err = desktopCallAuthorized(context.Background(), socket, "get-saved-flow", request, "", token)
	require.ErrorContains(t, err, "private regular file")
	require.NoError(t, os.Chmod(token, 0o600))
	link := filepath.Join(dir, "linked-token")
	require.NoError(t, os.Symlink(token, link))
	_, err = desktopCallAuthorized(context.Background(), socket, "get-saved-flow", request, "", link)
	require.Error(t, err)
	require.EqualValues(t, 2, calls.Load(), "invalid token files must fail before transport")
}

type desktopCLIObserver struct {
	desktopv1connect.UnimplementedDesktopOwnerServiceHandler
}

func (desktopCLIObserver) Observe(context.Context, *connectrpc.Request[desktopv1.OwnerObserveRequest]) (*connectrpc.Response[desktopv1.ObserveResponse], error) {
	var data bytes.Buffer
	_ = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	return connectrpc.NewResponse(&desktopv1.ObserveResponse{Png: data.Bytes(), Width: 4, Height: 3, DisplayId: "display", GeometryRevision: "geometry"}), nil
}

func TestDesktopCLIUsesUnixOwnerAndPrivateExplicitImageOutput(t *testing.T) {
	dir := shortSocketDir(t)
	socket := filepath.Join(dir, "owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	_, handler := desktopv1connect.NewDesktopOwnerServiceHandler(desktopCLIObserver{})
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); <-done })
	request := filepath.Join(dir, "request.json")
	require.NoError(t, os.WriteFile(request, []byte(`{}`), 0o600))
	output := filepath.Join(dir, "capture.png")
	result, err := desktopCall(context.Background(), socket, "observe", request, output)
	require.NoError(t, err)
	observation := result.(*desktopv1.ObserveResponse)
	require.Empty(t, observation.Png, "pixels must not be emitted into CLI JSON/logs")
	require.EqualValues(t, 4, observation.Width)
	info, err := os.Stat(output)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	before, err := os.ReadFile(output)
	require.NoError(t, err)
	_, err = desktopCall(context.Background(), socket, "observe", request, output)
	require.Error(t, err)
	after, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Equal(t, before, after, "existing output must not be overwritten")
	require.NoError(t, os.WriteFile(request, []byte(`{"helper_token":"forged"}`), 0o600))
	_, err = desktopCall(context.Background(), socket, "open", request, "")
	require.ErrorContains(t, err, "unknown field")
	group := DesktopGroup()
	require.False(t, group.NeedsAPI)
	for _, command := range group.Subcommands {
		require.False(t, command.NeedsAPI, "local owner must not require public API discovery")
	}
}

func (desktopCLIObserver) Applications(_ context.Context, r *connectrpc.Request[desktopv1.OwnerApplicationsRequest]) (*connectrpc.Response[desktopv1.ApplicationsResponse], error) {
	if r.Msg.Session.GetSessionId() != "lease" {
		return nil, fmt.Errorf("wrong session")
	}
	return connectrpc.NewResponse(&desktopv1.ApplicationsResponse{Revision: "catalog", Applications: []*desktopv1.Application{{ApplicationId: "app", Name: "Editor", ProcessId: 42}}}), nil
}

func (desktopCLIObserver) AppData(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataRequest]) (*connectrpc.Response[desktopv1.AppDataResponse], error) {
	if r.Msg.Session.GetSessionId() != "lease" || r.Msg.ApplicationId != "app" || r.Msg.ApplicationRevision != "catalog" || r.Msg.Path != "databases" || r.Msg.Limit != 10 {
		return nil, fmt.Errorf("wrong app-data request")
	}
	return connectrpc.NewResponse(&desktopv1.AppDataResponse{Entries: []*desktopv1.AppDataEntry{{Name: "app.db", Path: "/home/owner/.config/app/databases/app.db", SizeBytes: 64, Sqlite: true}}}), nil
}

func (desktopCLIObserver) AppDataRead(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataReadRequest]) (*connectrpc.Response[desktopv1.AppDataReadResponse], error) {
	if r.Msg.Session.GetSessionId() != "lease" || r.Msg.ApplicationId != "app" || r.Msg.ApplicationRevision != "catalog" || r.Msg.Path != "databases/app.db" || r.Msg.MaxBytes != 32 {
		return nil, fmt.Errorf("wrong app-data-read request")
	}
	return connectrpc.NewResponse(&desktopv1.AppDataReadResponse{Data: []byte("hello"), Path: "/home/owner/.config/app/databases/app.db", SizeBytes: 5}), nil
}

func (desktopCLIObserver) AppDataQuery(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataQueryRequest]) (*connectrpc.Response[desktopv1.AppDataQueryResponse], error) {
	if r.Msg.Session.GetSessionId() != "lease" || r.Msg.ApplicationId != "app" || r.Msg.ApplicationRevision != "catalog" || r.Msg.Path != "databases/app.db" || r.Msg.Query != "SELECT name FROM items" || r.Msg.MaxRows != 5 || r.Msg.MaxBytes != 1024 {
		return nil, fmt.Errorf("wrong app-data-query request")
	}
	return connectrpc.NewResponse(&desktopv1.AppDataQueryResponse{Path: "/home/owner/.config/app/databases/app.db", Columns: []string{"name"}, Rows: []*desktopv1.AppDataQueryRow{{Values: []*structpb.Value{structpb.NewStringValue("alpha")}}}}), nil
}

func desktopCLIWriteResponse() *desktopv1.AppDataWriteResponse {
	return &desktopv1.AppDataWriteResponse{
		Path: "/home/owner/.config/app/databases/app.db", BackupPath: "/home/owner/.config/app/databases/app.db.dc-backup-test",
		RowsAffected: 1, BytesWritten: 4096, SnapshotBytes: 4096, Verified: true,
		Receipt: &desktopv1.Receipt{CommandId: "cmd", Digest: "digest", Outcome: "applied"},
	}
}

func validDesktopCLIWrite(r *desktopv1.OwnerAppDataWriteRequest) bool {
	return r.Session.GetSessionId() == "lease" && r.ApplicationId == "app" && r.ApplicationRevision == "catalog" && r.Path == "databases/app.db" && r.Confirmed && r.Statement == "UPDATE items SET name = 'written' WHERE id = 1" && r.ExpectedChanges != nil && *r.ExpectedChanges == 1
}

func sendDesktopCLIWriteStream(stream *connectrpc.ServerStream[desktopv1.AppDataWriteEvent]) error {
	if err := stream.Send(&desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Progress{Progress: &desktopv1.AppDataWriteProgress{Stage: "starting"}}}); err != nil {
		return err
	}
	if err := stream.Send(&desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Progress{Progress: &desktopv1.AppDataWriteProgress{Stage: "snapshot", BytesDone: 4, BytesTotal: 8, ChunksDone: 1}}}); err != nil {
		return err
	}
	return stream.Send(&desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Result{Result: desktopCLIWriteResponse()}})
}

func (desktopCLIObserver) AppDataWrite(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataWriteRequest]) (*connectrpc.Response[desktopv1.AppDataWriteResponse], error) {
	if !validDesktopCLIWrite(r.Msg) {
		return nil, fmt.Errorf("wrong app-data-write request")
	}
	return connectrpc.NewResponse(desktopCLIWriteResponse()), nil
}

func (desktopCLIObserver) AppDataWriteStream(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataWriteRequest], stream *connectrpc.ServerStream[desktopv1.AppDataWriteEvent]) error {
	if !validDesktopCLIWrite(r.Msg) {
		return connectrpc.NewError(connectrpc.CodeInvalidArgument, fmt.Errorf("wrong app-data-write request"))
	}
	return sendDesktopCLIWriteStream(stream)
}

func (desktopCLIObserver) AppDataExport(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataExportRequest]) (*connectrpc.Response[desktopv1.AppDataExportResponse], error) {
	if r.Msg.Session.GetSessionId() != "lease" || r.Msg.ApplicationId != "app" || r.Msg.ApplicationRevision != "catalog" || r.Msg.Path != "files/large.bin" || r.Msg.Offset != 34359738368 || r.Msg.MaxBytes != 2048 {
		return nil, fmt.Errorf("wrong app-data-export request")
	}
	return connectrpc.NewResponse(&desktopv1.AppDataExportResponse{
		Path: "/home/owner/.config/app/files/large.bin", Offset: 34359738368, NextOffset: 34359740416, SizeBytes: 34359740416,
		Data: []byte("tail"), Eof: true, Sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
	}), nil
}

func (desktopCLIObserver) Resolve(_ context.Context, r *connectrpc.Request[desktopv1.OwnerResolveRequest]) (*connectrpc.Response[desktopv1.ResolveResponse], error) {
	selector := r.Msg.Selector
	if r.Msg.Session.GetSessionId() != "lease" || selector.GetObservationRevision() != "observed" || selector.GetWindowId() != "window" || selector.GetName() != "Entry" || !selector.GetEditableOnly() {
		return nil, fmt.Errorf("changed selector")
	}
	return connectrpc.NewResponse(&desktopv1.ResolveResponse{Disposition: desktopv1.ResolveResponse_DISPOSITION_AMBIGUOUS, ObservationRevision: "observed", ElementIds: []string{"first", "second"}}), nil
}

func TestDesktopCLIStreamsAppDataWriteProgressAndPreservesAuthority(t *testing.T) {
	for _, account := range []bool{false, true} {
		t.Run(fmt.Sprint(account), func(t *testing.T) {
			dir := shortSocketDir(t)
			socket := filepath.Join(dir, "owner.sock")
			listener, err := net.Listen("unix", socket)
			require.NoError(t, err)
			path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(desktopCLIObserver{})
			if account {
				path, handler = desktopv1connect.NewDesktopAccountServiceHandler(desktopCLIAccount{})
			}
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, path+"AppDataWriteStream", r.URL.Path)
				if account {
					require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				} else {
					require.Empty(t, r.Header.Get("Authorization"))
				}
				handler.ServeHTTP(w, r)
			})}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() { server.Close(); <-done })
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases/app.db","statement":"UPDATE items SET name = 'written' WHERE id = 1","expected_changes":1,"confirmed":true}`), 0o600))
			token := ""
			if account {
				token = filepath.Join(dir, "token")
				require.NoError(t, os.WriteFile(token, []byte("fixture-token"), 0o600))
			}
			var out bytes.Buffer
			require.NoError(t, desktopStreamAppDataWrite(context.Background(), socket, request, token, &out))
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			require.Len(t, lines, 3)
			var events []map[string]any
			for _, line := range lines {
				var event map[string]any
				require.NoError(t, json.Unmarshal([]byte(line), &event))
				events = append(events, event)
			}
			require.Equal(t, "progress", events[0]["event"])
			require.Equal(t, "starting", events[0]["stage"])
			require.Equal(t, "progress", events[1]["event"])
			require.Equal(t, "snapshot", events[1]["stage"])
			require.Equal(t, float64(4), events[1]["bytes_done"])
			require.Equal(t, float64(1), events[1]["chunks_done"])
			require.Equal(t, "result", events[2]["event"])
			response := events[2]["response"].(map[string]any)
			require.Equal(t, "1", response["rows_affected"])
			require.Equal(t, true, response["verified"])
			require.Equal(t, "applied", response["receipt"].(map[string]any)["outcome"])
		})
	}
}

type desktopCLIStreamErrorObserver struct {
	desktopv1connect.UnimplementedDesktopOwnerServiceHandler
}

func (desktopCLIStreamErrorObserver) AppDataWriteStream(_ context.Context, _ *connectrpc.Request[desktopv1.OwnerAppDataWriteRequest], stream *connectrpc.ServerStream[desktopv1.AppDataWriteEvent]) error {
	if err := stream.Send(&desktopv1.AppDataWriteEvent{Payload: &desktopv1.AppDataWriteEvent_Progress{Progress: &desktopv1.AppDataWriteProgress{Stage: "snapshot", BytesDone: 1, BytesTotal: 2, ChunksDone: 1}}}); err != nil {
		return err
	}
	return connectrpc.NewError(connectrpc.CodeFailedPrecondition, fmt.Errorf("desktop app-data write was not verified; backup path /tmp/backup; inspect before retrying"))
}

func TestDesktopCLIStreamsTerminalWriteErrorAfterProgress(t *testing.T) {
	dir := shortSocketDir(t)
	socket := filepath.Join(dir, "owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	_, handler := desktopv1connect.NewDesktopOwnerServiceHandler(desktopCLIStreamErrorObserver{})
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); <-done })
	request := filepath.Join(dir, "request.json")
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases/app.db","statement":"DELETE FROM items","confirmed":true}`), 0o600))
	var out bytes.Buffer
	err = desktopStreamAppDataWrite(context.Background(), socket, request, "", &out)
	require.Equal(t, connectrpc.CodeFailedPrecondition, connectrpc.CodeOf(err))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	var progress, failure map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &progress))
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &failure))
	require.Equal(t, "progress", progress["event"])
	require.Equal(t, "error", failure["event"])
	require.Equal(t, "failed_precondition", failure["code"])
	require.Contains(t, failure["message"], "not verified")
}

func TestDesktopCLIDiscoveryAndResolutionPreserveReferencesAndAmbiguity(t *testing.T) {
	dir := shortSocketDir(t)
	socket := filepath.Join(dir, "owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	_, handler := desktopv1connect.NewDesktopOwnerServiceHandler(desktopCLIObserver{})
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); <-done })
	request := filepath.Join(dir, "request.json")
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"}}`), 0o600))
	catalog, err := desktopCall(context.Background(), socket, "applications", request, "")
	require.NoError(t, err)
	require.Equal(t, "app", catalog.(*desktopv1.ApplicationsResponse).Applications[0].ApplicationId)
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases","limit":10}`), 0o600))
	appData, err := desktopCall(context.Background(), socket, "app-data", request, "")
	require.NoError(t, err)
	require.True(t, appData.(*desktopv1.AppDataResponse).Entries[0].Sqlite)
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases/app.db","max_bytes":32}`), 0o600))
	read, err := desktopCall(context.Background(), socket, "app-data-read", request, "")
	require.NoError(t, err)
	require.Equal(t, []byte("hello"), read.(*desktopv1.AppDataReadResponse).Data)
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases/app.db","query":"SELECT name FROM items","max_rows":5,"max_bytes":1024}`), 0o600))
	query, err := desktopCall(context.Background(), socket, "app-data-query", request, "")
	require.NoError(t, err)
	require.Equal(t, "alpha", query.(*desktopv1.AppDataQueryResponse).Rows[0].Values[0].GetStringValue())
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"databases/app.db","statement":"UPDATE items SET name = 'written' WHERE id = 1","expected_changes":1,"confirmed":true}`), 0o600))
	write, err := desktopCall(context.Background(), socket, "app-data-write", request, "")
	require.NoError(t, err)
	writeReply := write.(*desktopv1.AppDataWriteResponse)
	require.True(t, writeReply.Verified)
	require.Equal(t, int64(1), writeReply.RowsAffected)
	require.Contains(t, writeReply.BackupPath, ".dc-backup-")
	require.Equal(t, "applied", writeReply.Receipt.Outcome)
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"application_id":"app","application_revision":"catalog","path":"files/large.bin","offset":34359738368,"max_bytes":2048}`), 0o600))
	exported, err := desktopCall(context.Background(), socket, "app-data-export", request, "")
	require.NoError(t, err)
	exportReply := exported.(*desktopv1.AppDataExportResponse)
	require.Equal(t, uint64(34359738368), exportReply.Offset)
	require.Equal(t, []byte("tail"), exportReply.Data)
	require.True(t, exportReply.Eof)
	require.Len(t, exportReply.Sha256, 64)
	require.NoError(t, os.WriteFile(request, []byte(`{"session":{"session_id":"lease"},"selector":{"observation_revision":"observed","window_id":"window","name":"Entry","editable_only":true}}`), 0o600))
	result, err := desktopCall(context.Background(), socket, "resolve", request, "")
	require.NoError(t, err)
	resolved := result.(*desktopv1.ResolveResponse)
	require.Equal(t, desktopv1.ResolveResponse_DISPOSITION_AMBIGUOUS, resolved.Disposition)
	require.Equal(t, []string{"first", "second"}, resolved.ElementIds)
}

func (desktopCLIObserver) PromoteFlow(_ context.Context, r *connectrpc.Request[desktopv1.OwnerPromoteFlowRequest]) (*connectrpc.Response[desktopv1.SavedDesktopFlow], error) {
	if r.Msg.Id != "saved" || r.Msg.ContextKey != "editor:v1" || r.Msg.Session.GetSessionId() != "lease" || r.Msg.SourceRunId != "source" || r.Msg.ExpectedVersion != 1 {
		return nil, fmt.Errorf("saved revision binding changed")
	}
	return connectrpc.NewResponse(&desktopv1.SavedDesktopFlow{Id: r.Msg.Id, Version: 2, ContextKey: r.Msg.ContextKey}), nil
}

func (desktopCLIObserver) GetSavedFlow(_ context.Context, r *connectrpc.Request[desktopv1.OwnerGetSavedFlowRequest]) (*connectrpc.Response[desktopv1.SavedDesktopFlow], error) {
	if r.Msg.Id != "saved" || r.Msg.ContextKey != "editor:v1" || r.Msg.Session.GetSessionId() != "lease" || r.Msg.Version != 2 {
		return nil, fmt.Errorf("saved revision binding changed")
	}
	return connectrpc.NewResponse(&desktopv1.SavedDesktopFlow{Id: r.Msg.Id, Version: 2, ContextKey: r.Msg.ContextKey}), nil
}

func (desktopCLIObserver) RunSavedFlow(_ context.Context, r *connectrpc.Request[desktopv1.OwnerRunSavedFlowRequest]) (*connectrpc.Response[desktopv1.FlowRecord], error) {
	if r.Msg.Id != "saved" || r.Msg.ContextKey != "editor:v1" || r.Msg.Session.GetSessionId() != "lease" || r.Msg.Version != 2 {
		return nil, fmt.Errorf("saved revision binding changed")
	}
	return connectrpc.NewResponse(&desktopv1.FlowRecord{RunId: r.Msg.RunId, Disposition: "claimed"}), nil
}

func TestDesktopCLISavedRevisionRequests(t *testing.T) {
	dir := shortSocketDir(t)
	socket := filepath.Join(dir, "owner.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	_, handler := desktopv1connect.NewDesktopOwnerServiceHandler(desktopCLIObserver{})
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); <-done })
	for _, operation := range []string{"promote-flow", "get-saved-flow", "run-saved-flow"} {
		t.Run(operation, func(t *testing.T) {
			body := `{"session":{"session_id":"lease"},"id":"saved","context_key":"editor:v1",`
			switch operation {
			case "promote-flow":
				body += `"source_run_id":"source","expected_version":1}`
			case "get-saved-flow":
				body += `"version":2}`
			case "run-saved-flow":
				body += `"version":2,"run_id":"exact-run"}`
			}
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(body), 0o600))
			result, err := desktopCall(context.Background(), socket, operation, request, "")
			require.NoError(t, err)
			if run, ok := result.(*desktopv1.FlowRecord); ok {
				require.Equal(t, "exact-run", run.RunId)
				require.Equal(t, "claimed", run.Disposition)
			} else {
				require.EqualValues(t, 2, result.(*desktopv1.SavedDesktopFlow).Version)
			}
		})
	}
}

type desktopCLIAccount struct {
	desktopv1connect.UnimplementedDesktopAccountServiceHandler
}

func (desktopCLIAccount) GetSavedFlow(_ context.Context, r *connectrpc.Request[desktopv1.OwnerGetSavedFlowRequest]) (*connectrpc.Response[desktopv1.SavedDesktopFlow], error) {
	if r.Header().Get("Authorization") != "Bearer fixture-token" {
		return nil, connectrpc.NewError(connectrpc.CodePermissionDenied, fmt.Errorf("private-fixture-token"))
	}
	return connectrpc.NewResponse(&desktopv1.SavedDesktopFlow{Id: r.Msg.Id, Version: r.Msg.Version}), nil
}

func (desktopCLIAccount) AppDataWriteStream(_ context.Context, r *connectrpc.Request[desktopv1.OwnerAppDataWriteRequest], stream *connectrpc.ServerStream[desktopv1.AppDataWriteEvent]) error {
	if r.Header().Get("Authorization") != "Bearer fixture-token" {
		return connectrpc.NewError(connectrpc.CodePermissionDenied, fmt.Errorf("private-fixture-token"))
	}
	if !validDesktopCLIWrite(r.Msg) {
		return connectrpc.NewError(connectrpc.CodeInvalidArgument, fmt.Errorf("wrong app-data-write request"))
	}
	return sendDesktopCLIWriteStream(stream)
}

type cleanupCLIHandler struct {
	desktopv1connect.UnimplementedDesktopOwnerServiceHandler
}

func (cleanupCLIHandler) ReadCleanup(_ context.Context, r *connectrpc.Request[desktopv1.OwnerStopRequest]) (*connectrpc.Response[desktopv1.OwnerCleanupResponse], error) {
	if r.Msg.Session.SessionId == "missing" {
		return nil, connectrpc.NewError(connectrpc.CodeNotFound, fmt.Errorf("no cleanup evidence"))
	}
	return connectrpc.NewResponse(&desktopv1.OwnerCleanupResponse{Session: r.Msg.Session, Released: false}), nil
}

func TestDesktopCLIReadCleanupPreservesUnknownAndSelectedAuthority(t *testing.T) {
	for _, account := range []bool{false, true} {
		t.Run(fmt.Sprint(account), func(t *testing.T) {
			dir := shortSocketDir(t)
			socket := filepath.Join(dir, "owner.sock")
			listener, err := net.Listen("unix", socket)
			require.NoError(t, err)
			path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(cleanupCLIHandler{})
			if account {
				path, handler = desktopv1connect.NewDesktopAccountServiceHandler(cleanupCLIHandler{})
			}
			var calls atomic.Int32
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, path+"ReadCleanup", r.URL.Path)
				if account {
					require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				} else {
					require.Empty(t, r.Header.Get("Authorization"))
				}
				handler.ServeHTTP(w, r)
			})}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() { server.Close(); <-done })
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(`{"session":{"sessionId":"exact-session"}}`), 0o600))
			token := ""
			if account {
				token = filepath.Join(dir, "token")
				require.NoError(t, os.WriteFile(token, []byte("fixture-token"), 0o600))
			}
			result, err := desktopCallAuthorized(context.Background(), socket, "read-cleanup", request, "", token)
			require.NoError(t, err)
			receipt := result.(*desktopv1.OwnerCleanupResponse)
			require.False(t, receipt.Released)
			require.Equal(t, "exact-session", receipt.Session.SessionId)
			require.NoError(t, os.WriteFile(request, []byte(`{"session":{"sessionId":"missing"}}`), 0o600))
			_, err = desktopCallAuthorized(context.Background(), socket, "read-cleanup", request, "", token)
			require.Equal(t, connectrpc.CodeNotFound, connectrpc.CodeOf(err))
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func (cleanupCLIHandler) ListAdmissions(_ context.Context, r *connectrpc.Request[desktopv1.OwnerListAdmissionsRequest]) (*connectrpc.Response[desktopv1.OwnerListAdmissionsResponse], error) {
	if r.Msg.PageToken == "missing" {
		return nil, connectrpc.NewError(connectrpc.CodeInvalidArgument, fmt.Errorf("invalid cursor"))
	}
	return connectrpc.NewResponse(&desktopv1.OwnerListAdmissionsResponse{NextPageToken: r.Msg.PageToken}), nil
}

func TestDesktopCLIListAdmissionsPreservesCursorAndSelectedAuthority(t *testing.T) {
	for _, account := range []bool{false, true} {
		t.Run(fmt.Sprint(account), func(t *testing.T) {
			dir := shortSocketDir(t)
			socket := filepath.Join(dir, "owner.sock")
			listener, err := net.Listen("unix", socket)
			require.NoError(t, err)
			path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(cleanupCLIHandler{})
			if account {
				path, handler = desktopv1connect.NewDesktopAccountServiceHandler(cleanupCLIHandler{})
			}
			var calls atomic.Int32
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, path+"ListAdmissions", r.URL.Path)
				if account {
					require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				} else {
					require.Empty(t, r.Header.Get("Authorization"))
				}
				handler.ServeHTTP(w, r)
			})}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() { server.Close(); <-done })
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(`{"page_token":"12","page_size":1}`), 0o600))
			token := ""
			if account {
				token = filepath.Join(dir, "token")
				require.NoError(t, os.WriteFile(token, []byte("fixture-token"), 0o600))
			}
			result, err := desktopCallAuthorized(context.Background(), socket, "list-admissions", request, "", token)
			require.NoError(t, err)
			page := result.(*desktopv1.OwnerListAdmissionsResponse)
			require.Equal(t, "12", page.NextPageToken)
			require.NoError(t, os.WriteFile(request, []byte(`{"page_token":"missing"}`), 0o600))
			_, err = desktopCallAuthorized(context.Background(), socket, "list-admissions", request, "", token)
			require.Equal(t, connectrpc.CodeInvalidArgument, connectrpc.CodeOf(err))
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func (cleanupCLIHandler) ReconcileOpen(_ context.Context, r *connectrpc.Request[desktopv1.OwnerOpenRequest]) (*connectrpc.Response[desktopv1.OwnerOpenDisposition], error) {
	if r.Msg.RequestId == "missing" {
		return nil, connectrpc.NewError(connectrpc.CodeInvalidArgument, fmt.Errorf("invalid request identity"))
	}
	return connectrpc.NewResponse(&desktopv1.OwnerOpenDisposition{RequestId: r.Msg.RequestId, State: "not_admitted"}), nil
}
func TestDesktopCLIReconcileOpenPreservesRequestAndSelectedAuthority(t *testing.T) {
	for _, account := range []bool{false, true} {
		t.Run(fmt.Sprint(account), func(t *testing.T) {
			dir := shortSocketDir(t)
			socket := filepath.Join(dir, "owner.sock")
			listener, err := net.Listen("unix", socket)
			require.NoError(t, err)
			path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(cleanupCLIHandler{})
			if account {
				path, handler = desktopv1connect.NewDesktopAccountServiceHandler(cleanupCLIHandler{})
			}
			var calls atomic.Int32
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, path+"ReconcileOpen", r.URL.Path)
				if account {
					require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				} else {
					require.Empty(t, r.Header.Get("Authorization"))
				}
				handler.ServeHTTP(w, r)
			})}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() { server.Close(); <-done })
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(`{"request_id":"exact-request"}`), 0o600))
			token := ""
			if account {
				token = filepath.Join(dir, "token")
				require.NoError(t, os.WriteFile(token, []byte("fixture-token"), 0o600))
			}
			result, err := desktopCallAuthorized(context.Background(), socket, "reconcile-open", request, "", token)
			require.NoError(t, err)
			page := result.(*desktopv1.OwnerOpenDisposition)
			require.Equal(t, "exact-request", page.RequestId)
			require.Equal(t, "not_admitted", page.State)
			require.NoError(t, os.WriteFile(request, []byte(`{"request_id":"missing"}`), 0o600))
			_, err = desktopCallAuthorized(context.Background(), socket, "reconcile-open", request, "", token)
			require.Equal(t, connectrpc.CodeInvalidArgument, connectrpc.CodeOf(err))
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func (cleanupCLIHandler) CaptureActivation(_ context.Context, r *connectrpc.Request[desktopv1.OwnerStopRequest]) (*connectrpc.Response[desktopv1.ActivationReference], error) {
	if r.Msg.Session.GetSessionId() != "exact-session" {
		return nil, connectrpc.NewError(connectrpc.CodePermissionDenied, fmt.Errorf("wrong session"))
	}
	return connectrpc.NewResponse(&desktopv1.ActivationReference{ContextId: "fixture-context", PointerX: -20}), nil
}
func (cleanupCLIHandler) ReadActivation(_ context.Context, r *connectrpc.Request[desktopv1.OwnerReadActivationRequest]) (*connectrpc.Response[desktopv1.ActivationReference], error) {
	if r.Msg.ContextId != "fixture-context" {
		return nil, connectrpc.NewError(connectrpc.CodeNotFound, fmt.Errorf("missing context"))
	}
	return connectrpc.NewResponse(&desktopv1.ActivationReference{ContextId: r.Msg.ContextId, PointerX: -20}), nil
}
func TestDesktopCLIActivationUsesExplicitAuthorityWithoutReplay(t *testing.T) {
	for _, account := range []bool{false, true} {
		t.Run(fmt.Sprint(account), func(t *testing.T) {
			dir := shortSocketDir(t)
			socket := filepath.Join(dir, "o.sock")
			listener, err := net.Listen("unix", socket)
			require.NoError(t, err)
			path, handler := desktopv1connect.NewDesktopOwnerServiceHandler(cleanupCLIHandler{})
			if account {
				path, handler = desktopv1connect.NewDesktopAccountServiceHandler(cleanupCLIHandler{})
			}
			var calls atomic.Int32
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.True(t, r.URL.Path == path+"CaptureActivation" || r.URL.Path == path+"ReadActivation")
				if account {
					require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				} else {
					require.Empty(t, r.Header.Get("Authorization"))
				}
				handler.ServeHTTP(w, r)
			})}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() { server.Close(); <-done })
			token := ""
			if account {
				token = filepath.Join(dir, "token")
				require.NoError(t, os.WriteFile(token, []byte("fixture-token"), 0600))
			}
			request := filepath.Join(dir, "request.json")
			require.NoError(t, os.WriteFile(request, []byte(`{"session":{"sessionId":"exact-session"}}`), 0600))
			captured, err := desktopCallAuthorized(context.Background(), socket, "capture-activation", request, "", token)
			require.NoError(t, err)
			require.EqualValues(t, -20, captured.(*desktopv1.ActivationReference).PointerX)
			require.NoError(t, os.WriteFile(request, []byte(`{"session":{"sessionId":"exact-session"},"contextId":"fixture-context"}`), 0600))
			read, err := desktopCallAuthorized(context.Background(), socket, "read-activation", request, "", token)
			require.NoError(t, err)
			require.Equal(t, "fixture-context", read.(*desktopv1.ActivationReference).ContextId)
			require.NoError(t, os.WriteFile(request, []byte(`{"contextId":"missing"}`), 0600))
			_, err = desktopCallAuthorized(context.Background(), socket, "read-activation", request, "", token)
			require.Equal(t, connectrpc.CodeNotFound, connectrpc.CodeOf(err))
			require.EqualValues(t, 3, calls.Load())
		})
	}
}
