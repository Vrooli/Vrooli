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
	DecodePauseMs int    `json:"decode_pause_ms,omitempty"`
	Prompt        string `json:"initial_prompt,omitempty"`
	Window        int    `json:"max_segment_ms"`
	History       *int   `json:"history_words"`
}
type replaySpan struct {
	Start int64 `json:"start_sample"`
	End   int64 `json:"end_sample"`
}

type replayPlan struct {
	Required map[string][]replaySpan `json:"required_speech,omitempty"`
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
		if a.DecodePauseMs != 0 && (a.DecodePauseMs < 400 || a.DecodePauseMs >= 1200 || a.DecodePauseMs%20 != 0) {
			return nil, fmt.Errorf("decode_pause_ms must be zero or a multiple of 20 from 400 through 1180 for %q", id)
		}
		if len(a.Prompt) > 4096 || strings.TrimSpace(a.Prompt) != a.Prompt || strings.ContainsAny(a.Prompt, "\x00\r\n") {
			return nil, fmt.Errorf("invalid initial_prompt for %q", id)
		}
		// Include the body transport even for an empty dictionary. Rolling
		// history also travels in the multipart body in this recipe.
		recipe := fmt.Sprintf("local-vad-en-prompt-v1/%d/%d/%x/%s", a.Window, *a.History, sha256.Sum256([]byte(a.Prompt)), p.Runtime)
		if a.DecodePauseMs != 0 {
			recipe = fmt.Sprintf("pause-v1/%d/%s", a.DecodePauseMs, recipe)
		}
		p.Routes[id] = fmt.Sprintf("%x", sha256.Sum256([]byte(recipe)))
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
	labeled := map[string]bool{}
	for i, c := range p.Cases {
		if spans, ok := p.Required[c.Audio]; ok {
			if c.NoTarget || len(spans) == 0 {
				return nil, fmt.Errorf("invalid required_speech for case %d", i)
			}
			labeled[c.Audio] = true
		}
		if _, err := hex.DecodeString(c.Audio); err != nil || c.NoTarget != (strings.TrimSpace(c.Reference) == "") {
			return nil, fmt.Errorf("invalid audio digest or target at case %d", i)
		}
	}
	if len(labeled) != len(p.Required) {
		return nil, errors.New("required_speech references unknown audio")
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
	svc := pipeline.NewWhisperTranscriber(nil, endpoint, client, nil)
	svc.UseMultipartPrompts()
	provider := sttchain.NewLocalProvider(svc)
	var failures []error
	for i, c := range p.Cases {
		path := filepath.Join(root, c.Audio+".wav")
		pcm, err := replayPCM(path, c.Audio)
		if err != nil {
			return nil, fmt.Errorf("case %d: %w", i, err)
		}
		required := p.Required[c.Audio]
		for _, span := range required {
			if span.Start < 0 || span.End <= span.Start || span.End > int64(len(pcm)/2) {
				return nil, fmt.Errorf("invalid required_speech interval for case %d", i)
			}
		}
		// Rotate first position to distribute warm-up and contention.
		for j := range order {
			route := order[(i+j)%len(order)]
			arm := p.Arms[route]
			probe := &replayProbe{Provider: provider, prompt: arm.Prompt}
			strat := &strategy.VADSegmenter{
				ObserveSegment:         probe.segment,
				ObserveDecoderOmission: probe.omission,
				Provider:               probe, DecodePauseMs: arm.DecodePauseMs, SilenceMs: 1200, PreRollMs: 800, TrailingPadMs: 200,
				InitialPromptWords: *arm.History, MaxSegmentMs: arm.Window,
			}
			start := time.Now()
			text, segments, runErr := runReplay(ctx, strat, pcm, arm.Prompt)
			rec := ProducerRecord{
				Completed: runErr == nil, Producer: replayProducer,
				RecordID: fmt.Sprintf("%s/%d/%s", filepath.Base(out), i, p.Routes[route]),
				Job:      evidence.JobDictate, Platform: p.Platform, RouteID: route, Fingerprint: p.Routes[route],
				Condition: c.Condition, CaseKey: c.Key, NoTarget: c.NoTarget,
				AudioPath: path, AudioSHA256: c.Audio, ReferenceText: c.Reference, HypothesisText: text,
				ObservedAt: start.UTC().Format(time.RFC3339Nano),
				Metadata: map[string]any{
					"decoder_samples": probe.samples, "provider_calls": probe.calls, "prompt_prefix_matches": probe.matches,
					"segments": segments, "replay_elapsed_ms": time.Since(start).Milliseconds(),
					"runtime_label": p.Runtime,
				},
			}
			probe.recordGapTo(int64(len(pcm) / 2))
			if len(probe.gaps) > 0 {
				rec.Metadata["segmenter_omissions"] = probe.gaps
			}
			if len(probe.omissions) > 0 {
				rec.Metadata["decoder_omissions"] = probe.omissions
			}
			if runErr != nil {
				rec.Metadata["stream_failed"] = true
			}
			if probe.omits(required) {
				rec.Metadata["required_speech_omitted"] = true
				rec.Completed = false
				runErr = errors.Join(runErr, errors.New("segmentation or pause shortening removed required speech"))
			}
			if runErr != nil {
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

type replayOmission struct {
	Call int `json:"provider_call"`
	replaySpan
}

func (p *replayProbe) omission(start, end int64) {
	p.omissions = append(p.omissions, replayOmission{Call: p.calls + 1, replaySpan: replaySpan{Start: start, End: end}})
}

// Final requests can overlap. Only the uncovered prefix before each
// request and the remaining tail are missing from the segmenter output.
func (p *replayProbe) segment(start, end int64) {
	p.recordGapTo(start)
	p.covered = max(p.covered, end)
}

func (p *replayProbe) recordGapTo(end int64) {
	if p.covered < end {
		p.gaps = append(p.gaps, replaySpan{Start: p.covered, End: end})
	}
}

func (r replaySpan) intersects(required []replaySpan) bool {
	for _, span := range required {
		if r.Start < span.End && span.Start < r.End {
			return true
		}
	}
	return false
}

func (p *replayProbe) omits(required []replaySpan) bool {
	for _, gap := range p.gaps {
		if gap.intersects(required) {
			return true
		}
	}
	for _, cut := range p.omissions {
		if cut.intersects(required) {
			return true
		}
	}
	return false
}

// Observe requests after segmentation, before any backend retries. A prefix
// match is observable even when identical words came from rolling history.
type replayProbe struct {
	covered   int64
	gaps      []replaySpan
	omissions []replayOmission
	sttchain.Provider
	prompt                  string
	calls, matches, samples int
}

func (p *replayProbe) Transcribe(ctx context.Context, req sttchain.Request) (*sttchain.Result, error) {
	p.calls++
	p.samples += len(req.Audio) / 2
	if p.prompt != "" && (req.InitialPrompt == p.prompt || strings.HasPrefix(req.InitialPrompt, p.prompt+" ")) {
		p.matches++
	}
	return p.Provider.Transcribe(ctx, req)
}

func runReplay(ctx context.Context, strat strategy.Strategy, pcm []byte, prompt string) (string, int, error) {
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
		result <- strat.Run(ctx, sttchain.StreamStart{Dictation: true, InitialPrompt: prompt, InputFormat: "pcm_s16le", Language: "en", VADFilter: true}, chunks, events, nil)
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
