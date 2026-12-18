package scenarioruntime

import (
	"testing"

	"github.com/vrooli/api-core/storage"
)

func buildStorageTestDSN(t *testing.T, path string) string {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatal(err)
	}
	return dsn
}
