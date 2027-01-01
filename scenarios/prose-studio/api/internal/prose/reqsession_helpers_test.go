package prose

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func readFileRelative(root, rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(root, rel))
}

func readDirRelative(root, rel string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func reqsessionMustSkill(t *testing.T, condition bool, message string) {
	t.Helper()
	require.True(t, condition, message)
}
