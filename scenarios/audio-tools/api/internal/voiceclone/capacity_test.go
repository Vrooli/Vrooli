package voiceclone

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
)

type workerBroker struct {
	deny             bool
	starts, releases int
	work             capacity.Work
}

func (b *workerBroker) Admit(_ context.Context, w capacity.Work) (capacity.RenewableLease, capacity.Verdict, error) {
	b.starts++
	b.work = w
	if b.deny {
		return nil, capacity.Verdict{Kind: "deny"}, nil
	}
	return b, capacity.Verdict{Kind: "grant"}, nil
}
func (*workerBroker) ActiveClaims(context.Context, string) ([]capacity.ClaimInfo, error) {
	panic("unexpected lookup")
}
func (*workerBroker) Close() error                    { return nil }
func (*workerBroker) Identity() capacity.GPUIdentity  { return capacity.GPUIdentity{UUID: "GPU-test"} }
func (*workerBroker) Heartbeat(context.Context) error { return nil }
func (b *workerBroker) Release(context.Context) error { b.releases++; return nil }

func TestWorkerCapacityLifetime(t *testing.T) {
	root := t.TempDir()
	worker := filepath.Join(root, "stub")
	marker := filepath.Join(root, "seen")
	t.Setenv("SEEN", marker)
	if err := os.WriteFile(worker, []byte(`#!/bin/sh
while read -r line; do
echo "$CUDA_VISIBLE_DEVICES" > "$SEEN"
echo '{}'
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "model.safetensors"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	engine := NewQwenEngine(Config{ModelDir: root, QwenPython: worker, CloneTimeout: 2 * time.Second})
	defer engine.Close()
	b := &workerBroker{deny: true}
	engine.broker = b
	req := CloneRequest{Text: "Worker dispatch test."}
	if _, err := engine.Synthesize(context.Background(), req); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("worker started without capacity")
	}
	b.deny = false
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		_, err := engine.Synthesize(ctx, req)
		cancel()
		if !errors.Is(err, ErrEngineFailed) {
			t.Fatalf("expected stub response, got %v", err)
		}
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "GPU-test\n" {
		t.Fatalf("wrong device %s %v", got, err)
	}
	if b.starts != 2 || b.releases != 0 || b.work.Demand.VRAMBytes == 0 {
		t.Fatalf("worker reservation %+v", b)
	}
	if err := engine.Close(); err != nil || b.releases != 1 {
		t.Fatalf("release count %d: %v", b.releases, err)
	}
}

func TestWorkerReleasesAfterExitAndCancellation(t *testing.T) {
	for name, script := range map[string]string{"exit": "exit 1", "cancel": "read -r again"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			worker := filepath.Join(root, "stub")
			marker := filepath.Join(root, "seen")
			t.Setenv("SEEN", marker)
			if err := os.WriteFile(worker, []byte("#!/bin/sh\nread -r line\necho ready > \"$SEEN\"\n"+script+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "model.safetensors"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			engine := NewQwenEngine(Config{ModelDir: root, QwenPython: worker, CloneTimeout: 3 * time.Second})
			defer engine.Close()
			b := &workerBroker{}
			engine.broker = b
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := engine.Synthesize(ctx, CloneRequest{Text: "Worker lifetime test."}); done <- err }()
			if name == "cancel" {
				deadline := time.Now().Add(2 * time.Second)
				for {
					if _, err := os.Stat(marker); err == nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("worker not ready")
					}
					time.Sleep(time.Millisecond)
				}
				cancel()
			}
			err := <-done
			if name == "cancel" {
				if !errors.Is(err, context.Canceled) || b.starts != 1 {
					t.Fatalf("starts=%d err=%v", b.starts, err)
				}
			} else if !errors.Is(err, ErrEngineFailed) || b.starts != 2 {
				t.Fatalf("starts=%d err=%v", b.starts, err)
			}
			if b.starts != b.releases || engine.cmd != nil {
				t.Fatalf("unfinished worker: %+v", b)
			}
		})
	}
}

func TestExtractionDemand(t *testing.T) {
	short := extractionDemand(16000*3*2 + 44)
	full := extractionDemand(48000*120*2 + 44)
	if short.CPUMilli != 2000 || full.CPUMilli != 2000 || short.VRAMBytes != 0 || full.VRAMBytes != 0 {
		t.Fatalf("expected two CPU threads only: %+v %+v", short, full)
	}
	if short.RAMBytes < 256<<20 || short.RAMBytes >= 512<<20 || full.RAMBytes < 1024<<20 || full.RAMBytes > 2048<<20 || full != extractionDemand(48<<20) {
		t.Fatalf("unexpected worker memory envelope: %+v %+v", short, full)
	}
}
