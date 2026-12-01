package session

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

func managedNativeRegistry(t *testing.T, dir string, perTurn, maxTurns int) *Registry {
	t.Helper()
	r, err := NewDiskRegistry(dir, 8)
	require.NoError(t, err)
	r.nativeReplay = newNativeReplayCapacity()
	r.nativeReplay.perTurn = perTurn
	r.nativeReplay.maxTurns = maxTurns
	r.nativeReplay.freeSpace = func(string) (int64, error) { return 4 << 30, nil }
	require.NoError(t, r.inventoryNativeReplay(dir))
	t.Cleanup(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, timer := range r.timers {
			timer.Stop()
		}
	})
	return r
}

var testNativeRoute = NativeRoute{EngineID: "sherpa", ModelID: "fixture"}

func openNative(t *testing.T, r *Registry, id string) *Ledger {
	t.Helper()
	ledger, _, err := r.Open(id, "token:"+id)
	require.NoError(t, err)
	_, err = ledger.BindNativeRoute(testNativeRoute)
	require.NoError(t, err)
	return ledger
}

func TestNativeReplayCapacityAdmissionRecoveryAndExactReclaim(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 400, 2)
	left := openNative(t, r, "left")
	right := openNative(t, r, "right")
	oldCheckpoint, err := os.ReadFile(filepath.Join(dir, "left.json"))
	require.NoError(t, err)
	for i := range 160 {
		_, err := left.Receive(Chunk{Sequence: uint64(i), StartSample: int64(i), EndSample: int64(i + 1), Audio: []byte{byte(i), 0}})
		require.NoError(t, err)
		require.NoError(t, r.Persist(left))
	}
	newCheckpoint, err := os.ReadFile(filepath.Join(dir, "left.json"))
	require.NoError(t, err)
	require.Equal(t, oldCheckpoint, newCheckpoint, "native persistence must not rewrite the growing prefix")

	third, _, err := r.Open("third", "token:third")
	require.NoError(t, err)
	_, err = third.BindNativeRoute(testNativeRoute)
	require.ErrorIs(t, err, ErrResourceExhausted)
	require.Zero(t, third.NativeRoute())

	restarted := managedNativeRegistry(t, dir, 400, 2)
	third, resumed, err := restarted.Open("third", "token:third")
	require.NoError(t, err)
	require.True(t, resumed)
	_, err = third.BindNativeRoute(testNativeRoute)
	require.ErrorIs(t, err, ErrResourceExhausted, "durable reservations count before either recoverable ledger is loaded")
	_, _, err = restarted.Open("left", "wrong-token")
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	recovered, resumed, err := restarted.Open("left", "token:left")
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, left.Snapshot(), recovered.Snapshot())

	require.NoError(t, recovered.AcknowledgeProcessed(159))
	require.NoError(t, recovered.Complete())
	require.NoError(t, restarted.Persist(recovered))
	require.NoFileExists(t, filepath.Join(dir, "left.jsonl"))
	require.NoFileExists(t, filepath.Join(dir, "left"+nativeReplayClaimSuffix))
	require.FileExists(t, filepath.Join(dir, "right"+nativeReplayClaimSuffix))
	_, err = third.BindNativeRoute(testNativeRoute)
	require.NoError(t, err, "only released native capacity should become available")
	require.NoError(t, restarted.Remove("right"))
	require.ErrorIs(t, restarted.Persist(right), ErrTerminal)
	require.NoFileExists(t, filepath.Join(dir, "right.json"))
}

func TestNativeReplayCapacityRefusesLowSpaceAndKeepsFailedCleanupClaim(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 400, 1)
	r.nativeReplay.freeSpace = func(string) (int64, error) { return nativeReplayDiskFloor, nil }
	ledger, _, err := r.Open("bounded", "token")
	require.NoError(t, err)
	_, err = ledger.BindNativeRoute(testNativeRoute)
	require.ErrorIs(t, err, ErrResourceExhausted)
	require.NoFileExists(t, filepath.Join(dir, "bounded"+nativeReplayClaimSuffix))

	r.nativeReplay.freeSpace = func(string) (int64, error) { return 4 << 30, nil }
	_, err = ledger.BindNativeRoute(testNativeRoute)
	require.NoError(t, err)
	spool := filepath.Join(dir, "bounded.jsonl")
	require.NoError(t, os.Mkdir(spool, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(spool, "blocked"), []byte("fixture"), 0o600))
	require.Error(t, r.Remove("bounded"))
	require.ErrorIs(t, r.Persist(ledger), ErrTerminal)
	require.FileExists(t, filepath.Join(dir, "bounded"+nativeReplayClaimSuffix))
	other, _, err := r.Open("other", "token")
	require.NoError(t, err)
	_, err = other.BindNativeRoute(testNativeRoute)
	require.ErrorIs(t, err, ErrResourceExhausted)
	require.NoError(t, os.Remove(filepath.Join(spool, "blocked")))
	require.NoError(t, os.Remove(spool))
	require.NoError(t, r.Remove("bounded"))
	_, err = other.BindNativeRoute(testNativeRoute)
	require.NoError(t, err)
}

func TestNativeReplayPreservesFloorAfterAdmission(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 400, 1)
	ledger := openNative(t, r, "pressure")
	_, err := ledger.Receive(Chunk{Sequence: 0, EndSample: 4, Audio: []byte{1, 2, 3, 4}})
	require.NoError(t, err)
	r.nativeReplay.freeSpace = func(string) (int64, error) { return nativeReplayDiskFloor, nil }
	require.ErrorIs(t, r.Persist(ledger), ErrResourceExhausted)
	require.NoFileExists(t, filepath.Join(dir, "pressure.jsonl"))
	require.FileExists(t, filepath.Join(dir, "pressure"+nativeReplayClaimSuffix))
	r.nativeReplay.freeSpace = func(string) (int64, error) { return 4 << 30, nil }
	require.NoError(t, r.Persist(ledger))
	reopened := managedNativeRegistry(t, dir, 400, 1)
	restored, _, err := reopened.Open("pressure", "token:pressure")
	require.NoError(t, err)
	require.Equal(t, []byte{1, 2, 3, 4}, restored.Snapshot().Replay[0].Audio)
}

func TestNativeReplayRestoresLegacyAndReapsExpiredExactClaim(t *testing.T) {
	dir := t.TempDir()
	legacy, err := NewDiskRegistry(dir, 8)
	require.NoError(t, err)
	ledger := openNative(t, legacy, "legacy")
	_, err = ledger.Receive(Chunk{Sequence: 0, EndSample: 4, Audio: []byte{1, 2, 3, 4}})
	require.NoError(t, err)
	require.NoError(t, legacy.Persist(ledger))

	current := managedNativeRegistry(t, dir, 300, 1)
	restored, resumed, err := current.Open("legacy", "token:legacy")
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, []byte{1, 2, 3, 4}, restored.Snapshot().Replay[0].Audio)
	_, err = restored.Receive(Chunk{Sequence: 1, StartSample: 4, EndSample: 40, Audio: make([]byte, 36)})
	require.NoError(t, err)
	require.NoError(t, current.Persist(restored))
	restarted := managedNativeRegistry(t, dir, 300, 1)
	restored, resumed, err = restarted.Open("legacy", "token:legacy")
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, 40, restored.MetadataSnapshot().RetainedBytes)

	stale := time.Now().Add(-2 * defaultSessionRecoveryTTL)
	for _, suffix := range []string{".json", ".jsonl"} {
		require.NoError(t, os.Chtimes(filepath.Join(dir, "legacy"+suffix), stale, stale))
	}
	final := managedNativeRegistry(t, dir, 300, 1)
	require.NoFileExists(t, filepath.Join(dir, "legacy.json"))
	require.NoFileExists(t, filepath.Join(dir, "legacy.jsonl"))
	require.NoFileExists(t, filepath.Join(dir, "legacy"+nativeReplayClaimSuffix))
	require.NotNil(t, openNative(t, final, "after-expiry"))
}

func TestNativeReplayCapacityPreservesAnHourOfPCM(t *testing.T) {
	if os.Getenv("AT1_REPLAY_CAPACITY_HOUR") != "1" {
		t.Skip("enable the one-hour PCM storage fixture explicitly")
	}
	const frameBytes = 32000 * 10
	dataRoot := t.TempDir()
	dir := filepath.Join(dataRoot, "stt-session-spool")
	roots := filerouting.New(storage.Paths{DataDir: dataRoot})
	registry, err := NewRoutedDiskRegistry(roots, 0)
	require.NoError(t, err)
	ledger := openNative(t, registry, "hour")
	original := sha256.New()
	for i := range 360 {
		audio := make([]byte, frameBytes)
		for j := range audio {
			audio[j] = byte(j*73 + i*127)
		}
		_, _ = original.Write(audio)
		start := int64(i * (frameBytes / 2))
		_, err := ledger.Receive(Chunk{Sequence: uint64(i), StartSample: start, EndSample: start + frameBytes/2, Audio: audio})
		require.NoError(t, err, fmt.Sprintf("10-second frame %d", i))
		require.NoError(t, registry.Persist(ledger))
	}
	stat, err := os.Stat(filepath.Join(dir, "hour.jsonl"))
	require.NoError(t, err)
	resumedRegistry, err := NewRoutedDiskRegistry(roots, 0)
	require.NoError(t, err)
	resumed, ok, err := resumedRegistry.Open("hour", "token:hour")
	require.NoError(t, err)
	require.True(t, ok)
	replay := resumed.persistedState()
	actual := sha256.New()
	for i, frame := range replay.Received {
		require.Equal(t, uint64(i), frame.Sequence)
		_, _ = actual.Write(frame.Audio)
	}
	require.Equal(t, original.Sum(nil), actual.Sum(nil))
	require.Equal(t, int64(57_600_000), replay.Received[len(replay.Received)-1].EndSample)
	require.NoError(t, resumed.AcknowledgeProcessed(359))
	require.NoError(t, resumed.Complete())
	require.NoError(t, resumedRegistry.Persist(resumed))
	require.NoFileExists(t, filepath.Join(dir, "hour.jsonl"))
	require.NoFileExists(t, filepath.Join(dir, "hour"+nativeReplayClaimSuffix))
	t.Logf("native hour replay: %d original bytes, %d JSONL bytes, %d chunks, SHA-256 %x; terminal PCM and reservation reclaimed",
		360*frameBytes, stat.Size(), len(replay.Received), actual.Sum(nil))
}
