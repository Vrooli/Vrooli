package bootstrap

import (
	"audio-tools/internal/server"
	"path/filepath"
	"testing"
)

func BuildWithTestLedger(t *testing.T) (*server.Server, *Deps, func() error, error) {
	t.Helper()
	hosted, err := loadHostedSpeech()
	if err != nil {
		t.Fatal(err)
	}
	return buildWithLedger(t.Context(), hosted, filepath.Join(t.TempDir(), "capacity.db"))
}
