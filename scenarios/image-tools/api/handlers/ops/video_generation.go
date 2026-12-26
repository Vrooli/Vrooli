package ops

import (
	"bytes"
	"fmt"
	"os"

	"image-tools/internal/ai"
	"image-tools/internal/video"
)

const videoGeneratePath = "/api/v1/video/generate"

func (r *clipRun) generate(req video.GenerationRequest) (video.Info, error) {
	r.emit(20, "Generating video from the prompt")
	if err := r.prepareModel(); err != nil {
		return video.Info{}, err
	}
	return r.modeled.Engine.GenerateClip(r.inference, r.tools, req, r.dir, r.output)
}

func (r *clipRun) conditioned(req video.Continuation) (video.Info, error) {
	var still string
	if r.operation == video.AnimateOperation {
		data, err := os.ReadFile(r.input)
		if err != nil {
			return video.Info{}, err
		}
		if err := inspectAnimationStill(bytes.NewReader(data)); err != nil {
			return video.Info{}, err
		}
		if d := r.gate.ReviewMinor(r.review, r.operation, [][]byte{data}); !d.Allowed {
			return video.Info{}, fmt.Errorf("source still review: %s", d.Reason)
		}
		still, r.sourceFrames = r.input, 1
		r.emit(40, "Animating the source image")
	}
	if err := r.prepareModel(); err != nil {
		return video.Info{}, err
	}
	if still != "" {
		info, handled, err := r.modeled.Engine.GenerateStillClip(r.inference, r.tools, req, still, r.dir, r.output)
		if handled || err != nil {
			return info, err
		}
	}
	worker, err := r.modeled.Engine.ClipModelWorker(r.inference, r.modeled.Python, still, ai.ClipWorkerParams{
		Prompt: req.Prompt, NegativePrompt: req.NegativePrompt, Seed: req.Seed,
	})
	if err != nil {
		return video.Info{}, err
	}
	if still != "" {
		return r.tools.AnimateStill(r.inference, r.output, req, worker)
	}
	return r.tools.ContinueClip(r.inference, r.input, r.output, req, worker)
}
