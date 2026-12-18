//go:build linux

package voiceclone

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

type cappedOutput struct {
	buffer bytes.Buffer
	limit  int
}

func (out *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > out.limit-out.buffer.Len() {
		return 0, ErrInference
	}
	return out.buffer.Write(p)
}

// The opt-in canary composes the actual boundary with a short-lived CPU
// worker from the research receipt. It does not register the engine or its
// artifacts in the running scenario.
func TestIsolatedSoproAudition(t *testing.T) {
	python := os.Getenv("CLONE_TEST_PYTHON")
	if python == "" {
		t.Skip("isolated pinned Sopro runtime not staged")
	}
	root, program, model := t.TempDir(), os.Getenv("CLONE_TEST_WORKER"), os.Getenv("CLONE_TEST_MODEL")
	if program == "" || model == "" {
		t.Fatal("isolated test requires explicit worker and model paths")
	}
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "/usr/bin/taskset", append([]string{"-c", "8-9", python, program}, args...)...)
		cmd.Env = []string{
			"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1",
			"HF_HUB_OFFLINE=1", "HF_HUB_DISABLE_IMPLICIT_TOKEN=1", "HF_HUB_DISABLE_TELEMETRY=1",
			"HF_HOME=" + root + "/hf", "CUDA_VISIBLE_DEVICES=", "OMP_NUM_THREADS=2", "MKL_NUM_THREADS=2",
			"OPENBLAS_NUM_THREADS=2",
		}
		cmd.Dir = root
		cmd.WaitDelay = time.Second
		return cmd
	}
	ctx, cancel := context.WithTimeout(owner("generated-fixture-owner"), 60*time.Second)
	defer cancel()
	ref := cappedOutput{limit: maxReferenceBytes}
	generate := command(ctx, "--fixture")
	generate.Stdout = &ref
	fixtureStderr := cappedOutput{limit: 4096}
	generate.Stderr = &fixtureStderr
	if err := generate.Run(); err != nil {
		t.Fatalf("generate local formant fixture: %v: %s", err, fixtureStderr.buffer.String())
	}
	defer clear(ref.buffer.Bytes())
	t.Logf("reference_seconds=%.3f", float64(ref.buffer.Len())/float64(SampleRate*2))
	var calls int
	var rssMiB float64
	var nativeTime time.Duration
	s := service(t, func(ctx context.Context, text string, pcm []byte, maxSamples int) ([]byte, error) {
		calls++
		cmd := command(ctx, "--model", model, "--max-samples", strconv.Itoa(maxSamples))
		frame := make([]byte, 4)
		binary.LittleEndian.PutUint32(frame, uint32(len(text)))
		cmd.Stdin = io.MultiReader(bytes.NewReader(frame), bytes.NewBufferString(text), bytes.NewReader(pcm))
		out := cappedOutput{limit: maxSamples * 2}
		cmd.Stdout, cmd.Stderr = &out, io.Discard
		started := time.Now()
		err := cmd.Run()
		nativeTime = time.Since(started)
		if cmd.ProcessState != nil {
			rssMiB = float64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss) / 1024
		}
		if err != nil {
			t.Logf("isolated worker failed: %v", err)
		}
		return out.buffer.Bytes(), err
	})

	req := request(bytes.Clone(ref.buffer.Bytes()))
	req.ReferenceID = "formant-fixture"
	req.Text = "Please leave the blue lantern beside the wooden gate."
	token := approve(t, s, ctx, req)
	req.Receipt = token.Token
	req.ReferencePCM[0] ^= 1
	if wav, err := s.Execute(ctx, req); wav != nil || !errors.Is(err, ErrConsent) || calls != 0 {
		t.Fatalf("different source bytes unexpectedly dispatched: %v", err)
	}
	wiped(t, req.ReferencePCM)

	req.ReferencePCM = bytes.Clone(ref.buffer.Bytes())
	started := time.Now()
	wav, err := s.Execute(ctx, req)
	if len(wav) < 44 || err != nil || calls != 1 {
		t.Fatalf("real CPU product boundary: bytes=%d calls=%d error=%v", len(wav), calls, err)
	}
	defer clear(wav)
	wiped(t, req.ReferencePCM)
	stream := wav[44:]
	if binary.LittleEndian.Uint32(wav[40:44]) != uint32(len(stream)) ||
		binary.LittleEndian.Uint32(wav[24:28]) != SampleRate {
		t.Fatal("invalid completed WAV format")
	}
	var peak, sum float64
	for offset := 0; offset < len(stream); offset += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(stream[offset:offset+2]))) / 32768
		peak = max(peak, math.Abs(sample))
		sum += sample * sample
	}
	seconds := float64(len(stream)) / (SampleRate * 2)
	if seconds < .5 || seconds > 7 || peak < .015 || peak >= 1 {
		t.Fatal("real CPU output was silent, clipped, or out of duration bounds")
	}
	t.Logf("wav_bytes=%d output_seconds=%.3f peak=%.4f rms=%.4f elapsed=%s worker_wall=%s worker_peak_rss_mib=%.1f",
		len(wav), seconds, peak, math.Sqrt(sum/float64(len(stream)/2)), time.Since(started).Round(time.Millisecond),
		nativeTime.Round(time.Millisecond), rssMiB)

	req.ReferencePCM = bytes.Clone(ref.buffer.Bytes())
	if wav, err := s.Execute(ctx, req); wav != nil || !errors.Is(err, ErrConsent) || calls != 1 {
		t.Fatalf("spent receipt unexpectedly dispatched: %v", err)
	}
	wiped(t, req.ReferencePCM)
	req.ReferencePCM = bytes.Clone(ref.buffer.Bytes())
	req.Receipt = approve(t, s, ctx, req).Token
	if err := s.Revoke(ctx, req.Receipt); err != nil {
		t.Fatal(err)
	}
	if wav, err := s.Execute(ctx, req); wav != nil || !errors.Is(err, ErrConsent) || calls != 1 {
		t.Fatalf("revoked receipt unexpectedly dispatched: %v", err)
	}
	wiped(t, req.ReferencePCM)
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal(fmt.Errorf("isolated worker left filesystem state: entries=%d error=%w", len(entries), err))
	}
}
