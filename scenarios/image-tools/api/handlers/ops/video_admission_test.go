package ops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"image-tools/internal/ai"
	"image-tools/internal/capacity"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/video"
)

func TestVideoExecutionTimeoutIncludesFullFrameReview(t *testing.T) {
	for _, tc := range []struct {
		operation    string
		slow, review bool
		want         int
	}{
		{video.EditOperation, false, false, 300}, {video.EditOperation, true, false, 900},
		{video.EditOperation, false, true, videoReviewedTimeoutSeconds}, {video.EditOperation, true, true, videoReviewedTimeoutSeconds},
		{video.DeblurOperation, true, false, videoReviewedTimeoutSeconds},
	} {
		if got := videoExecutionTimeout(tc.operation, tc.slow, tc.review); got != tc.want {
			t.Fatalf("operation=%s slow=%t review=%t: got %d, want %d", tc.operation, tc.slow, tc.review, got, tc.want)
		}
	}
}

func TestVideoReviewRAMEstimate(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    int64
		invalid bool
	}{
		{"", 2 << 30, false}, {"4096", 4 << 30, false}, {"255", 0, true}, {"65537", 0, true}, {"bad", 0, true},
	} {
		got, err := VideoReviewRAMBytes(tc.raw)
		if (err != nil) != tc.invalid || got != tc.want {
			t.Fatalf("%q: got %d, err %v", tc.raw, got, err)
		}
	}
}

type reviewBudgetEngine struct {
	echoFaceEngine
	options ai.ClipModelOptions
}

func (e *reviewBudgetEngine) AdmitClipModel(ctx context.Context, _ jobs.Job, _ ai.ClipModelProfile, options ai.ClipModelOptions) (jobs.Admission, error) {
	e.options = options
	return jobs.Admission{Context: ctx}, nil
}

func TestModeledVideoReviewBudgetFollowsPolicy(t *testing.T) {
	for _, tc := range []struct {
		tier safety.Tier
		want int64
	}{{safety.TierPublic, 2 << 30}, {safety.TierLocal, 0}} {
		engine := &reviewBudgetEngine{}
		clips := ModeledClips{Engine: engine, Gate: safety.NewGate(tc.tier, nil), ReviewRAMBytes: 2 << 30,
			Profiles: map[string]ai.ClipModelProfile{video.DeblurOperation: {ModelID: "nafnet"}}}
		payload, err := json.Marshal(videoPayload{Deblur: &video.DeblurRequest{FPS: 8}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := clips.admit(context.Background(), jobs.Job{Operation: video.DeblurOperation, Payload: payload}); err != nil {
			t.Fatal(err)
		}
		if engine.options.ReviewRAMBytes != tc.want {
			t.Fatalf("tier=%s got review RAM=%d want=%d", tc.tier, engine.options.ReviewRAMBytes, tc.want)
		}
	}
}

func TestModeledVideoAdmissionHonorsMaintenanceBeforeProvisioning(t *testing.T) {
	now := time.Now()
	body, err := json.Marshal(map[string]time.Time{"start": now.Add(-time.Minute), "end": now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "compute-window.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	clips := ModeledClips{MaintenanceFile: path}
	_, err = clips.admit(context.Background(), jobs.Job{Operation: video.GenerateOperation})
	if !errors.Is(err, jobs.ErrCapacityBusy) || !strings.Contains(err.Error(), "maintenance: paused until") {
		t.Fatalf("admission did not defer before starting model work: %v", err)
	}
}

type reviewAdmissionEngine struct {
	echoFaceEngine
	calls    int
	releases int
}

func (e *reviewAdmissionEngine) AdmitVideoReview(ctx context.Context, _ jobs.Job) (jobs.Admission, error) {
	e.calls++
	return jobs.Admission{Context: ctx, ReleaseRetryable: true, Release: func(context.Context) error { e.releases++; return nil }}, nil
}
func TestVideoReviewAdmissionWrapsStandardJobsAndKeepsDefaultAdmission(t *testing.T) {
	engine := &reviewAdmissionEngine{}
	gate := safety.NewGate(safety.TierPublic, nil)
	defaults := 0
	dispatcher := jobrunner.New(func(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
		defaults++
		ram, cpu := capacity.ApplyResourceFloor(ctx, 0, 0)
		if gate.Policy().RequiresMinorReview(job.Operation) {
			if ram != 3<<30 || cpu <= 0 {
				t.Fatalf("%s reviewer floor RAM=%d CPU=%d", job.Operation, ram, cpu)
			}
		} else if ram != 0 || cpu != 0 {
			t.Fatalf("%s has unexpected floor RAM=%d CPU=%d", job.Operation, ram, cpu)
		}
		return jobs.Admission{Context: ctx}, nil
	})
	RegisterVideoRunner(dispatcher, nil, nil, gate, &ModeledClips{Engine: engine, Gate: gate}, nil)
	for _, op := range []string{video.EditOperation, video.JoinOperation, video.AssembleOperation, video.StillsOperation, video.AnalyzeOperation, video.AnimationOperation} {
		admission, err := dispatcher.Admit(context.Background(), jobs.Job{Operation: op})
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if admission.Release != nil {
			if err := admission.Release(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if engine.calls != 5 || engine.releases != 5 || defaults != 6 {
		t.Fatalf("review=%d releases=%d default=%d", engine.calls, engine.releases, defaults)
	}
}

func TestModeledRetryDoesNotOverwritePartialOutput(t *testing.T) {
	output := filepath.Join(t.TempDir(), "partial.mp4")
	calls := 0
	failure := errors.New("CUDA out of memory")
	_, retried, err := renderModeledClipWithFallback(context.Background(), output, func(context.Context) (video.Info, error) {
		calls++
		if writeErr := os.WriteFile(output, []byte("partial"), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		return video.Info{}, failure
	})
	if retried || calls != 1 || !errors.Is(err, failure) {
		t.Fatalf("retry=%t calls=%d err=%v", retried, calls, err)
	}
	if b, err := os.ReadFile(output); err != nil || string(b) != "partial" {
		t.Fatalf("partial was unexpectedly altered: %q %v", b, err)
	}
}

func TestModeledRetryRendersAgainOnlyAfterCleanupAndReleasesDevice(t *testing.T) {
	type contextKey struct{}
	output := filepath.Join(t.TempDir(), "output.mp4")
	failure := errors.New("CUDA out of memory")
	calls, releases := 0, 0
	info, retried, err := renderModeledClipWithRetry(context.Background(), output, func(ctx context.Context) (video.Info, error) {
		calls++
		if calls == 1 {
			return video.Info{}, failure
		}
		if ctx.Value(contextKey{}) != "cpu" || releases != 1 {
			t.Fatal("retry started before GPU release or without CPU context")
		}
		return video.Info{Frames: 12}, nil
	}, func(ctx context.Context, err error) (context.Context, bool, error) {
		if !errors.Is(err, failure) {
			t.Fatal(err)
		}
		releases++
		return context.WithValue(ctx, contextKey{}, "cpu"), true, nil
	})
	if err != nil || !retried || calls != 2 || info.Frames != 12 {
		t.Fatalf("info=%+v retried=%t calls=%d err=%v", info, retried, calls, err)
	}
}

func TestModeledRetryRefusesUnverifiedScratchCleanup(t *testing.T) {
	output := filepath.Join(t.TempDir(), "output.mp4")
	failure := errors.Join(errors.New("CUDA out of memory"), video.ErrFrameCleanup)
	calls := 0
	_, retried, err := renderModeledClipWithRetry(context.Background(), output, func(context.Context) (video.Info, error) { return video.Info{}, failure }, func(ctx context.Context, err error) (context.Context, bool, error) { calls++; return ctx, true, nil })
	if retried || calls != 0 || !errors.Is(err, video.ErrFrameCleanup) {
		t.Fatalf("retried=%t calls=%d err=%v", retried, calls, err)
	}
}
