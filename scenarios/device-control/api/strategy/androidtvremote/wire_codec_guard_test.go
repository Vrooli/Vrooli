package androidtvremote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Production Android TV Remote wire files must use generated protobuf messages
// rather than hand-written protowire field builders and scanners.
func TestAndroidTVRemoteWireUsesGeneratedCodec(t *testing.T) {
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	seen := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(".", entry.Name()))
		require.NoError(t, err)
		source := string(data)
		require.NotContains(t, source, "protowire", "%s must not hand-encode protobuf", entry.Name())
		seen++
	}
	require.Greater(t, seen, 0)
	wire, err := os.ReadFile("wire.go")
	require.NoError(t, err)
	require.Contains(t, string(wire), "device-control/v1/wire")
}
