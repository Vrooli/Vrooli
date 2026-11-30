package video

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

const (
	ContinueOperation  = "video_continue"
	continuationTail   = 9
	continuationFrames = 16
)

type Continuation struct {
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
	FPS            int    `json:"fps"`
	Seed           uint32 `json:"seed"`
	Consent        bool   `json:"consent_affirmed"`
}

func (c Continuation) Validate() error {
	if strings.TrimSpace(c.Prompt) == "" || len(c.Prompt) > 1024 || len(c.NegativePrompt) > 1024 {
		return errors.New("conditioned video generation requires a prompt and accepts up to 1024 bytes per prompt")
	}
	if c.FPS < 8 || c.FPS > 24 {
		return errors.New("conditioned video generation requires a frame rate between 8 and 24")
	}
	return nil
}

func (t Tools) ContinueClip(ctx context.Context, input, output string, request Continuation, worker func(context.Context) *exec.Cmd) (Info, error) {
	if err := request.Validate(); err != nil {
		return Info{}, err
	}
	return t.transformFrames(ctx, input, output, request.FPS, clipBatch{appendFrames: continuationFrames}, worker)
}
