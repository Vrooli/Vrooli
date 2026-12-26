package ops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/evidence"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/strategy"
)

const replayProducer = "local-stream-replay"

type replayArm struct {
	Window  int  `json:"max_segment_ms"`
	History *int `json:"history_words"`
}
type replayPlan struct {
	cohort
	Runtime string               `json:"runtime_label"`
	Arms    map[string]replayArm `json:"arms"`
}

// ReplayDictation runs the local streaming implementation in accelerated time.
// Runtime labels are declarations. Keep them out of serving platform keys.
func ReplayDictation(ctx context.Context, spec, inputs, out string, port int) (*ComparisonReport, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid Whisper port")
	}
	data, err := os.ReadFile(spec)
	if err != nil {
		return nil, err
	}
	var p replayPlan
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&p); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || p.Routes != nil || p.RoutePlatforms != nil || p.Platform != "" || strings.TrimSpace(p.Runtime) == "" {
		return nil, errors.New("expected one replay specification with runtime_label and derived routes and platform")
	}
	p.Platform = "replay/" + runtime.GOOS + "/" + runtime.GOARCH
	p.Routes = map[string]string{}
	var order []string
	for id, a := range p.Arms {
		if a.Window < 1000 || a.Window > 30000 || a.History == nil || *a.History < 0 || *a.History > 100 {
			return nil, fmt.Errorf("invalid max_segment_ms or history_words for %q", id)
		}
		p.Routes[id] = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("local-vad-en-v1/%d/%d/%s", a.Window, *a.History, p.Runtime))))
		order = append(order, id)
	}
	slices.Sort(order)
	if _, err = p.index(); err != nil {
		return nil, err
	}
	root, err := filepath.Abs(inputs)
	if err != nil {
		return nil, err
	}
	for i, c := range p.Cases {
		if _, err := hex.DecodeString(c.Audio); err != nil || c.NoTarget != (strings.TrimSpace(c.Reference) == "") {
			return nil, fmt.Errorf("invalid audio digest or target at case %d", i)
		}
	}
	if err = os.Mkdir(out, 0700); err != nil {
		return nil, err
	}
	planPath, records := filepath.Join(out, "cohort.json"), filepath.Join(out, "producers.jsonl")
	frozen, err := json.Marshal(p.cohort)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(planPath, frozen, 0600); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(out, "replay.json"), data, 0600); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(records, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	// No environment proxies or redirects. Audio stays on loopback.
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/asr?output=json", port)
	provider := sttchain.NewLocalProvider(pipeline.NewWhisperTranscriber(nil, endpoint, client, nil))
	var failures []error
	for i, c := range p.Cases {
		path := filepath.Join(root, c.Audio+".wav")
		pcm, err := replayPCM(path, c.Audio)
		if err != nil {
			return nil, fmt.Errorf("case %d: %w", i, err)
		}
		// Rotate first position to distribute warm-up and contention.
		for j := range order {
			route := order[(i+j)%len(order)]
			arm := p.Arms[route]
			strat := &strategy.VADSegmenter{
				Provider: provider, SilenceMs: 1200, PreRollMs: 800, TrailingPadMs: 200,
				InitialPromptWords: *arm.History, MaxSegmentMs: arm.Window,
			}
			start := time.Now()
			text, segments, runErr := runReplay(ctx, strat, pcm)
			rec := ProducerRecord{
				Completed: runErr == nil, Producer: replayProducer,
				RecordID: fmt.Sprintf("%s/%d/%s", filepath.Base(out), i, p.Routes[route]),
				Job:      evidence.JobDictate, Platform: p.Platform, RouteID: route, Fingerprint: p.Routes[route],
				Condition: c.Condition, CaseKey: c.Key, NoTarget: c.NoTarget,
				AudioPath: path, AudioSHA256: c.Audio, ReferenceText: c.Reference, HypothesisText: text,
				ObservedAt: start.UTC().Format(time.RFC3339Nano),
				Metadata: map[string]any{
					"segments": segments, "replay_elapsed_ms": time.Since(start).Milliseconds(),
					"runtime_label": p.Runtime,
				},
			}
			if runErr != nil {
				rec.Metadata["stream_failed"] = true
				failures = append(failures, fmt.Errorf("case %d route %s: %w", i, route, runErr))
			}
			if err = enc.Encode(rec); err != nil {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if len(failures) > 0 {
		return nil, fmt.Errorf("%d incomplete stream attempts: %w", len(failures), errors.Join(failures...))
	}
	return (ComparisonOptions{PairedCases: true}).CompareDictation(planPath, records)
}

func replayPCM(path, digest string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, pipeline.MaxAudioSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > pipeline.MaxAudioSize || fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		return nil, errors.New("oversize audio or digest mismatch")
	}
	header, err := audioformat.WAVHeaderForCanonicalPCM(int64(len(b)) - 44)
	if err != nil || len(b) <= 44 || !bytes.HasPrefix(b, header) {
		return nil, errors.New("expected canonical 16 kHz mono PCM16 WAV")
	}
	return b[44:], nil
}

func runReplay(ctx context.Context, strat strategy.Strategy, pcm []byte) (string, int, error) {
	const packet = 1600 // 50 ms of mono PCM16 at 16 kHz
	chunks := make(chan sttchain.AudioChunk, (len(pcm)+packet-1)/packet)
	for i := 0; i < len(pcm); i += packet {
		end := min(i+packet, len(pcm))
		chunks <- sttchain.AudioChunk{Audio: pcm[i:end], Sequence: uint64(i / packet), StartSample: int64(i / 2), EndSample: int64(end / 2)}
	}
	close(chunks)
	events := make(chan sttchain.StreamEvent, 32)
	result := make(chan error, 1)
	go func() {
		result <- strat.Run(ctx, sttchain.StreamStart{Dictation: true, InputFormat: "pcm_s16le", Language: "en", VADFilter: true}, chunks, events, nil)
		close(events)
	}()
	var final string
	var segments, done int
	var failure error
	for e := range events {
		if e.Error != nil {
			failure = e.Error
		}
		if e.Segment != nil {
			segments++
		}
		if e.Done != nil {
			done++
			final = e.Done.FinalText
		}
	}
	if err := errors.Join(ctx.Err(), failure, <-result); err != nil {
		return final, segments, err
	}
	if done != 1 {
		return "", 0, fmt.Errorf("expected one terminal result, received %d", done)
	}
	return final, segments, nil
}
