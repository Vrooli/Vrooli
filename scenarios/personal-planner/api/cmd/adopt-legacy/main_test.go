package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/storage/storagetest"

	"personal-planner/internal/portability/legacyadoption"
	"personal-planner/internal/work"
	"personal-planner/internal/workspaceaccess"
)

func TestRunReportsReceiptDeliveryAndPreservesAdoptedWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name string
		sink func(io.Writer) io.Writer
		exit int
	}{
		{"receipt delivered", func(w io.Writer) io.Writer { return w }, 0},
		{"receipt write failed", func(io.Writer) io.Writer { return unavailableReceipt{} }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storagetest.IsolateStorage(t)
			t.Setenv(storage.EnvScenario, workspaceaccess.Resource)
			t.Setenv(storage.EnvVariant, "shadow")
			t.Setenv(storage.EnvStorageNamespace, workspaceaccess.Resource+"_shadow")
			path, err := workspaceaccess.LegacyDatabasePath()
			require.NoError(t, err)
			require.Equal(t, "personal-planner_shadow", filepath.Base(filepath.Dir(path)))
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))

			source, err := sql.Open("sqlite", path)
			require.NoError(t, err)
			t.Cleanup(func() { _ = source.Close() })
			_, err = source.ExecContext(t.Context(), work.Schema())
			require.NoError(t, err)
			_, err = source.ExecContext(t.Context(), `INSERT INTO work_items(id,title,created_at,updated_at)
				VALUES ('fixture','Synthetic work','2026-12-02T10:00:00Z','2026-12-02T10:00:00Z')`)
			require.NoError(t, err)
			require.NoError(t, source.Close())
			original, err := os.ReadFile(path)
			require.NoError(t, err)

			const subject = "disposable-owner"
			key := workspaceaccess.PartitionKey("bound", "", subject)
			var stdout, stderr bytes.Buffer
			exit := run(t.Context(), []string{"--owner-source", "bound", "--owner-subject", subject}, tc.sink(&stdout), &stderr)
			require.Equal(t, tc.exit, exit, stderr.String())
			if tc.exit == 0 {
				var receipt legacyadoption.Receipt
				require.NoError(t, json.Unmarshal(stdout.Bytes(), &receipt))
				require.Equal(t, key, receipt.WorkspaceKey)
				require.Empty(t, stderr.String())
			} else {
				require.Contains(t, stderr.String(), "workspace "+key+" was published, but receipt output failed")
				require.Contains(t, stderr.String(), "fixture output unavailable")
			}
			actual, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, original, actual)

			target := filepath.Join(workspaceaccess.WorkspaceDirectory(path), key+".db")
			require.FileExists(t, target)
			adopted, err := sql.Open("sqlite", target)
			require.NoError(t, err)
			t.Cleanup(func() { _ = adopted.Close() })
			var title string
			require.NoError(t, adopted.QueryRowContext(t.Context(), "SELECT title FROM work_items WHERE id='fixture'").Scan(&title))
			require.Equal(t, "Synthetic work", title)
		})
	}
}

type unavailableReceipt struct{}

func (unavailableReceipt) Write([]byte) (int, error) {
	return 0, errors.New("fixture output unavailable")
}
