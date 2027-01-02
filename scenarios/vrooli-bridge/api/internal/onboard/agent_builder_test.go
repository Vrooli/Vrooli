package onboard

import (
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPairedAgentBuildRequiresControllerCheckoutAndSupportedArch(t *testing.T) {
	_, err := NewPairedAgentBuilder("")(t.Context(), "amd64")
	require.Error(t, err)
	_, err = NewPairedAgentBuilder(t.TempDir())(t.Context(), "unsupported")
	require.Error(t, err)
}

func TestPairedAgentRealCrossBuild(t *testing.T) {
	if os.Getenv("BRIDGE_REAL_CROSS_BUILD") != "1" {
		t.Skip("set BRIDGE_REAL_CROSS_BUILD=1 for the real agent build")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	require.NoError(t, err)
	build := NewPairedAgentBuilder(root)
	for arch, cpu := range map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64} {
		t.Run(arch, func(t *testing.T) {
			data, err := build(t.Context(), arch)
			require.NoError(t, err)
			file, err := macho.NewFile(bytes.NewReader(data))
			require.NoError(t, err)
			require.Equal(t, cpu, file.Cpu)
			t.Logf("Darwin %s executable size=%d sha256=%x", arch, len(data), sha256.Sum256(data))
		})
	}
}
