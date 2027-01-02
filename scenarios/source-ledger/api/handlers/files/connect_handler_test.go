package files

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	filesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files"
	_ "modernc.org/sqlite"
	"source-ledger/internal/files"
)

func TestCheckCitationsConfirmsWholeSetOrNothing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "README.md")
	require.NoError(t, os.WriteFile(path, []byte("zircon choice"), 0600))
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	svc, err := files.NewService(t.Context(), db, map[string]string{files.DefaultCorpus: root}, nil, nil)
	require.NoError(t, err)
	h := NewConnectHandler(svc)
	response, err := h.Search(t.Context(), connect.NewRequest(&filesv1.SearchRequest{Query: "zircon"}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Hits, 1)
	hit := response.Msg.Hits[0]
	current := &filesv1.FileCitation{Path: hit.Path, Revision: hit.Revision}
	check := func(want bool, citations ...*filesv1.FileCitation) {
		t.Helper()
		result, err := h.CheckCitations(t.Context(), connect.NewRequest(&filesv1.CheckCitationsRequest{Citations: citations}))
		require.NoError(t, err)
		require.Equal(t, want, result.Msg.Current)
	}
	check(false)
	check(false, make([]*filesv1.FileCitation, 257)...)
	check(true, current, current)
	check(false, current, &filesv1.FileCitation{Path: hit.Path, Revision: "other"})
	check(false, current, &filesv1.FileCitation{Path: "absent.md", Revision: hit.Revision})
	require.NoError(t, os.Remove(path))
	check(false, current)
}
