package video

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"image-tools/internal/models"
)

type LTXWeights struct {
	Diffusion   string
	TextEncoder string
	VideoVAE    string
	AudioVAE    string
	Connectors  string
}

// ValidateLTX checks the workload qualified by the local distilled profile.
func (r GenerationRequest) ValidateLTX() error {
	if err := r.validatePrompts(); err != nil {
		return err
	}
	if r.Width%32 != 0 || r.Height%32 != 0 || min(r.Width, r.Height) < 128 || min(r.Width, r.Height) > 384 || max(r.Width, r.Height) > 640 {
		return errors.New("LTX dimensions must be multiples of 32 within 640×384 or 384×640")
	}
	if r.Frames < 9 || r.Frames > 49 || (r.Frames-1)%8 != 0 || r.FPS != 24 || r.Steps != 8 {
		return errors.New("the qualified LTX profile uses 9 to 49 frames in increments of eight, 24 fps and eight steps")
	}
	if strings.TrimSpace(r.NegativePrompt) != "" {
		return errors.New("the distilled LTX profile accepts a positive prompt only")
	}
	return nil
}

func requireLTXCLI(help string) error {
	return requireVideoCLI(help, "LTX", "vid_gen", "--backend", "--video-frames", "--diffusion-model",
		"--llm", "--audio-vae", "--vae", "--embeddings-connectors")
}

// GenerateLTX produces synchronized video and audio with the measured
// CPU-backed layer streaming recipe. The outer job owns media review.
func (t Tools) GenerateLTX(ctx context.Context, runtime NativeVideoRuntime, weights LTXWeights, request GenerationRequest, memory models.VideoMemoryProfile, leaseVRAMGiB, threads int, work, output string) (Info, error) {
	if err := request.ValidateLTX(); err != nil {
		return Info{}, err
	}
	if runtime.Device() != "vulkan" {
		return Info{}, errors.New("the LTX profile requires an admitted Vulkan device")
	}
	if err := validateNativeVideoInputs(threads, weights.Diffusion, weights.TextEncoder, weights.VideoVAE, weights.AudioVAE, weights.Connectors); err != nil {
		return Info{}, err
	}
	container := filepath.Join(work, "ltx-generated.webm")
	command, err := runtime.commandWithMemory(ctx, memory, leaseVRAMGiB,
		"-M", "vid_gen", "--threads", strconv.Itoa(threads),
		"--diffusion-model", weights.Diffusion, "--llm", weights.TextEncoder, "--embeddings-connectors", weights.Connectors,
		"--vae", weights.VideoVAE, "--audio-vae", weights.AudioVAE,
		"--prompt", request.Prompt, "--seed", strconv.FormatUint(uint64(request.Seed), 10),
		"--steps", strconv.Itoa(request.Steps), "--video-frames", strconv.Itoa(request.Frames), "--fps", strconv.Itoa(request.FPS),
		"-W", strconv.Itoa(request.Width), "-H", strconv.Itoa(request.Height),
		"--cfg-scale", "1", "--sampling-method", "euler", "--fa", "--output", container)
	if err != nil {
		return Info{}, err
	}
	command.Dir = work
	if err := runNativeVideo(ctx, command, "LTX"); err != nil {
		return Info{}, err
	}
	return t.muxLTX(ctx, container, output, request)
}

// muxLTX handles the native output independently of model execution, allowing
// the container and audio path to be verified on a CPU-only host.
func (t Tools) muxLTX(ctx context.Context, container, output string, request GenerationRequest) (Info, error) {
	// The native tool writes PCM in a private Matroska stream and time-stamps
	// the last picture at the container duration. Use the requested frame
	// count for the mux limit so the final picture survives the conversion.
	args := append(editArgs(), "-protocol_whitelist", "file", "-format_whitelist", "matroska,webm",
		"-codec_whitelist", "vp8,vp9,av1,pcm_s16le,opus", "-max_pixels", strconv.Itoa(maxPixels),
		"-threads", "2", "-i", container, "-map", "0:v:0", "-r", strconv.Itoa(request.FPS))
	args = appendVideoEncodingCRF(args, 18)
	args = appendAudioEncoding(args, "0:a:0", "aresample=async=1:first_pts=0,apad")
	limitMS := (int64(request.Frames)*1000 + int64(request.FPS) - 1) / int64(request.FPS)
	args = append(args, "-t", seconds(limitMS))
	if err := runCommand(ctx, t.ffmpegCommand(ctx, appendMP4Output(args, output)...), nil); err != nil {
		return Info{}, fmt.Errorf("mux LTX result: %w", err)
	}
	info, err := t.probeRender(ctx, output)
	if err != nil {
		return Info{}, err
	}
	if info.Width != request.Width || info.Height != request.Height || info.Frames != request.Frames || !info.HasAudio {
		return Info{}, errors.New("encoded LTX result is missing its requested canvas, frames or audio")
	}
	return info, nil
}
