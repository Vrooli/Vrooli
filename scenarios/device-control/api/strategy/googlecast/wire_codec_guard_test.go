package googlecast

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Production Cast wire files must use the generated protobuf codec and typed
// JSON payloads rather than hand-written protowire or map walking.
func TestCastWireUsesGeneratedCodec(t *testing.T) {
	for _, name := range []string{"cast_wire.go", "receiver_auth.go"} {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		source := string(data)
		require.NotContains(t, source, "protowire", "%s must not hand-encode protobuf", name)
		require.NotContains(t, source, "map[string]any", "%s must use typed payloads", name)
		require.Contains(t, source, "device-control/v1/wire", "%s must use the generated wire package", name)
	}
	require.NotEmpty(t, strings.TrimSpace("generated"))
}
