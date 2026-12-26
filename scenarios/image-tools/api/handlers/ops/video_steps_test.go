package ops

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	testdb "github.com/vrooli/api-core/databasetest"

	"image-tools/internal/access"
	"image-tools/internal/ai"
	"image-tools/internal/jobrunner"
	"image-tools/internal/jobs"
	"image-tools/internal/opid"
	"image-tools/internal/safety"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

func TestClipToStillToEditUsesOneRevision(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	ctx = access.WithOwner(ctx, "testing-clips")
	root := t.TempDir()
	path := filepath.Join(root, "source.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x120:r=10", "-t", "1", "-c:v", "libx264", "-threads:v", "1", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	renderClipRevision(t, src, []steps.Step{
		{ID: "cut", Tool: video.EditOperation, Params: map[string]any{"start_ms": 100, "end_ms": 900, "fps": 10}},
		{ID: "frame", Tool: video.StillsOperation, Params: map[string]any{"timestamps_ms": []int{0}}},
		{ID: "light", Tool: opid.Adjust, Params: map[string]any{"brightness": 4}},
	})
}

func renderClipRevision(t *testing.T, src []byte, stages []steps.Step) []jobs.Job {
	t.Helper()
	ctx, cancel := context.WithTimeout(access.WithOwner(t.Context(), "testing-clips"), 45*time.Second)
	defer cancel()
	root := t.TempDir()
	store := storage.NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(ctx, safety.Schema()+jobs.Schema()+steps.Schema()); err != nil {
		t.Fatal(err)
	}
	gate := safety.NewGate(safety.TierPublic)
	gate.SetMinorReviewer(syntheticClipReviewer{})
	d := &safety.Decisions{DB: db, Blobs: store, Gate: gate, ModelFacts: func(context.Context, string) (safety.Artifact, error) {
		return safety.Artifact{Run: "yes", Sell: "ask", Host: "ask"}, nil
	}}
	ctx = safety.WithDecisions(ctx, d)
	store.BeforeWrite, store.BeforeRead = d.BeginBlob, d.ReadBlob
	dispatcher := jobrunner.New()
	dispatcher.Decisions = d
	modeled := &ModeledClips{Gate: gate, Engine: syntheticMotion{}, Profiles: map[string]ai.ClipModelProfile{
		video.AnimateOperation: {ModelID: "synthetic-motion"}, video.ContinueOperation: {ModelID: "synthetic-motion"},
	}}
	RegisterVideoRunner(dispatcher, store, &statelessVideoDisk{}, gate, modeled, nil)
	queue := jobs.New(db, jobs.Config{Runner: dispatcher.Run, Admit: dispatcher.Admit})
	if err := queue.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	e := steps.Engine{DB: db, Jobs: queue, Blobs: store, Guard: storage.DefaultGuard(), Lifetime: ctx, Video: ClipSteps(queue, store, modeled), VideoModel: func(operation string) string { return modeled.Profiles[operation].ModelID }}
	asset, err := e.Upload(ctx, bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}

	p, err := e.Edit(ctx, "", steps.Input{InputRef: asset.Ref, Steps: stages})
	if err != nil {
		t.Fatal(err)
	}
	p, err = e.Render(ctx, p.ID, p.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	for p.Status == "running" {
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		p, err = e.Get(ctx, p.ID, p.Revision)
		if err != nil {
			t.Fatal(err)
		}
	}
	if p.Status != "completed" || p.ResultRef == "" || p.ResultRef != p.Steps[len(stages)-1].ResultRef || len(p.Versions) != 1 {
		t.Fatalf("clip render: %s %s", p.Status, p.Error)
	}
	var finished []jobs.Job
	for _, stage := range p.Steps {
		if _, err := queue.Get(access.WithOwner(ctx, "another-editor"), stage.JobID); err == nil {
			t.Fatal("stage visible to another owner")
		}
		if other, _, err := store.Get(access.WithOwner(ctx, "another-editor"), stage.ResultRef); err == nil {
			other.Close()
			t.Fatal("result visible to another owner")
		}
		job, err := queue.Get(ctx, stage.JobID)
		if err != nil || job.ResultRef != stage.ResultRef || job.State != jobs.StateSucceeded || job.Meta["decision_id"] == "" {
			t.Fatalf("stage %s: %s %+v %v", stage.ID, job.State, job.Meta, err)
		}
		finished = append(finished, job)
	}
	return finished
}

func TestConditionedClipRevisionReviewsSourceAndResult(t *testing.T) {
	if _, err := video.Discover(); err != nil {
		t.Skip(err)
	}
	params := map[string]any{"prompt": "move the square", "fps": 8, "consent_affirmed": true}
	finished := renderClipRevision(t, pngBytes(t, 128, 128), []steps.Step{
		{ID: "animate", Tool: video.AnimateOperation, Params: params},
		{ID: "extend", Tool: video.ContinueOperation, Params: params},
	})
	for i, want := range [][2]string{{"1", "25"}, {"25", "41"}} {
		m := finished[i].Meta
		if m["source_review_frames"] != want[0] || m["output_review_frames"] != want[1] || m["frames"] != want[1] {
			t.Fatalf("step %d expected %s -> %s reviewed frames, got %v", i, want[0], want[1], m)
		}
	}
}

type syntheticMotion struct{ echoFaceEngine }

func (syntheticMotion) ClipModelWorker(_ context.Context, _ string, still string, _ ai.ClipWorkerParams) (func(context.Context) *exec.Cmd, error) {
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConditionedClipWorker$")
		cmd.Env = append(os.Environ(), "IMAGE_TOOLS_TEST_MOTION=1", "IMAGE_TOOLS_TEST_FRAME="+still)
		return cmd
	}, nil
}

// The model double exchanges real PNG packets. The scheduler, review,
// workspace, decoder and encoder all run against private fixture media.
func TestConditionedClipWorker(t *testing.T) {
	if os.Getenv("IMAGE_TOOLS_TEST_MOTION") != "1" {
		return
	}
	still := os.Getenv("IMAGE_TOOLS_TEST_FRAME")
	var header [4]byte
	var frame []byte
	count := 16
	if still != "" {
		var err error
		frame, err = os.ReadFile(still)
		if err != nil {
			os.Exit(1)
		}
		count = 25
	} else {
		for range 9 {
			if _, err := io.ReadFull(os.Stdin, header[:]); err != nil {
				os.Exit(2)
			}
			n := binary.BigEndian.Uint32(header[:])
			if n == 0 || n > 1<<20 {
				os.Exit(3)
			}
			frame = make([]byte, n)
			if _, err := io.ReadFull(os.Stdin, frame); err != nil {
				os.Exit(4)
			}
		}
	}
	binary.BigEndian.PutUint32(header[:], uint32(len(frame)))
	for range count {
		if _, err := os.Stdout.Write(header[:]); err != nil {
			os.Exit(5)
		}
		if _, err := os.Stdout.Write(frame); err != nil {
			os.Exit(6)
		}
	}
	os.Exit(0)
}
