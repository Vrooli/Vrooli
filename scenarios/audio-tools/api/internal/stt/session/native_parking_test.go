package session

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var parkedTestRoute = NativeRoute{EngineID: "sherpa-streaming", ModelID: "fixture", Actor: "authorized-actor", Composition: "fixture-composition", StartContract: "fixture-contract"}

func parkableFixture(t *testing.T, r *Registry, id string, size int) (*Ledger, func() error, func() error) {
	t.Helper()
	ledger, _, transport, err := r.OpenPinnedStreamContext(t.Context(), id, "token:"+id, parkedTestRoute.Actor)
	require.NoError(t, err)
	_, err = ledger.BindNativeRoute(parkedTestRoute)
	require.NoError(t, err)
	owner, err := r.PinNativeReplay(t.Context(), ledger)
	require.NoError(t, err)
	_, err = ledger.Receive(Chunk{Sequence: 0, Audio: bytes.Repeat([]byte{0xc9, 0x56}, size/2), EndSample: int64(size / 2)})
	require.NoError(t, err)
	_, err = ledger.Commit(Segment{ID: "first", StartSample: 0, EndSample: int64(size / 2), Text: "durable words"})
	require.NoError(t, err)
	require.NoError(t, r.Persist(ledger))
	return ledger, transport, owner
}

func TestNativeParkingReturnsHeadroomAfterOwnerExitsAndRestoresExactAudio(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 1600, 2)
	left, detachLeft, stopLeft := parkableFixture(t, r, "left", 128)
	_, detachRight, stopRight := parkableFixture(t, r, "right", 256)
	before, beforeRoute := left.Snapshot(), left.NativeRoute()
	beforeJournal, err := os.ReadFile(filepath.Join(dir, "left.jsonl"))
	require.NoError(t, err)

	require.NoError(t, detachLeft())
	// A hot detached worker keeps its full reservation and retention remains
	// fenced even if the clean-up timer reaches its current generation.
	r.expire("left", r.generation["left"])
	require.Same(t, left, r.sessions["left"])
	marker, err := os.ReadFile(filepath.Join(dir, "left"+nativeReplayClaimSuffix))
	require.NoError(t, err)
	require.Empty(t, marker)
	third, _, err := r.OpenStreamContext(t.Context(), "third", "token:third", parkedTestRoute.Actor)
	require.NoError(t, err)
	_, err = third.BindNativeRoute(parkedTestRoute)
	require.ErrorIs(t, err, ErrResourceExhausted)

	hot, resumed, detachHot, err := r.OpenPinnedStreamContext(t.Context(), "left", "token:left", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.True(t, resumed)
	require.Same(t, left, hot)
	require.NoError(t, stopLeft())
	require.Same(t, left, r.sessions["left"], "new admission remains pinned after the previous worker exits")
	require.NoError(t, detachHot())
	require.NotContains(t, r.sessions, "left")
	require.NotContains(t, r.persisted, "left")
	require.NotContains(t, r.logOps, "left")
	require.ErrorIs(t, r.Persist(left), ErrTerminal)
	_, err = left.Receive(Chunk{Sequence: 1, StartSample: 64, EndSample: 65, Audio: []byte{1, 2}})
	require.ErrorIs(t, err, ErrTerminal)
	saved, err := os.ReadFile(filepath.Join(dir, "left.jsonl"))
	require.NoError(t, err)
	require.Equal(t, beforeJournal, saved, "parking must not rewrite accepted journal contents")
	parkedMark, err := os.ReadFile(filepath.Join(dir, "left"+nativeReplayClaimSuffix))
	require.NoError(t, err)
	require.NotContains(t, string(parkedMark), "token:left")
	require.Contains(t, string(parkedMark), "token_sha256")

	// Repeated new producer identities recover headroom on the same registry.
	for index := range 5 {
		id := fmt.Sprintf("retry-%d", index)
		_, detach, stop := parkableFixture(t, r, id, 128)
		require.NoError(t, detach())
		require.NoError(t, stop())
		require.NotContains(t, r.sessions, id)
	}
	require.NoError(t, detachRight())
	require.NoError(t, stopRight())

	fresh := managedNativeRegistry(t, dir, 1600, 2)
	require.Empty(t, fresh.sessions, "inventory must not materialize parked PCM")
	for _, invalid := range []struct{ token, actor string }{{"wrong-token", parkedTestRoute.Actor}, {"token:left", "other-actor"}} {
		_, _, err := fresh.OpenStreamContext(t.Context(), "left", invalid.token, invalid.actor)
		require.ErrorIs(t, err, ErrInvalidResumeToken)
	}
	require.Empty(t, fresh.sessions)
	_, _, err = fresh.OpenStreamContext(t.Context(), "left", "token:left", "")
	require.ErrorIs(t, err, ErrInvalidResumeToken)

	restored, resumed, hold, err := fresh.OpenPinnedStreamContext(t.Context(), "left", "token:left", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, before, restored.Snapshot())
	require.Equal(t, beforeRoute, restored.NativeRoute())
	require.False(t, restored.InputEnded(), "disconnect is not a producer end")
	require.NoError(t, hold())
	require.NotContains(t, fresh.sessions, "left")
}

func TestNativeParkingBoundsParkedCountAndDiskWithoutDroppingAcceptedTurns(t *testing.T) {
	for _, limit := range []string{"count", "bytes"} {
		t.Run(limit, func(t *testing.T) {
			dir := t.TempDir()
			r := managedNativeRegistry(t, dir, 1600, 1)
			first, detach, stop := parkableFixture(t, r, "first", 256)
			expected := first.Snapshot()
			require.NoError(t, detach())
			require.NoError(t, stop())
			used, err := replaySpoolBytes(nativeReplayKey{dir, "first"})
			require.NoError(t, err)
			require.Positive(t, used)
			if limit == "bytes" {
				r.nativeReplay.parkedBytes = used
			} else {
				r.nativeReplay.maxParked = 1
			}

			second, detach, stop := parkableFixture(t, r, "second", 256)
			require.NoError(t, detach())
			require.NoError(t, stop())
			require.NotContains(t, r.sessions, "first")
			require.Same(t, second, r.sessions["second"], "overflow must keep the existing reservation, not drop its audio")
			require.FileExists(t, filepath.Join(dir, "second.jsonl"))
			_, _, err = r.OpenStreamContext(t.Context(), "first", "token:first", parkedTestRoute.Actor)
			require.ErrorIs(t, err, ErrResourceExhausted, "must admit before decoding parked PCM")
			require.NoError(t, r.Remove("second"))
			restored, resumed, err := r.OpenStreamContext(t.Context(), "first", "token:first", parkedTestRoute.Actor)
			require.NoError(t, err)
			require.True(t, resumed)
			require.Equal(t, expected, restored.Snapshot())
		})
	}
}

func TestNativeParkingFailedWritesAndReloadsKeepTheExistingCharge(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("fixture requires Unix owner permissions")
	}
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 1600, 1)
	first, detach, stop := parkableFixture(t, r, "first", 256)
	before := first.Snapshot()
	require.NoError(t, detach())
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	require.Error(t, stop(), "a failed marker replacement cannot publish a park")
	require.Same(t, first, r.sessions["first"])
	markerPath := filepath.Join(dir, "first"+nativeReplayClaimSuffix)
	activeMarker, err := os.ReadFile(markerPath)
	require.NoError(t, err)
	require.Empty(t, activeMarker)
	require.NoError(t, os.Chmod(dir, 0o700))
	other, _, err := r.OpenStreamContext(t.Context(), "other", "token:other", parkedTestRoute.Actor)
	require.NoError(t, err)
	_, err = other.BindNativeRoute(parkedTestRoute)
	require.ErrorIs(t, err, ErrResourceExhausted)

	release, err := r.PinNativeReplay(t.Context(), first)
	require.NoError(t, err)
	require.NoError(t, release())
	parkedMarker, err := os.ReadFile(markerPath)
	require.NoError(t, err)
	require.NotEmpty(t, parkedMarker)
	journalPath := filepath.Join(dir, "first.jsonl")
	original, err := os.ReadFile(journalPath)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(journalPath, []byte("injected unreadable PCM journal"), 0o600))
	_, _, err = r.OpenStreamContext(t.Context(), "first", "token:first", "wrong-actor")
	require.ErrorIs(t, err, ErrInvalidResumeToken, "authenticate before opening the corrupt journal")
	_, _, err = r.OpenStreamContext(t.Context(), "first", "bad-token", parkedTestRoute.Actor)
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	_, err = other.BindNativeRoute(parkedTestRoute)
	require.NoError(t, err)
	_, _, err = r.OpenStreamContext(t.Context(), "first", "token:first", parkedTestRoute.Actor)
	require.ErrorIs(t, err, ErrResourceExhausted, "deny admission before decoding the corrupt journal")
	require.NoError(t, r.Remove("other"))
	_, _, err = r.OpenStreamContext(t.Context(), "first", "token:first", parkedTestRoute.Actor)
	require.ErrorContains(t, err, "decode session ledger journal")
	retainedMarker, err := os.ReadFile(markerPath)
	require.NoError(t, err)
	require.Equal(t, parkedMarker, retainedMarker)
	require.NotContains(t, r.sessions, "first")
	claim := r.nativeReplay.claims[nativeReplayKey{dir, "first"}]
	require.False(t, claim.active, "a failed cold load releases only the temporary active credit")
	require.NotNil(t, claim.parked)
	require.Positive(t, claim.bytes, "the parked charge remains")
	require.NoError(t, os.WriteFile(journalPath, original, 0o600))
	restored, _, err := r.OpenStreamContext(t.Context(), "first", "token:first", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.Equal(t, before, restored.Snapshot())
}

func TestNativeParkingPreservesLegacyTokenAuthorityAndExpiredParkReaps(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 1600, 1)
	ledger, _, unpin, err := r.OpenPinnedStreamContext(t.Context(), "legacy-token", "legacy-secret", "")
	require.NoError(t, err)
	_, err = ledger.BindNativeRoute(testNativeRoute)
	require.NoError(t, err)
	_, err = ledger.Receive(Chunk{Sequence: 0, EndSample: 1, Audio: []byte{1, 2}})
	require.NoError(t, err)
	require.NoError(t, r.Persist(ledger))
	require.NoError(t, unpin())
	require.NotContains(t, r.sessions, "legacy-token")
	fresh := managedNativeRegistry(t, dir, 1600, 1)
	_, _, err = fresh.Open("legacy-token", "bad-token")
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	restored, resumed, release, err := fresh.OpenPinnedStreamContext(t.Context(), "legacy-token", "legacy-secret", "")
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, testNativeRoute, restored.NativeRoute())
	require.Equal(t, []byte{1, 2}, restored.Snapshot().Replay[0].Audio)
	require.NoError(t, release())

	stale := time.Now().Add(-2 * defaultSessionRecoveryTTL)
	for _, suffix := range []string{".json", ".jsonl"} {
		path := filepath.Join(dir, "legacy-token"+suffix)
		require.NoError(t, os.Chtimes(path, stale, stale))
	}
	clean := managedNativeRegistry(t, dir, 1600, 1)
	require.Empty(t, clean.nativeReplay.claims)
	for _, suffix := range []string{".json", ".jsonl", nativeReplayClaimSuffix} {
		require.NoFileExists(t, filepath.Join(dir, "legacy-token"+suffix))
	}
}

func TestEmptyNativeDisconnectReleasesCapacityOnlyAfterLastPin(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 1600, 1)
	r.nativeReplay.maxParked = 1
	_, detach, stop := parkableFixture(t, r, "audio", 128)
	require.NoError(t, detach())
	require.NoError(t, stop())
	for i := range 4 {
		id := fmt.Sprintf("empty-%d", i)
		l, _, disconnect, err := r.OpenPinnedStreamContext(t.Context(), id, "token", parkedTestRoute.Actor)
		require.NoError(t, err)
		_, err = l.BindNativeRoute(parkedTestRoute)
		require.NoError(t, err)
		require.NoError(t, r.Persist(l))
		endGrace, err := r.PinNativeReplay(t.Context(), l)
		require.NoError(t, err)
		require.NoError(t, disconnect())
		require.Same(t, l, r.sessions[id])
		require.NoError(t, endGrace())
		require.NoFileExists(t, filepath.Join(dir, id+nativeReplayClaimSuffix))
	}
	_, _, _, err := r.OpenPinnedStreamContext(t.Context(), "empty-0", "wrong", parkedTestRoute.Actor)
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	empty, resumed, disconnect, err := r.OpenPinnedStreamContext(t.Context(), "empty-0", "token", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, parkedTestRoute, empty.NativeRoute())
	require.FileExists(t, filepath.Join(dir, "empty-0"+nativeReplayClaimSuffix))
	require.NoError(t, disconnect())
	reloaded, resumed, release, err := r.OpenPinnedStreamContext(t.Context(), "audio", "token:audio", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, 128, reloaded.Snapshot().RetainedBytes)
	require.NoError(t, release())
}

func TestFailedNativeTurnsReturnSlotsWithoutLosingTerminalEvidence(t *testing.T) {
	dir := t.TempDir()
	r := managedNativeRegistry(t, dir, 1600, 2)
	var first Snapshot
	for i := range 4 {
		id := fmt.Sprintf("failed-%d", i)
		ledger, detach, stop := parkableFixture(t, r, id, 128)
		ledger.Fail(TerminalReason("pipeline_failed"))
		require.NoError(t, r.Persist(ledger))
		if i == 0 {
			first = ledger.Snapshot()
		}
		require.NoError(t, detach())
		require.Same(t, ledger, r.sessions[id], "the recognizer still owns its pin")
		require.NoError(t, stop())
	}
	restarted := managedNativeRegistry(t, dir, 1600, 2)
	for _, wrong := range []struct{ token, actor string }{{"invalid", parkedTestRoute.Actor}, {"token:failed-0", "wrong"}} {
		_, _, _, err := restarted.OpenPinnedStreamContext(t.Context(), "failed-0", wrong.token, wrong.actor)
		require.ErrorIs(t, err, ErrInvalidResumeToken)
	}
	recovered, resumed, release, err := restarted.OpenPinnedStreamContext(t.Context(), "failed-0", "token:failed-0", parkedTestRoute.Actor)
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, first, recovered.Snapshot())
	require.NoError(t, release())
	require.NotContains(t, restarted.sessions, "failed-0")
	_, _, _ = parkableFixture(t, restarted, "next-left", 128)
	_, _, _ = parkableFixture(t, restarted, "next-right", 128)
}
