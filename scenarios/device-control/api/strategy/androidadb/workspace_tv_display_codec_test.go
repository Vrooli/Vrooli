package androidadb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAndroidTVPowerProbeUsesGeneratedCodec(t *testing.T) {
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(".", entry.Name()))
		require.NoError(t, err)
		require.NotContains(t, string(data), "protowire", entry.Name()+" must use the generated wire codec")
	}
	data, err := os.ReadFile("workspace_tv_display.go")
	require.NoError(t, err)
	require.Contains(t, string(data), "device-control/v1/wire")
}
