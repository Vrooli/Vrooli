package bootstrap

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/catalog"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/pipeline"
	"github.com/vrooli/vrooli/packages/capacity"
)

func TestBatchCapacityDuringDispatch(t *testing.T) {
	broker := &capacity.HostBroker{DBPath: filepath.Join(t.TempDir(), "claims.db")}
	defer broker.Close()
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			active, err := broker.ActiveClaims(r.Context(), "")
			if err != nil || len(active) != 1 || active[0].ResourceKind != "cpu" {
				t.Errorf("wanted only execution CPU during inference: %+v %v", active, err)
			}
		}
		_, _ = io.WriteString(w, `{"text":"test phrase","composition_sha256":"expected"}`)
	}))
	defer server.Close()
	model := catalog.Model{ID: "offline-fixture", ProviderIDs: []string{"sherpa-stt"}, BatchAdapterID: "sherpa-offline-pcm", RuntimeCompositionSHA256: "expected"}
	models := catalog.NewModelCatalog(catalog.Seed{Models: []catalog.Model{model}})
	for _, bad := range []bool{false, true} {
		b := broker
		if bad {
			b = &capacity.HostBroker{DBPath: t.TempDir()}
			defer b.Close()
		}
		sherpa := declaredBatchModelsForAdapter(models, server.URL, model.BatchAdapterID, b)[model.ID]
		whisper := sttchain.NewLocalProvider(pipeline.NewWhisperTranscriber(nil, server.URL+"/asr", server.Client(), nil))
		whisper.BindCapacity(b)
		for name, p := range map[string]sttchain.Provider{"sherpa": sherpa, "whisper": whisper} {
			n := posts.Load()
			pcm := make([]byte, 32000)
			pcm[1] = 42
			_, err := p.Transcribe(t.Context(), sttchain.Request{Format: "wav", Audio: audioformat.WAVFromCanonicalPCM(pcm)})
			if bad {
				if err == nil || posts.Load() != n {
					t.Fatalf("%s reached provider without admission: %v", name, err)
				}
			} else if err != nil || posts.Load() != n+1 {
				t.Fatalf("%s posts=%d err=%v", name, posts.Load()-n, err)
			}
			if left, err := broker.ActiveClaims(t.Context(), ""); err != nil || len(left) != 0 {
				t.Fatalf("%s residual claims %+v %v", name, left, err)
			}
		}
	}
}

func TestNativeSpeechCapacityBeforeWebsocket(t *testing.T) {
	var calls atomic.Int32
	for _, bad := range []bool{false, true} {
		db := filepath.Join(t.TempDir(), "claims.db")
		if bad {
			db = t.TempDir()
		}
		broker := &capacity.HostBroker{DBPath: db}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			active, err := broker.ActiveClaims(r.Context(), "")
			if err != nil || len(active) != 1 || active[0].ResourceKind != "cpu" {
				t.Errorf("unexpected active claims: %+v %v", active, err)
			}
			http.Error(w, "stop before upgrade", http.StatusServiceUnavailable)
		}))
		adapters := localSTTAdapters(Env{SherpaURL: server.URL, KyutaiURL: server.URL, NemotronURL: server.URL}, nil, broker)
		providers := declaredLocalSTTEngineProvidersFor(catalog.All(), adapters)
		tested := 0
		for id, p := range providers {
			if p == nil || !p.Traits().Stream {
				continue
			}
			tested++
			for _, audio := range []bool{false, true} {
				n := calls.Load()
				chunks := make(chan sttchain.AudioChunk, 1)
				if audio {
					chunks <- sttchain.AudioChunk{Audio: []byte{1, 2}}
				}
				close(chunks)
				events, err := p.TranscribeStreaming(t.Context(), sttchain.StreamStart{}, chunks)
				if err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				var done, errs int
				for e := range events {
					if e.Kind == sttchain.StreamEventDone {
						done++
					}
					if e.Kind == sttchain.StreamEventError {
						errs++
					}
				}
				want := int32(0)
				if audio && !bad {
					want = 1
				}
				if done != 1 || calls.Load()-n != want || (errs > 0) != audio {
					t.Errorf("%s audio=%v bad=%v dial=%d done=%d errors=%d", id, audio, bad, calls.Load()-n, done, errs)
				}
				if !bad {
					if left, err := broker.ActiveClaims(t.Context(), ""); err != nil || len(left) > 0 {
						t.Errorf("lingering claims %+v %v", left, err)
					}
				}
			}
		}
		if tested < 3 {
			t.Errorf("tested %d streaming engines", tested)
		}
		server.Close()
		broker.Close()
	}
}
