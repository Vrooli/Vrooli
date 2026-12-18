package sources

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	sourcesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/signal-inbox/v1/sources"
	sourcesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/signal-inbox/v1/sources/sources_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type sourceServiceFake struct {
	listRequest   *sourcesv1.ListAdaptersRequest
	enableRequest *sourcesv1.SetAdapterEnabledRequest
	importCalls   int
}

func (f *sourceServiceFake) ListAdapters(_ context.Context, req *connect.Request[sourcesv1.ListAdaptersRequest]) (*connect.Response[sourcesv1.ListAdaptersResponse], error) {
	f.listRequest = req.Msg
	return connect.NewResponse(&sourcesv1.ListAdaptersResponse{Adapters: []*sourcesv1.AdapterState{{AdapterId: "chrome-bookmarks", RiskTier: 0, Enabled: true}}}), nil
}

func (f *sourceServiceFake) SetAdapterEnabled(_ context.Context, req *connect.Request[sourcesv1.SetAdapterEnabledRequest]) (*connect.Response[sourcesv1.SetAdapterEnabledResponse], error) {
	f.enableRequest = req.Msg
	return connect.NewResponse(&sourcesv1.SetAdapterEnabledResponse{Adapter: &sourcesv1.AdapterState{AdapterId: req.Msg.GetAdapterId(), Enabled: req.Msg.GetEnabled()}}), nil
}

func (f *sourceServiceFake) ImportArchive(context.Context, *connect.Request[sourcesv1.ImportArchiveRequest]) (*connect.Response[sourcesv1.ImportArchiveResponse], error) {
	f.importCalls++
	return nil, connect.NewError(connect.CodeInternal, io.ErrUnexpectedEOF)
}

func TestSourceCommandsUseConnectAndBoundedMultipartUpload(t *testing.T) {
	var gotAdapterID, gotFilename string
	var gotContent []byte
	mux := http.NewServeMux()
	service := &sourceServiceFake{}
	connectPath, connectHandler := sourcesconnect.NewSourcesServiceHandler(service)
	mux.Handle(connectPath, connectHandler)
	mux.HandleFunc("/api/v1/sources/archive", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("upload method = %q, want POST", r.Method)
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Errorf("parse multipart upload: %v", err)
			http.Error(w, "multipart upload required", http.StatusBadRequest)
			return
		}
		for {
			part, nextErr := reader.NextPart()
			if nextErr == io.EOF {
				break
			}
			if nextErr != nil {
				t.Errorf("read multipart part: %v", nextErr)
				http.Error(w, "invalid multipart upload", http.StatusBadRequest)
				return
			}
			data, readErr := io.ReadAll(part)
			if readErr != nil {
				t.Errorf("read multipart field %q: %v", part.FormName(), readErr)
				http.Error(w, "invalid multipart field", http.StatusBadRequest)
				return
			}
			switch part.FormName() {
			case "adapter_id":
				gotAdapterID = string(data)
			case "file":
				gotFilename = part.FileName()
				gotContent = data
			default:
				t.Errorf("unexpected multipart field %q", part.FormName())
				http.Error(w, "unexpected multipart field", http.StatusBadRequest)
				return
			}
			if closeErr := part.Close(); closeErr != nil {
				t.Errorf("close multipart field %q: %v", part.FormName(), closeErr)
				http.Error(w, "invalid multipart field", http.StatusBadRequest)
				return
			}
		}
		body, marshalErr := protojson.Marshal(&sourcesv1.ImportArchiveResponse{Result: &sourcesv1.ImportResult{RunId: "run-17", AdapterId: gotAdapterID, Created: 3, Duplicated: 2, Failed: 1}})
		if marshalErr != nil {
			t.Errorf("marshal upload response: %v", marshalErr)
			http.Error(w, "response error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
	})
	core := cliapptest.NewTestApp(t, mux)
	h := newHandlers(core)

	listResponse, err := h.listCall(cliapptest.NewTestRunContext(cliapp.TestRunContextOptions{Core: core}))
	require.NoError(t, err)
	require.NotNil(t, service.listRequest)
	listReport := h.listReport(nil, listResponse)
	require.Equal(t, []string{"Found 1 adapter(s)."}, listReport.Summary)
	require.Equal(t, []string{"chrome-bookmarks tier=0 enabled=true disabled_reason=\"\""}, listReport.Results)

	enableCtx := cliapptest.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema:      cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "adapter-id"}}, Flags: []cliapp.Flag{{Name: "enabled"}}},
		Positionals: map[string]string{"adapter-id": "chrome-bookmarks"},
		Flags:       map[string]string{"enabled": "true"},
		Core:        core,
	})
	enableResponse, err := h.enableCall(enableCtx)
	require.NoError(t, err)
	require.Equal(t, "chrome-bookmarks", service.enableRequest.GetAdapterId())
	require.True(t, service.enableRequest.GetEnabled())
	require.Equal(t, "Adapter chrome-bookmarks enabled=true", h.enableReport(enableCtx, enableResponse).Result[0])

	path := filepath.Join(t.TempDir(), "operator archive.zip")
	content := bytes.Repeat([]byte("archive-data-"), (5<<20)/len("archive-data-"))
	require.Greater(t, len(content), 4<<20, "exercise a payload above Connect's normal message budget")
	require.NoError(t, os.WriteFile(path, content, 0o600))
	importCtx := cliapptest.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "adapter-id"}, {Name: "file"}}},
		Flags:  map[string]string{"adapter-id": "chrome-bookmarks", "file": path},
		Core:   core,
	})
	importResponse, err := h.importCall(importCtx)
	require.NoError(t, err)
	require.Equal(t, "chrome-bookmarks", gotAdapterID)
	require.Equal(t, "operator archive.zip", gotFilename)
	require.Equal(t, content, gotContent)
	require.Equal(t, 0, service.importCalls, "archive import must use the bounded multipart route")
	require.Equal(t, uint32(3), importResponse.GetResult().GetCreated())
	require.Equal(t, "Import created=3 duplicated=2 failed=1", h.importReport(importCtx, importResponse).Result[0])
}

func TestImportCallRejectsMissingFileBeforeRequest(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "signal-inbox-test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	h := newHandlers(core)
	ctx := cliapptest.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "adapter-id"}, {Name: "file"}}},
		Flags:  map[string]string{"adapter-id": "chrome-bookmarks", "file": filepath.Join(t.TempDir(), "missing.zip")},
		Core:   core,
	})
	_, err = h.importCall(ctx)
	require.ErrorContains(t, err, "open import file")
}

func TestRegisterDeclaresImportAsMultipartException(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	require.NoError(t, err)
	group, err := Register(&cliapp.ScenarioApp{}, manifest)
	require.NoError(t, err)
	var importCommand *cliapp.Command
	for i := range group.Subcommands {
		if group.Subcommands[i].Name == "import" {
			importCommand = &group.Subcommands[i]
			break
		}
	}
	require.NotNil(t, importCommand)
	require.Equal(t, cliapp.ExceptionUpload, importCommand.Architecture.Exception)
	require.Contains(t, importCommand.Architecture.ExceptionReason, "512 MB multipart endpoint")
	require.Len(t, importCommand.Args.Flags, 2)
}
