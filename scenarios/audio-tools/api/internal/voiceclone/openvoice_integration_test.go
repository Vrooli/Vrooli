//go:build linux

package voiceclone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// TestIsolatedOpenVoiceConversion joins the approved synthetic fixture, the
// actual Audio Tools domain boundary, and a one-shot network-denied CPU worker.
func TestIsolatedOpenVoiceConversion(t *testing.T) {
	stage := os.Getenv("CONVERSION_TEST_STAGE")
	if stage == "" {
		t.Skip("isolated pinned OpenVoice runtime not staged")
	}
	program, pythonPath := os.Getenv("CONVERSION_TEST_WORKER"), os.Getenv("CONVERSION_TEST_PYTHONPATH")
	if program == "" || pythonPath == "" {
		t.Fatal("isolated test requires explicit worker and Python runtime paths")
	}
	root := t.TempDir()
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "/usr/bin/taskset", append([]string{"-c", "8-11", "/usr/bin/python3", program}, args...)...)
		cmd.Env = []string{
			"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1",
			"PYTHONPATH=" + pythonPath, "CUDA_VISIBLE_DEVICES=", "OMP_NUM_THREADS=4",
			"MKL_NUM_THREADS=4", "OPENBLAS_NUM_THREADS=4", "XDG_CACHE_HOME=" + root + "/cache",
		}
		cmd.Dir, cmd.Stderr, cmd.WaitDelay = root, io.Discard, time.Second
		return cmd
	}

	ctx, cancel := context.WithTimeout(owner("generated-conversion-fixture-owner"), 60*time.Second)
	defer cancel()
	fixture := cappedOutput{limit: 12 + 3*conversionMaxBytes}
	prepare := command(ctx, "--fixture")
	prepare.Stdout = &fixture
	if err := prepare.Run(); err != nil {
		t.Fatalf("generate known stock fixtures: %v", err)
	}
	framed := fixture.buffer.Bytes()
	defer clear(framed)
	if len(framed) < 12 {
		t.Fatal("missing stock fixture header")
	}
	offset := 12
	inputs := [3][]byte{}
	expected := [...]string{
		"780e78653253ccb4f87b11409642ae6d25a2696290fc34912f34bd25a2826945",
		"9846472ecc2e375d2a9429cf54feb2a17a7c1338954eedfef4b5bcfb8771378c",
		"bba0e9c2fd56d6157863251547f85f24ac9c58433cb09289f616dd96836af8f9",
	}
	for index := range inputs {
		size := int(binary.LittleEndian.Uint32(framed[4*index:]))
		if size < conversionMinBytes || size > conversionMaxBytes || offset+size > len(framed) {
			t.Fatal("invalid staged fixture length")
		}
		inputs[index] = framed[offset : offset+size]
		sum := sha256.Sum256(inputs[index])
		if hex.EncodeToString(sum[:]) != expected[index] {
			t.Fatal("stock fixture does not match its pinned canonical PCM")
		}
		offset += size
	}
	if offset != len(framed) {
		t.Fatal("unexpected trailing fixture bytes")
	}
	newRequest := func() ConversionRequest {
		return syntheticRequest(bytes.Clone(inputs[0]), bytes.Clone(inputs[1]), bytes.Clone(inputs[2]))
	}
	req := newRequest()
	var calls int
	var elapsed time.Duration
	var rssMiB float64
	service := conversionService(t, ctx, func(ctx context.Context, source, sourceRef, targetRef []byte, maximum int) ([]byte, error) {
		calls++
		frame := make([]byte, 12)
		for index, size := range []int{len(source), len(sourceRef), len(targetRef)} {
			binary.LittleEndian.PutUint32(frame[4*index:], uint32(size))
		}
		cmd := command(ctx, "--stage", stage, "--max-samples", strconv.Itoa(maximum))
		out := cappedOutput{limit: 2 * maximum}
		cmd.Stdin = io.MultiReader(bytes.NewReader(frame), bytes.NewReader(source),
			bytes.NewReader(sourceRef), bytes.NewReader(targetRef))
		cmd.Stdout = &out
		start := time.Now()
		err := cmd.Run()
		elapsed = time.Since(start)
		if cmd.ProcessState != nil {
			rssMiB = float64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss) / 1024
		}
		if err != nil {
			t.Logf("isolated converter failed: %v", err)
		}
		return out.buffer.Bytes(), err
	}, req.Scope)

	approval, err := service.ApproveSynthetic(ctx, req.Scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, choose := range []func(ConversionRequest) []byte{
		func(req ConversionRequest) []byte { return req.SourcePCM },
		func(req ConversionRequest) []byte { return req.SourceReferencePCM },
		func(req ConversionRequest) []byte { return req.TargetReferencePCM },
	} {
		mutated := newRequest()
		mutated.Receipt = approval.Token
		choose(mutated)[0] ^= 1
		if result, err := service.Execute(ctx, mutated); result != nil || !errors.Is(err, ErrConsent) || calls != 0 {
			t.Fatalf("modified binding dispatched: %v", err)
		}
		wiped(t, choose(mutated))
	}
	req.Receipt = approval.Token
	started := time.Now()
	wav, err := service.Execute(ctx, req)
	if len(wav) <= 44 || err != nil || calls != 1 {
		t.Fatalf("real conversion failed: bytes=%d calls=%d error=%v", len(wav), calls, err)
	}
	defer clear(wav)
	wiped(t, req.SourcePCM)
	wiped(t, req.SourceReferencePCM)
	wiped(t, req.TargetReferencePCM)
	pcm := wav[44:]
	if binary.LittleEndian.Uint32(wav[24:]) != ConversionSampleRate ||
		binary.LittleEndian.Uint32(wav[40:]) != uint32(len(pcm)) {
		t.Fatal("invalid WAV from real isolated conversion")
	}
	var peak, sum float64
	for offset := 0; offset < len(pcm); offset += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(pcm[offset:]))) / 32768
		peak = max(peak, math.Abs(sample))
		sum += sample * sample
	}
	delta := len(pcm)/2 - len(inputs[0])/2
	if delta < -conversionHop || delta > conversionHop || peak < .015 || peak >= 1 {
		t.Fatal("conversion was silent, clipped, or outside the source window")
	}
	t.Logf("input_samples=%d output_samples=%d delta_samples=%d peak=%.4f rms=%.4f end_to_end=%s worker=%s peak_rss_mib=%.1f",
		len(inputs[0])/2, len(pcm)/2, delta, peak, math.Sqrt(sum/float64(len(pcm)/2)),
		time.Since(started).Round(time.Millisecond), elapsed.Round(time.Millisecond), rssMiB)
	if output := os.Getenv("CONVERSION_TEST_OUTPUT"); output != "" {
		if err := os.WriteFile(output, wav, 0600); err != nil {
			t.Fatal(err)
		}
	}
	replay := newRequest()
	replay.Receipt = approval.Token
	if result, err := service.Execute(ctx, replay); result != nil || !errors.Is(err, ErrConsent) || calls != 1 {
		t.Fatalf("spent approval dispatched: %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("worker left filesystem state: entries=%d error=%v", len(entries), err)
	}
}
