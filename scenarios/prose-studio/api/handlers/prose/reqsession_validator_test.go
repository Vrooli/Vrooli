package prose

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
	_ "modernc.org/sqlite"
	internal "prose-studio/internal/prose"
)

func TestValidateDeclarationsRPC(t *testing.T) {
	t.Run("exposes standalone declaration validation over Connect-RPC [REQ:PS-P0-027]", func(t *testing.T) {
		db, err := sql.Open("sqlite", "file:validator-"+uuid.NewString()+"?mode=memory&cache=shared")
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		require.NoError(t, internal.EnsureSchema(db))
		service := internal.NewWithGateway(db, nil)
		root := t.TempDir()
		dir := filepath.Join(root, ".vrooli", "prose-studio")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		valid := `{"schema_version":"1","kind":"style","key":"consumer-a/style","created_by":"consumer-a","record":{"directives":["plain"]}}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "style.json"), []byte(valid), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644))

		router := mux.NewRouter()
		Module(service).Mount(router)
		server := httptest.NewServer(router)
		defer server.Close()
		client := connectv1.NewProseStudioServiceClient(server.Client(), server.URL)
		response, err := client.ValidateDeclarations(context.Background(), connect.NewRequest(&v1.ValidateDeclarationsRequest{Root: root}))
		require.NoError(t, err)
		statuses := map[string]string{}
		for _, declaration := range response.Msg.GetDeclarations() {
			statuses[filepath.Base(declaration.GetPath())] = declaration.GetStatus()
		}
		require.Equal(t, "registered", statuses["style.json"])
		require.Equal(t, "invalid", statuses["broken.json"])
	})
}
