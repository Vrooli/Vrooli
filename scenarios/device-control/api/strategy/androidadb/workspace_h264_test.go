package androidadb

import (
	"errors"
	"testing"
)

func TestAssembleWorkspaceH264PublishesOnlyCompletePictures(t *testing.T) {
	stopped := errors.New("capture stopped")
	var pictures []WorkspaceH264Picture
	err := assembleWorkspaceH264(func(push func([]byte) error) error {
		for _, nal := range [][]byte{{0x67, 0x42}, {0x68, 0xce}, {0x65, 0x80}, {0x65, 0x40}, {0x41, 0x80}} {
			if err := push(nal); err != nil {
				return err
			}
		}
		return stopped
	}, func(picture WorkspaceH264Picture) error { pictures = append(pictures, picture); return nil })
	if !errors.Is(err, stopped) || len(pictures) != 1 || !pictures[0].Keyframe || pictures[0].ReceivedAt.IsZero() {
		t.Fatalf("pictures=%#v err=%v", pictures, err)
	}
}

func TestAssembleWorkspaceH264PropagatesPublisherFailure(t *testing.T) {
	failure := errors.New("subscriber disconnected")
	err := assembleWorkspaceH264(func(push func([]byte) error) error {
		if err := push([]byte{0x65, 0x80}); err != nil {
			return err
		}
		return push([]byte{0x41, 0x80})
	}, func(WorkspaceH264Picture) error { return failure })
	if !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
}
