package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCorpusClientReplaysChunkIdentities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "essays.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("{\"text\":\"apple\"}\n", 1001)), 0600))
	var keys, paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health") {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		paths = append(paths, r.URL.Path)
		if r.Header.Get("If-Match") != "4" {
			http.Error(w, "missing revision", 400)
			return
		}
		if strings.Contains(r.URL.Path, "chunks") {
			var in struct{ Rows []json.RawMessage }
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Rows) == 0 || len(in.Rows) > 500 {
				http.Error(w, "invalid chunk", 400)
				return
			}
		}
		fmt.Fprint(w, `{"id":"batch"}`)
	}))
	defer server.Close()
	for range 2 {
		app, e := NewApp()
		require.NoError(t, e)
		require.NoError(t, app.Run([]string{"--api-base", server.URL, "corpus", "import", "set", "--jsonl", path, "--if-revision", "4", "--idempotency-key", "batch1", "--dry-run", "--json"}))
	}
	require.Len(t, keys, 10)
	require.Equal(t, keys[:5], keys[5:])
	require.True(t, strings.HasSuffix(paths[1], "/models/corpora/set/imports/batch/chunks/0"))
	require.True(t, strings.HasSuffix(paths[4], "/models/corpora/set/imports/batch/preview"))
}
