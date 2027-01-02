package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"web-console/internal/audioports"
)

const (
	speechSummaryIntentWindow = 2 * time.Minute
	speechSummaryPrepareLimit = 20 * time.Second
	speechSummaryMaxBytes     = 6_000
	speechAudioMaxBytes       = 2 << 20
	speechParagraphMaxBytes   = 4_500
)

type speechSummaryPreparation struct {
	mu        sync.Mutex
	sessionID string
	policy    SummarizeAutoPolicy
	expires   time.Time
	running   bool
	pending   *preparedSpeechSummary
	audio     *preparedSpeechAudio
	demandKey string
	first     string
	observed  *speechSynthesisWitness
}

type preparedSpeechSummary struct {
	eventID string
	source  [32]byte
	done    chan struct{}
	cancel  context.CancelFunc
	output  audioports.SummarizeOutput
}

type speechSynthesisWitness struct {
	request                audioports.TTSRequest
	provider, model, voice string
}

type preparedSpeechAudio struct {
	key       audioports.CacheLookup
	first     string
	expires   time.Time
	confirmed bool
	cancel    context.CancelFunc
	done      chan struct{}
	output    audioports.TTSResult
}

// This ID never aliases historical, mutable active-event cache entries.
func speechSnapshotID(eventID string, paragraphs []string) string {
	hash := sha256.New()
	for _, paragraph := range paragraphs {
		_, _ = hash.Write([]byte(strconv.Itoa(len(paragraph)) + ":" + paragraph))
	}
	return eventID + "~speech-" + hex.EncodeToString(hash.Sum(nil))
}

func (s *Server) summaryPolicyForDemand(ctx context.Context) SummarizeAutoPolicy {
	policy := s.getSummarizeAutoPolicy()
	if s.summarizeConfigAdmin == nil {
		return policy
	}
	cfgCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	cfg, err := s.summarizeConfigAdmin.GetSummarizeConfig(cfgCtx)
	if err != nil {
		policy.Enabled = false
		return policy
	}
	policy.Enabled = cfg.Enabled
	policy.CharThreshold = int(cfg.CharThreshold)
	if cfg.TimeoutSeconds > 0 {
		policy.TimeoutSeconds = int(cfg.TimeoutSeconds)
	}
	switch cfg.Level {
	case audioports.SummarizeLevelLight:
		policy.Level = "light"
	case audioports.SummarizeLevelModerate:
		policy.Level = "moderate"
	case audioports.SummarizeLevelHeavy:
		policy.Level = "heavy"
	}
	return policy
}

// Track the served summary until its exact first paragraph is used for local
// playback. A completed local synthesis can then open one short-lived opportunity.
func (s *Server) armSpeechSummaryPreparation(sessionID, eventID string, paragraphs []string, policy SummarizeAutoPolicy) {
	if !policy.Enabled || policy.CharThreshold <= 0 {
		return
	}
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	defer preparation.mu.Unlock()
	if preparation.pending != nil {
		preparation.pending.cancel()
	}
	if preparation.audio != nil && !preparation.audio.confirmed {
		preparation.audio.cancel()
		preparation.audio = nil
	}
	preparation.demandKey = speechSnapshotID(eventID, paragraphs)
	preparation.first = paragraphs[0]
	preparation.observed = nil
	preparation.sessionID = sessionID
	preparation.policy = policy
	preparation.expires = time.Now().Add(speechSummaryIntentWindow)
	preparation.pending = nil
}

func (s *Server) prepareNextSpeechSummary(event ConversationEvent) {
	if s.summarizer == nil || event.Source == "codex_voice" || len(event.Text) > speechSummaryMaxBytes {
		return
	}
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	policy := preparation.policy
	if preparation.sessionID != event.SessionID || preparation.expires.Before(time.Now()) ||
		preparation.observed == nil || preparation.running || preparation.pending != nil || len(event.Text) < policy.CharThreshold {
		preparation.mu.Unlock()
		return
	}
	deadline := time.Now().Add(speechSummaryPrepareLimit)
	if preparation.expires.Before(deadline) {
		deadline = preparation.expires
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	pending := &preparedSpeechSummary{
		eventID: event.ID, source: sha256.Sum256([]byte(event.Text)), done: make(chan struct{}), cancel: cancel,
	}
	preparation.pending = pending
	preparation.running = true
	witness := preparation.observed
	preparation.observed = nil
	preparation.mu.Unlock()

	go func() {
		defer cancel()
		out, err := s.summarizer.Summarize(ctx, audioports.SummarizeInput{
			Text: event.Text, Level: policy.Level, LocalOnly: true, TimeoutSeconds: int(speechSummaryPrepareLimit / time.Second),
		})
		var audio *preparedSpeechAudio
		preparation.mu.Lock()
		if err == nil && ctx.Err() == nil && out.ProviderTier == "local" {
			paragraphs := splitIntoSpeechParagraphs(out.Text)
			if len(paragraphs) > 0 {
				pending.output = out
				if strings.HasPrefix(witness.request.Voice, "local:") && s.ttsPort != nil && canPrepareSpeechParagraphs(paragraphs) {
					audio = &preparedSpeechAudio{
						key: audioports.CacheLookup{
							EventID: speechSnapshotID(event.ID, paragraphs), Voice: witness.request.Voice,
							Speed: witness.request.Speed, Version: "active",
						},
						first: paragraphs[0], expires: preparation.expires, done: make(chan struct{}), cancel: cancel,
					}
					preparation.audio = audio
				}
			}
		}
		if audio == nil {
			preparation.running = false
		}
		close(pending.done)
		preparation.mu.Unlock()

		if audio != nil {
			result, err := s.ttsPort.Synthesize(ctx, audioports.TTSRequest{
				Input: audio.first, Voice: audio.key.Voice, Speed: audio.key.Speed,
				ResponseFormat: "mp3", LocalOnly: true,
			})
			if err == nil && ctx.Err() == nil && result.ProviderTier == int32(audioports.ProviderTierLocal) &&
				result.ProviderID == witness.provider && result.ModelID == witness.model && result.VoiceUsed == witness.voice &&
				len(result.Audio) > 0 && len(result.Audio) <= speechAudioMaxBytes && result.ContentType == "audio/mpeg" {
				audio.output = result
			}
			preparation.mu.Lock()
			preparation.running = false
			close(audio.done)
			preparation.mu.Unlock()
		}
	}()
}

func canPrepareSpeechParagraphs(paragraphs []string) bool {
	for _, paragraph := range paragraphs {
		if len(paragraph) > speechParagraphMaxBytes {
			return false
		}
	}
	return true
}

func (s *Server) observeDemandSpeechSynthesis(in audioports.TTSRequest, out audioports.TTSResult) {
	if in.ChunkIndex != 0 || in.Version != "active" || in.ResponseFormat != "mp3" ||
		in.Voice == "" || in.Speed <= 0 || math.IsNaN(in.Speed) || math.IsInf(in.Speed, 0) ||
		out.ProviderTier != int32(audioports.ProviderTierLocal) || out.ProviderID == "" || out.ModelID == "" || out.VoiceUsed == "" ||
		len(out.Audio) == 0 || out.ContentType != "audio/mpeg" {
		return
	}
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	defer preparation.mu.Unlock()
	if preparation.expires.After(time.Now()) && in.EventID == preparation.demandKey && in.Input == preparation.first {
		preparation.observed = &speechSynthesisWitness{request: in, provider: out.ProviderID, model: out.ModelID, voice: out.VoiceUsed}
		preparation.expires = time.Now().Add(speechSummaryIntentWindow)
	}
}

func (s *Server) confirmPreparedSpeechAudio(eventID string, paragraphs []string) {
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	defer preparation.mu.Unlock()
	if audio := preparation.audio; audio != nil && audio.key.EventID == speechSnapshotID(eventID, paragraphs) {
		audio.confirmed = true
	}
}

func (s *Server) getPreparedSpeechAudio(ctx context.Context, key audioports.CacheLookup) (audioports.TTSResult, bool) {
	if !strings.HasPrefix(key.Voice, "local:") {
		return audioports.TTSResult{}, false
	}
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	audio := preparation.audio
	if audio == nil || !audio.confirmed || audio.key != key || !audio.expires.After(time.Now()) {
		preparation.mu.Unlock()
		return audioports.TTSResult{}, false
	}
	preparation.mu.Unlock()
	select {
	case <-audio.done:
		if len(audio.output.Audio) == 0 || ctx.Err() != nil {
			return audioports.TTSResult{}, false
		}
		s.observeDemandSpeechSynthesis(audioports.TTSRequest{
			Input: audio.first, EventID: key.EventID, Voice: key.Voice, Speed: key.Speed,
			ChunkIndex: key.ChunkIndex, Version: key.Version, ResponseFormat: "mp3",
		}, audio.output)
		return audio.output, true
	case <-ctx.Done():
		return audioports.TTSResult{}, false
	}
}

func (s *Server) takePreparedSpeechSummary(ctx context.Context, event ConversationEvent, policy SummarizeAutoPolicy) (audioports.SummarizeOutput, bool) {
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	pending := preparation.pending
	if pending == nil || preparation.sessionID != event.SessionID ||
		preparation.policy != policy || preparation.expires.Before(time.Now()) ||
		pending.eventID != event.ID || pending.source != sha256.Sum256([]byte(event.Text)) {
		preparation.mu.Unlock()
		return audioports.SummarizeOutput{}, false
	}
	preparation.pending = nil
	preparation.sessionID = ""
	preparation.mu.Unlock()

	select {
	case <-pending.done:
		return pending.output, pending.output.ProviderTier == "local" && ctx.Err() == nil
	case <-ctx.Done():
		return audioports.SummarizeOutput{}, false
	}
}

func (s *Server) hasPreparedSpeechSummary(event ConversationEvent, policy SummarizeAutoPolicy) bool {
	preparation := &s.summaryPreparation
	preparation.mu.Lock()
	defer preparation.mu.Unlock()
	pending := preparation.pending
	return pending != nil && preparation.sessionID == event.SessionID &&
		preparation.policy == policy && preparation.expires.After(time.Now()) &&
		pending.eventID == event.ID && pending.source == sha256.Sum256([]byte(event.Text))
}
