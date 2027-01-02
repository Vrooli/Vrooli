package capture

import (
	"path/filepath"
	"testing"

	"audio-tools/cmd/evidence/ops"
	"github.com/stretchr/testify/require"
)

func TestIsolatedCPURejectsReplayAndUnsafeInputsBeforeLaunch(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.json")
	out := filepath.Join(dir, "output")
	for _, f := range []ops.FrozenCase{
		{Key: "../path", SourceKind: "first_party_control", Reference: "Read.", AudioPath: "/tmp/input"},
		{Key: "archived", SourceKind: "first_party_control", Reference: "Read.", AudioPath: "/tmp/input", RawSHA256: "old"},
		{Key: "personal", SourceKind: "local_studio", Reference: "Read.", AudioPath: "/tmp/input"},
		{Key: "absent", SourceKind: "first_party_control", Reference: "Read.", NoTarget: true, AudioPath: "/tmp/input"},
	} {
		_, err := writeCapture(input, map[string]any{"scope": "software_regression", "cases": []ops.FrozenCase{f, f, f, f}})
		require.NoError(t, err)
		_, err = CaptureCPU(t.Context(), input, "whisper-small", out)
		require.ErrorContains(t, err, "invalid or repeated")
		require.NoDirExists(t, out)
	}
	_, err := CaptureCPU(t.Context(), input, "remote", out)
	require.ErrorContains(t, err, "local Whisper")
	_, err = writeCapture(input, map[string]any{"scope": "formal_acceptance"})
	require.NoError(t, err)
	_, err = CaptureCPU(t.Context(), input, "whisper-small", out)
	require.ErrorContains(t, err, "software_regression")
}
