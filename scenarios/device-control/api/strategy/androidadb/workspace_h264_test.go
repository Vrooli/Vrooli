package androidadb

import (
	"bytes"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"io"
	"testing"
	"time"
)

func TestAssembleWorkspaceH264PublishesOnlyCompletePictures(t *testing.T) {
	// The encoder pauses in the next slice. No frame beyond that slice
	// is forthcoming, so a second full NAL of lookahead would block here.
	input, output := io.Pipe()
	defer input.Close()
	defer output.Close()
	result := make(chan error, 1)
	published := make(chan WorkspaceH264Picture, 1)
	stop := errors.New("viewer left")
	go func() {
		result <- assembleWorkspaceH264(context.Background(), input, WorkspaceDisplay{Width: 320, Height: 640}, func(picture WorkspaceH264Picture) error { published <- picture; return stop })
	}()
	frame := []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x68, 0xce, 0, 0, 0, 1, 0x65, 0x80, 0, 0, 0, 1, 0x65, 0x40}
	_, err := output.Write(append(bytes.Clone(frame), 0, 0, 1, 0x41, 0x80))
	require.NoError(t, err)
	select {
	case err := <-result:
		require.ErrorIs(t, err, stop)
	case <-time.After(time.Second):
		t.Fatal("waited for another frame despite a proven picture boundary")
	}
	picture := <-published
	require.Equal(t, frame, picture.AnnexB)
	require.True(t, picture.Keyframe)
	require.Equal(t, 320, picture.Width)
	require.Equal(t, 640, picture.Height)
	require.False(t, picture.ReceivedAt.IsZero())
}

func TestAssembleWorkspaceH264DropsUnprovenTail(t *testing.T) {
	err := assembleWorkspaceH264(t.Context(), bytes.NewReader([]byte{0, 0, 1, 0x65, 0x80}), WorkspaceDisplay{}, func(WorkspaceH264Picture) error { t.Fatal("published unproven final picture"); return nil })
	require.Error(t, err)
}
