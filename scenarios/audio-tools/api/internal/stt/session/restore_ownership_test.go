package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRestoreCopiesCallerOwnedPCM(t *testing.T) {
	chunk := Chunk{Sequence: 0, EndSample: 2, Audio: []byte{1, 2, 3, 4}}
	state := PersistedState{
		SessionID: "public", ResumeToken: "fixture", MaxBytes: 8,
		Received: []Chunk{chunk}, ReceivedSequence: 0, ProcessedSequence: -1,
	}
	ledger, err := Restore(state)
	require.NoError(t, err)

	state.Received[0].Audio[0] = 9
	snapshot := ledger.Snapshot()
	require.Equal(t, byte(1), snapshot.Replay[0].Audio[0])
	snapshot.Replay[0].Audio[1] = 9
	require.Equal(t, []byte{1, 2, 3, 4}, ledger.Snapshot().Replay[0].Audio)
}

func TestNativeColdReopenRejectsDamagedJournal(t *testing.T) {
	for _, fault := range []struct {
		name string
		tail string
	}{
		{name: "truncated", tail: `{"kind":"receive","chunk":`},
		{name: "corrupt PCM", tail: `{"kind":"receive","chunk":{"Sequence":1,"Audio":"!!!"}}`},
	} {
		t.Run(fault.name, func(t *testing.T) {
			dir := t.TempDir()
			registry := managedNativeRegistry(t, dir, 100, 1)
			ledger := openNative(t, registry, "cold")
			_, err := ledger.Receive(Chunk{Sequence: 0, EndSample: 2, Audio: []byte{1, 2, 3, 4}})
			require.NoError(t, err)
			require.NoError(t, registry.Persist(ledger))
			path := filepath.Join(dir, "cold.jsonl")
			original, err := os.ReadFile(path)
			require.NoError(t, err)
			damaged := append(append([]byte(nil), original...), fault.tail...)
			require.NoError(t, os.WriteFile(path, damaged, 0o600))

			restarted := managedNativeRegistry(t, dir, 100, 1)
			recovered, resumed, err := restarted.Open("cold", "token:cold")
			require.ErrorContains(t, err, "decode session ledger journal")
			require.Nil(t, recovered)
			require.False(t, resumed)
			onDisk, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, damaged, onDisk)

			require.NoError(t, os.WriteFile(path, original, 0o600))
			recovered, resumed, err = restarted.Open("cold", "token:cold")
			require.NoError(t, err)
			require.True(t, resumed)
			require.Equal(t, ledger.Snapshot(), recovered.Snapshot())
		})
	}
}
