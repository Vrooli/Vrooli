//go:build !linux

package activityedge

import "errors"

func (WhisperInferenceOwner) VerifyListener() error {
	return errors.New("Whisper listener verification is supported only on Linux")
}
