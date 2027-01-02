//go:build peer

package studio

import (
	"database/sql"
	"fmt"
	"github.com/gorilla/mux"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	core "asset-studio/internal/studio"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	connect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
	_ "modernc.org/sqlite"
)

// Only the Content Desk peer test starts this disposable, loopback-only owner.
func TestPrivateMediaPeer(t *testing.T) {
	if os.Getenv("CONTENT_DESK_PRIVATE_FIXTURE") != "yes" {
		t.Skip("requires Content Desk peer test")
	}
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "media.db"))
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(core.Schema())
	require.NoError(t, err)
	h := NewConnectHandlerWithStore(core.New(), core.NewSQLiteStore(db), blobstore.NewFilesystemBlobStore(root))
	path, handler := connect.NewStudioServiceHandler(h)
	router := mux.NewRouter()
	router.PathPrefix(path).Handler(handler)
	router.HandleFunc("/api/v1/assets/{id}/content", h.AssetContent).Methods("GET", "HEAD")
	server := httptest.NewServer(router)
	defer server.Close()
	fmt.Println(server.URL)
	_, err = io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
}
