package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"image-tools/internal/modelenv"
	"image-tools/internal/models"
	"image-tools/internal/technique"
)

// WanWeights are resolved by the model owner before generation.
type WanWeights struct {
	Diffusion   string
	HighNoise   string
	TextEncoder string
	VAE         string
}

// GenerationRequest is shared by the native video generation profiles.
type GenerationRequest struct {
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	Frames         int    `json:"frames"`
	FPS            int    `json:"fps"`
	Steps          int    `json:"steps"`
	Seed           uint32 `json:"seed"`
}

// WanNeedsGPU identifies requests beyond the qualified CPU preview workload.
func (r GenerationRequest) WanNeedsGPU() bool {
	return r.Width > 384 || r.Height > 384 || r.Frames > 33
}

func (r GenerationRequest) validatePrompts() error {
	if strings.TrimSpace(r.Prompt) == "" || len(r.Prompt) > 4096 || len(r.NegativePrompt) > 4096 {
		return errors.New("video generation requires a prompt and accepts at most 4096 bytes per prompt")
	}
	return nil
}

func (r GenerationRequest) ValidateWan() error {
	if err := r.validatePrompts(); err != nil {
		return err
	}
	shortEdge, longEdge := min(r.Width, r.Height), max(r.Width, r.Height)
	if shortEdge < 128 || shortEdge > 480 || longEdge > 832 || r.Width%16 != 0 || r.Height%16 != 0 {
		return errors.New("Wan dimensions must be multiples of 16 and fit within 832×480 or 480×832, with a minimum edge of 128")
	}
	if r.Frames < 5 || r.Frames > 49 || (r.Frames-1)%4 != 0 || r.FPS < 4 || r.FPS > 30 || r.Steps < 1 || r.Steps > 30 {
		return errors.New("Wan frames must be 5 to 49 in increments of four, at 4 to 30 fps and 1 to 30 sampling steps")
	}
	return nil
}

// NativeVideoRuntime binds one supported sd CLI to an admitted execution backend.
type NativeVideoRuntime struct {
	program        string
	device         string
	visible        string
	legacyPrefetch bool
	pixelVAETiles  bool
}

// DiscoverWan checks the installed CPU CLI before acquiring weights.
func DiscoverWan(ctx context.Context, model models.Model) (NativeVideoRuntime, error) {
	program, err := discoverVideoProgram(ctx, "sd", func(help string) error {
		return requireWanModelCLI(help, model)
	})
	return NativeVideoRuntime{program: program, device: "cpu"}, err
}

func discoverVideoProgram(ctx context.Context, name string, validate func(string) error) (string, error) {
	program, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("video generation needs the %s host tool: %w", name, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var help bytes.Buffer
	limited := &limitedBuffer{buffer: &help, remaining: 64 << 10}
	cmd := exec.CommandContext(ctx, program, "--help")
	cmd.Stdout, cmd.Stderr = limited, limited
	cmd.Env = modelenv.Apply(nil, modelenv.ModeInference)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("inspect %s host tool: %w", name, err)
	}
	if err := validate(help.String()); err != nil {
		return "", err
	}
	return program, nil
}

// DiscoverNativeVideoGPUs maps the installed GPU build to physical UUIDs. The Linux
// build uses Vulkan loader ordinals, which differ from broker GPU indices.
func DiscoverNativeVideoGPUs(ctx context.Context, hostOS string, uuids []string, model models.Model) (map[string]NativeVideoRuntime, error) {
	memory := model.NativeVideoMemory()
	validate := func(help string) error { return requireWanModelCLI(help, model) }
	if model.Architecture == models.ArchLTX23 {
		if hostOS != "linux" {
			return nil, fmt.Errorf("the qualified LTX runtime requires Linux Vulkan")
		}
		validate = requireLTXCLI
	}
	var legacyPrefetch, pixelVAETiles bool
	program, err := discoverVideoProgram(ctx, "sd-gpu", func(help string) error {
		if err := validate(help); err != nil {
			return err
		}
		pixelVAETiles = strings.Contains(help, "tile size for vae encode and decode in image pixels")
		if memory == nil {
			return nil
		}
		var err error
		legacyPrefetch, err = checkVideoMemoryCLI(help, memory.PrefetchLayers)
		return err
	})
	if err != nil {
		return nil, err
	}
	devices := make(map[string]NativeVideoRuntime, len(uuids))
	switch hostOS {
	case "linux":
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		vulkan, err := technique.ObserveVulkanDevices(ctx)
		if err != nil {
			return nil, err
		}
		for _, uuid := range uuids {
			want := strings.TrimPrefix(strings.ToLower(uuid), "gpu-")
			for _, device := range vulkan {
				if want != "" && want == device.UUID && !device.Software {
					devices[uuid] = NativeVideoRuntime{program: program, device: "vulkan", visible: strconv.Itoa(device.Index), legacyPrefetch: legacyPrefetch, pixelVAETiles: pixelVAETiles}
					break
				}
			}
		}
	case "windows":
		for _, uuid := range uuids {
			if strings.HasPrefix(uuid, "GPU-") {
				devices[uuid] = NativeVideoRuntime{program: program, device: "cuda", visible: uuid, legacyPrefetch: legacyPrefetch, pixelVAETiles: pixelVAETiles}
			}
		}
	}
	return devices, nil
}

func checkVideoMemoryCLI(help string, prefetch bool) (bool, error) {
	if err := requireVideoCLI(help, "native video memory placement", "--params-backend", "--max-vram", "--mmap"); err != nil {
		return false, err
	}
	if !prefetch || strings.Contains(help, "--disable-prefetch") {
		// Releases with automatic segment prefetch accept no opt-in flag.
		return false, nil
	}
	err := requireVideoCLI(help, "native video layer prefetch", "--stream-layers")
	return err == nil, err
}

func (r NativeVideoRuntime) Device() string { return r.device }

func (r NativeVideoRuntime) command(ctx context.Context, args ...string) *exec.Cmd {
	backend := "cpu"
	if r.device != "cpu" {
		// Keep the text encoder in RAM and bound VAE workspace on the GPU.
		logical := r.device + "0"
		backend = "te=cpu,diffusion=" + logical + ",vae=" + logical
		args = append(args, r.wanVAETiling()...)
	}
	return r.commandWithBackend(ctx, backend, args...)
}

func (r NativeVideoRuntime) wanVAETiling() []string {
	size := "16x16"
	if r.pixelVAETiles {
		// Wan's VAE downsamples each spatial axis by eight.
		size = "128x128"
	}
	return []string{"--vae-tiling", "--vae-tile-size", size}
}

// commandWithMemory binds the declared weight placement to the same physical
// device as an already admitted native video command.
func (r NativeVideoRuntime) commandWithMemory(ctx context.Context, memory models.VideoMemoryProfile, leaseVRAMGiB int, args ...string) (*exec.Cmd, error) {
	if r.device != "vulkan" && r.device != "cuda" {
		return nil, errors.New("native video streaming requires an admitted Vulkan or CUDA device")
	}
	if err := memory.Validate(leaseVRAMGiB); err != nil {
		return nil, err
	}
	budget := strconv.FormatFloat(float64(memory.GraphVRAMMiB)/1024, 'f', -1, 64)
	parameters := "disk"
	if memory.ParameterSource == "host_denoiser" {
		parameters = "disk,diffusion=cpu"
	}
	if memory.TextEncoderSource == "host" {
		parameters += ",te=cpu"
	}
	options := []string{"--params-backend", parameters, "--max-vram", budget, "--mmap"}
	if memory.PrefetchLayers && r.legacyPrefetch {
		options = append(options, "--stream-layers")
	}
	logical := r.device + "0"
	command := r.commandWithBackend(ctx, logical+",te=cpu,vae="+logical, append(options, args...)...)
	if memory.DisableVulkanBufferReuse && r.device == "vulkan" {
		command.Env = append(command.Env, "GGML_VK_REUSE_BUFFERS=0")
	}
	return command, nil
}

func (r NativeVideoRuntime) commandWithBackend(ctx context.Context, backend string, args ...string) *exec.Cmd {
	env := append(os.Environ(), "CUDA_VISIBLE_DEVICES=", "GGML_VK_VISIBLE_DEVICES=")
	switch r.device {
	case "vulkan":
		env = append(env, "GGML_VK_VISIBLE_DEVICES="+r.visible)
	case "cuda":
		env = append(env, "CUDA_VISIBLE_DEVICES="+r.visible)
	}
	cmd := exec.CommandContext(ctx, r.program, append([]string{"--backend", backend}, args...)...)
	cmd.Env = modelenv.Apply(env, modelenv.ModeInference)
	return cmd
}

func requireWanCLI(help string) error {
	return requireVideoCLI(help, "Wan", "vid_gen", "--backend", "--output-begin-idx", "--video-frames", "--diffusion-model", "--t5xxl", "--vae")
}

func requireWanModelCLI(help string, model models.Model) error {
	if err := requireWanCLI(help); err != nil {
		return err
	}
	if model.UsesHighNoiseDenoiser() {
		if err := requireVideoCLI(help, "staged diffusion", "--high-noise-diffusion-model", "--high-noise-steps"); err != nil {
			return err
		}
	}
	if profile := model.Runtime.VideoSampling; profile != nil && profile.SeparateGuidancePasses {
		return requireVideoCLI(help, "separate guidance passes", "--batched-cfg")
	}
	return nil
}

func requireVideoCLI(help, model string, flags ...string) error {
	for _, token := range flags {
		if !strings.Contains(help, token) {
			return fmt.Errorf("installed sd host tool lacks %s; install an sd release with %s video support", token, model)
		}
	}
	return nil
}

func validateNativeVideoInputs(threads int, paths ...string) error {
	if threads < 1 || threads > 32 {
		return errors.New("video generation requires an admitted CPU thread count between 1 and 32")
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return errors.New("video weights require absolute installed model paths")
		}
		stat, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() || stat.Size() == 0 {
			return errors.New("invalid installed video model file")
		}
	}
	return nil
}

func runNativeVideo(ctx context.Context, command *exec.Cmd, model string) error {
	var diagnostic processLogTail
	command.Stdout, command.Stderr = &diagnostic, &diagnostic
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s generation: %w: %s", model, err, strings.TrimSpace(string(diagnostic)))
	}
	return nil
}

func wanSamplingArgs(request GenerationRequest, highNoise string, profile *models.VideoSamplingProfile) ([]string, error) {
	if profile == nil {
		if highNoise != "" {
			return nil, errors.New("a second denoiser requires an explicit video sampling profile")
		}
		if request.WanNeedsGPU() {
			return []string{"--cfg-scale", "6", "--flow-shift", "8"}, nil
		}
		return []string{"--cfg-scale", "5", "--flow-shift", "3"}, nil
	}
	if err := profile.Validate(highNoise != ""); err != nil {
		return nil, err
	}
	args := []string{
		"--cfg-scale", strconv.FormatFloat(profile.GuidanceScale, 'f', -1, 64),
		"--flow-shift", strconv.FormatFloat(profile.FlowShift, 'f', -1, 64),
	}
	if highNoise != "" {
		args = append(args, "--high-noise-diffusion-model", highNoise,
			"--high-noise-steps", strconv.Itoa(profile.HighNoiseSteps))
	}
	if profile.SeparateGuidancePasses {
		args = append(args, "--batched-cfg", "off")
	}
	return args, nil
}

// GenerateWan renders a short local prompt-conditioned clip. The caller owns
// model and host capacity admission, output review, and artifact publication.
func (t Tools) GenerateWan(ctx context.Context, runtime NativeVideoRuntime, weights WanWeights, request GenerationRequest, memory *models.VideoMemoryProfile, sampling *models.VideoSamplingProfile, leaseVRAMGiB, threads int, work, output string) (Info, error) {
	if err := request.ValidateWan(); err != nil {
		return Info{}, err
	}
	if request.WanNeedsGPU() && runtime.Device() == "cpu" {
		return Info{}, errors.New("Wan requests above 384×384 or 33 frames need an admitted GPU")
	}
	paths := []string{weights.Diffusion, weights.TextEncoder, weights.VAE}
	if weights.HighNoise != "" {
		paths = append(paths, weights.HighNoise)
	}
	if err := validateNativeVideoInputs(threads, paths...); err != nil {
		return Info{}, err
	}
	samplingArgs, err := wanSamplingArgs(request, weights.HighNoise, sampling)
	if err != nil {
		return Info{}, err
	}
	dir, err := os.MkdirTemp(work, "wan-frames-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(dir)
	args := []string{
		"-M", "vid_gen", "--threads", strconv.Itoa(threads),
		"--diffusion-model", weights.Diffusion, "--t5xxl", weights.TextEncoder, "--vae", weights.VAE,
		"--prompt", request.Prompt, "--negative-prompt", request.NegativePrompt,
		"--seed", strconv.FormatUint(uint64(request.Seed), 10), "--steps", strconv.Itoa(request.Steps),
		"--video-frames", strconv.Itoa(request.Frames), "--fps", strconv.Itoa(request.FPS),
		"-W", strconv.Itoa(request.Width), "-H", strconv.Itoa(request.Height),
		"--sampling-method", "euler", "--fa", "--output-begin-idx", "0", "--output", "frame_%03d.png"}
	args = append(args, samplingArgs...)
	var command *exec.Cmd
	if memory != nil && runtime.Device() != "cpu" {
		args = append(args, runtime.wanVAETiling()...)
		command, err = runtime.commandWithMemory(ctx, *memory, leaseVRAMGiB, args...)
		if err != nil {
			return Info{}, err
		}
	} else {
		command = runtime.command(ctx, args...)
	}
	command.Dir = dir
	if err := runNativeVideo(ctx, command, "Wan"); err != nil {
		return Info{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Info{}, err
	}
	if len(entries) != request.Frames {
		return Info{}, fmt.Errorf("Wan generated %d files, expected %d frames", len(entries), request.Frames)
	}
	return t.encodeFrameSequence(ctx, output, request.FPS, request.Width, request.Height, request.Frames,
		func(ctx context.Context, visit func([]byte) error) error {
			for index := range request.Frames {
				if err := ctx.Err(); err != nil {
					return err
				}
				frame, err := readGeneratedFrame(filepath.Join(dir, fmt.Sprintf("frame_%03d.png", index)), request.Width, request.Height)
				if err != nil {
					return fmt.Errorf("Wan frame %d: %w", index, err)
				}
				if err := visit(frame); err != nil {
					return err
				}
			}
			return nil
		})
}

func readGeneratedFrame(path string, width, height int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	frame, err := io.ReadAll(io.LimitReader(file, maxFrameBytes+1))
	if err != nil {
		return nil, err
	}
	if len(frame) > maxFrameBytes {
		return nil, errors.New("generated frame exceeded the PNG byte limit")
	}
	geometry, err := png.DecodeConfig(bytes.NewReader(frame))
	if err != nil || geometry.Width != width || geometry.Height != height {
		return nil, errors.New("generated PNG does not match requested dimensions")
	}
	return frame, nil
}
