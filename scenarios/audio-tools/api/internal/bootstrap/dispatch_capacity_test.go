package bootstrap

import (
	c "audio-tools/internal/capabilities"
	"audio-tools/internal/tts"
	"audio-tools/internal/voiceclone"
	"context"
	cap "github.com/vrooli/vrooli/packages/capacity"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type capacityLiveStub struct{}

func (capacityLiveStub) Check(context.Context) (c.Status, string) { return c.StatusAvailable, "stub" }
func TestUnavailableCapacityStopsDispatch(t *testing.T) {
	root := t.TempDir()
	for _, k := range []string{"HOME", "VROOLI_HOME", "TMPDIR"} {
		t.Setenv(k, root)
	}
	ctx := t.Context()
	b, err := cap.NewBroker(ctx, "")
	if err == nil {
		b.Close()
		t.Fatal("implicit broker available")
	}
	t.Log("implicit broker refused", err)
	t.Run("extract", func(t *testing.T) {
		worker := filepath.Join(root, "stub")
		marker := filepath.Join(root, "seen")
		model := filepath.Join(root, "dpdfnet8.onnx")
		t.Setenv("OBSERVED", marker)
		if err := os.Mkdir(filepath.Join(root, "sherpa_onnx"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(worker, []byte("#!/bin/sh\ngrep -q dpdfnet8.onnx \"$2\" && echo seen > \"$OBSERVED\"\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(model, nil, 0600); err != nil {
			t.Fatal(err)
		}
		x := voiceclone.NewLocalExtractor(voiceclone.Config{ExtractNeuralModel: model, ExtractNeuralSite: root, ExtractPython: worker, ExtractTimeout: 2 * time.Second})
		defer x.Close()
		if !x.Status().NeuralAvailable {
			t.Fatal("missing fixture")
		}
		_, err := x.Extract(ctx, voiceclone.ExtractRequest{})
		if _, e := os.Stat(marker); !os.IsNotExist(e) || err == nil {
			t.Fatal("unexpected worker launch", e, err)
		}
	})
	t.Run("tts", func(t *testing.T) {
		var count atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" && r.URL.Path == "/v1/audio/speech" {
				count.Add(1)
			}
			w.WriteHeader(503)
		}))
		defer s.Close()
		reg := c.NewRegistry([]c.Def{{ID: "kokoro"}}, map[string]c.Checker{"kokoro": capacityLiveStub{}}, time.Minute)
		reg.SetLivenessCheckers(map[string]c.Checker{"kokoro": capacityLiveStub{}})
		svc := newLocalTTSService(s.URL, "kokoro", tts.SpeedModeNative, "kokoro", "kokoro", s.Client(), log.Default(), reg, tts.NewCache(1024), new(cap.HostBroker))
		_, err := svc.Synthesize(ctx, tts.SynthesizeInput{Input: "Dispatch check."})
		if count.Load() != 0 || err == nil {
			t.Fatal(count.Load(), err)
		}
	})
}
