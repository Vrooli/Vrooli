package video

import (
	"context"
	"fmt"
	"image-tools/internal/models"
	"io"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNativeVideoProgressStreamsBeforeExit(t *testing.T) {
	if os.Getenv("IMAGE_TOOLS_PROGRESS_HELPER") == "1" {
		fmt.Print("|===| 1/4 - 2.0s/it\r")
		_, _ = io.ReadAll(os.Stdin)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	updates := make(chan string, 1)
	ctx = WithNativeProgress(ctx, func(message string) { updates <- message })
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeVideoProgressStreamsBeforeExit$")
	command.Env = append(os.Environ(), "IMAGE_TOOLS_PROGRESS_HELPER=1")
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- runNativeVideo(ctx, command, "test") }()
	select {
	case got := <-updates:
		if got != "sampling step 1/4" {
			t.Fatalf("progress = %q", got)
		}
	case <-ctx.Done():
		t.Fatal("no progress before child exit")
	}
	_ = stdin.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNativeVideoLogReportsSamplerStepsAndRetainsFailureTail(t *testing.T) {
	var messages []string
	log := &nativeVideoLog{report: func(s string) { messages = append(messages, s) }}
	for _, part := range []string{"loading |###| 1/1 - 20MB/s\r|===", "| 1/4 - 3.2s/it\r", strings.Repeat("x", 5000), "\n|####| 4/4 - 1.0it/s"} {
		_, _ = log.Write([]byte(part))
	}
	log.flush()
	if want := []string{"sampling step 1/4", "sampling step 4/4"}; !reflect.DeepEqual(messages, want) {
		t.Fatalf("messages = %v, want %v", messages, want)
	}
	if len(log.tail) > 4096 || !strings.Contains(string(log.tail), "4/4") {
		t.Fatalf("diagnostic tail invalid: length=%d", len(log.tail))
	}
}

func TestNativeProcessTiming(t *testing.T) {
	if os.Getenv("IMAGE_TOOLS_TIMING_HELPER") == "1" {
		return
	}
	var timing NativeProcessTiming
	ctx := WithNativeProcessTiming(context.Background(), &timing)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeProcessTiming$")
	command.Env = append(os.Environ(), "IMAGE_TOOLS_TIMING_HELPER=1")
	if err := runNativeVideo(ctx, command, "test"); err != nil {
		t.Fatal(err)
	}
	if !timing.Recorded || timing.Elapsed <= 0 || timing.UserCPU < 0 || timing.SystemCPU < 0 {
		t.Fatalf("invalid native process timing: %+v", timing)
	}
	if runtime.GOOS == "linux" && (!timing.PeakRSSMeasured || timing.PeakRSSBytes <= 0) {
		t.Fatalf("native worker RSS missing: %+v", timing)
	}
	var absent NativeProcessTiming
	bad := exec.CommandContext(WithNativeProcessTiming(context.Background(), &absent), "this-program-does-not-exist-image-tools")
	if err := runNativeVideo(WithNativeProcessTiming(context.Background(), &absent), bad, "test"); err == nil || absent.Recorded {
		t.Fatalf("failed startup recorded timing: %+v err=%v", absent, err)
	}
}

func TestWanModelLimitsRequireExplicitBoundedProfile(t *testing.T) {
	r := GenerationRequest{Prompt: "a moving teapot", Width: 832, Height: 480, Frames: 81, FPS: 24, Steps: 50}
	if err := r.ValidateWan(); err == nil {
		t.Fatal("legacy limits accepted an extended workload")
	}
	limits := &models.VideoGenerationLimits{MaxFrames: 81, MaxSteps: 50}
	if err := r.ValidateWanWithLimits(limits); err != nil {
		t.Fatal(err)
	}
	if !r.WanNeedsGPU() {
		t.Fatal("extended workload must require GPU")
	}
	for _, bad := range []models.VideoGenerationLimits{{MaxFrames: 85, MaxSteps: 50}, {MaxFrames: 81, MaxSteps: 51}, {MaxFrames: 80, MaxSteps: 50}} {
		if err := r.ValidateWanWithLimits(&bad); err == nil {
			t.Fatalf("accepted invalid limits %+v", bad)
		}
	}
	r.Frames = 33
	if !r.WanNeedsGPU() {
		t.Fatal("extended steps must require GPU even for a small clip")
	}
}

func TestGenerationScratchAccountsForAllIntermediateFrames(t *testing.T) {
	for _, count := range []int{1, 49, 81, 121} {
		bytes, err := (GenerationRequest{Frames: count}).ScratchBytes()
		if err != nil || bytes != int64(count)*int64(maxFrameBytes) {
			t.Fatalf("frames=%d scratch=%d err=%v", count, bytes, err)
		}
	}
	for _, count := range []int{0, -1, 122, int(^uint(0) >> 1)} {
		if _, err := (GenerationRequest{Frames: count}).ScratchBytes(); err == nil {
			t.Fatalf("accepted frame count %d", count)
		}
	}
}

func TestGenerationRequestRejectsUnsupportedGeometryAndFrameCounts(t *testing.T) {
	valid := GenerationRequest{Prompt: "a boat on a blue pond", Width: 256, Height: 160, Frames: 17, FPS: 8, Steps: 12}
	if err := valid.ValidateWan(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []GenerationRequest{
		{Prompt: valid.Prompt, Width: 255, Height: 160, Frames: 17, FPS: 8, Steps: 12},
		{Prompt: valid.Prompt, Width: 256, Height: 160, Frames: 16, FPS: 8, Steps: 12},
		{Prompt: " ", Width: 256, Height: 160, Frames: 17, FPS: 8, Steps: 12},
	} {
		if err := invalid.ValidateWan(); err == nil {
			t.Fatalf("accepted invalid request: %+v", invalid)
		}
	}
}

func TestWanNativeProfileAdmissionBoundary(t *testing.T) {
	preview := GenerationRequest{Prompt: "An orange paper boat", Width: 384, Height: 384, Frames: 33, FPS: 8, Steps: 12}
	native := GenerationRequest{Prompt: preview.Prompt, Width: 832, Height: 480, Frames: 49, FPS: 16, Steps: 30}
	for _, request := range []GenerationRequest{preview, native} {
		if err := request.ValidateWan(); err != nil {
			t.Fatalf("%dx%d: %v", request.Width, request.Height, err)
		}
	}
	if preview.WanNeedsGPU() || !native.WanNeedsGPU() {
		t.Fatal("preview must permit CPU fallback and native video must require GPU admission")
	}
	native.Height = 496
	if err := native.ValidateWan(); err == nil {
		t.Fatal("accepted a request above the qualified 480p area")
	}
}

func TestLTXParametersUseQualifiedCanvasAndAudioCadence(t *testing.T) {
	valid := GenerationRequest{Prompt: "A cyclist passes by", Width: 640, Height: 384, Frames: 49, FPS: 24, Steps: 8}
	if err := valid.ValidateLTX(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []GenerationRequest{
		{Prompt: valid.Prompt, Width: 832, Height: 480, Frames: 49, FPS: 24, Steps: 8},
		{Prompt: valid.Prompt, Width: 640, Height: 384, Frames: 45, FPS: 24, Steps: 8},
		{Prompt: valid.Prompt, Width: 640, Height: 384, Frames: 49, FPS: 16, Steps: 8},
		{Prompt: valid.Prompt, NegativePrompt: "cuts", Width: 640, Height: 384, Frames: 49, FPS: 24, Steps: 8},
	} {
		if err := invalid.ValidateLTX(); err == nil {
			t.Errorf("accepted parameters outside the LTX profile: %+v", invalid)
		}
	}
}
