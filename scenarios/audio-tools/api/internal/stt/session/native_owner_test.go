package session

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativeAdmissionFencesActorBeforeBindingAndAfterDiskRestore(t *testing.T) {
	dir := t.TempDir()
	r, err := NewDiskRegistry(dir, 4096)
	require.NoError(t, err)
	first, resumed, err := r.OpenStreamContext(t.Context(), "turn", "token", "actor-a")
	require.NoError(t, err)
	require.False(t, resumed)
	require.Equal(t, NativeRoute{}, first.NativeRoute())
	_, _, err = r.OpenStreamContext(t.Context(), "turn", "token", "actor-b")
	require.ErrorIs(t, err, ErrInvalidResumeToken, "another verified actor cannot win before admission binds the model")
	_, _, err = r.OpenStreamContext(t.Context(), "turn", "token", "")
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	route := NativeRoute{EngineID: "sherpa-streaming", ModelID: "int8", Composition: "composition", Actor: "actor-a", StartContract: "fingerprint"}
	bound, err := first.BindNativeRoute(route)
	require.NoError(t, err)
	require.True(t, bound)
	_, err = first.Receive(Chunk{Sequence: 0, StartSample: 0, EndSample: 2, Audio: []byte{1, 2, 3, 4}})
	require.NoError(t, err)
	require.NoError(t, r.PersistContext(t.Context(), first))
	first.RecordInputEnd()
	require.NoError(t, r.PersistContext(t.Context(), first))

	replacement, err := NewDiskRegistry(dir, 4096)
	require.NoError(t, err)
	_, _, err = replacement.OpenStreamContext(context.Background(), "turn", "token", "actor-b")
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	_, _, err = replacement.OpenStreamContext(t.Context(), "turn", "wrong-token", "actor-a")
	require.ErrorIs(t, err, ErrInvalidResumeToken)
	restored, resumed, err := replacement.OpenStreamContext(t.Context(), "turn", "token", "actor-a")
	require.NoError(t, err)
	require.True(t, resumed)
	require.Equal(t, route, restored.NativeRoute())
	require.True(t, restored.InputEnded())
	require.Equal(t, first.Snapshot(), restored.Snapshot())
	require.Equal(t, int64(-1), restored.MetadataSnapshot().ProcessedSequence)
	require.NoError(t, replacement.RemoveContext(t.Context(), "turn"))
	require.NoError(t, r.RemoveContext(t.Context(), "turn"))
}
