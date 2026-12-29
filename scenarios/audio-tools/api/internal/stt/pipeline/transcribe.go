package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/envx"
	"audio-tools/internal/logx"
	"audio-tools/internal/text/normalizer"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"golang.org/x/text/language"
)

// PackageLogger is the package-level logx.Logger used by stateless
// helpers like TranscribeBytes. Production leaves it at logx.Std{};
// tests swap in mocks.FakeLogger via SetPackageLogger.
var packageLogger logx.Logger = logx.Std{}

// SetPackageLogger overrides the package-level logger. Returns the
// previous logger so tests can restore via t.Cleanup.
func SetPackageLogger(l logx.Logger) logx.Logger {
	prev := packageLogger
	packageLogger = l
	return prev
}

const (
	MaxAudioSize                  = 10 << 20
	MaxSpeakerEnrollmentAudioSize = 20 << 20

	// DefaultWhisperConcurrency is the resource-documented ceiling on
	// concurrent Whisper /asr requests (resources/whisper/docs/API.md).
	// The Service bounds local STT calls to this so N>5 concurrent
	// sessions queue instead of overrunning the sidecar.
	DefaultWhisperConcurrency = 5
)

// seam: HTTPDoer sends outbound transcription requests. Production wires an
// *http.Client from main.go; tests can provide a fake or httptest client.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

var _ HTTPDoer = (*http.Client)(nil)

// ResolveWhisperURL returns the configured Whisper ASR endpoint. Scenario
// overrides take precedence over the resource runtime URL. Reads the env via
// the canonical envx.OS seam in production; tests pass envx.Reader directly
// via ResolveWhisperURLWith.
func ResolveWhisperURL() string {
	return ResolveWhisperURLWith(envx.OS{})
}

// ResolveWhisperURLWith is the env-reader-injected variant. Tests pass a
// mocks.FakeEnv to assert configured URL resolution without t.Setenv.
func ResolveWhisperURLWith(env envx.Reader) string {
	if env == nil {
		env = envx.OS{}
	}
	base := strings.TrimSpace(env.Get("AUDIO_WHISPER_URL"))
	if base == "" {
		base = strings.TrimSpace(env.Get("WHISPER_URL"))
	}
	if base == "" {
		// Keep the injected-reader seam usable in isolated tests while the
		// production path takes its endpoint from resource configuration.
		base = (&url.URL{Scheme: "http", Host: net.JoinHostPort("localhost", "8090")}).String()
	}
	return base + "/asr?output=json"
}

// TranscriptionResult holds the transcript and optional per-segment signals.
// HasConfidence requires both valid signals on every segment. The means
// are unavailable for incomplete responses. Zero is a valid observation.
//
// Words carries provider timing entries, including native subword pieces (start/end in seconds, relative
// to the input audio) when the request enabled word_timestamps and the
// backend returned them. Empty for non-Whisper tiers or for engines that
// don't report words. The local chain adapter aligns entries to
// transcript words and withholds malformed intervals before streaming.
type TranscriptionResult struct {
	Text           string
	ManagedWhisper *activityedge.WhisperInferenceIdentity
	// DecodedDurationSeconds is the duration before recognition, or zero
	// when the decoder did not measure it. Segment endpoints are estimates.
	DecodedDurationSeconds float64
	HasConfidence          bool
	NoSpeechProb           float64
	AvgLogProb             float64
	Words                  []TimedWord
	WordTimingsPartial     bool
}

// TimedWord is a single word with its audio-relative start/end seconds and
// the model's word-level probability, as reported by faster-whisper when
// word_timestamps=true.
type TimedWord struct {
	Word  string
	Start float64
	End   float64
	Prob  float64
}

// TranscribeBytes sends audio bytes to the Whisper /asr endpoint and returns
// the transcribed text plus per-segment confidence signals.
//
// The audioformat engine wraps canonical PCM in a WAV header and decodes
// containers outside the packaged native Whisper decoder's supported group.
// WAV, FLAC and MP3 pass through. format is the codec vocabulary
// describing the bytes; empty triggers a magic-byte sniff. The language
// parameter is an ISO-639-1 code (e.g. "en"); when empty, Whisper
// auto-detects. initialPrompt provides Whisper with context from previous
// transcription segments. vadFilter requests
// faster-whisper's optional filter. Native whisper.cpp has a distinct VAD.
func TranscribeBytes(
	ctx context.Context,
	whisperURL string,
	httpClient HTTPDoer,
	engine *audioformat.Engine,
	audio []byte,
	format string,
	language string,
	initialPrompt string,
	vadFilter bool,
) (TranscriptionResult, error) {
	return transcribeBytes(ctx, whisperURL, httpClient, whisperTransport{}, engine, audio, format, language, initialPrompt, vadFilter)
}

// Transport errors can contain the full prompt-bearing request URL.
// Keep cancellation and timeout inspection available to the recovery path.
type whisperRequestError struct {
	reason    string
	cause     error
	retryDial bool
}

func (e *whisperRequestError) Error() string { return "whisper request failed (" + e.reason + ")" }
func (e *whisperRequestError) Unwrap() error { return e.cause }

// A redirect can fail to dial after the first server has received speech.
// Once a transport starts reading the body, delivery is ambiguous.
type whisperBody struct {
	*io.PipeReader
	started atomic.Bool
}

func (b *whisperBody) Read(p []byte) (int, error) {
	b.started.Store(true)
	return b.PipeReader.Read(p)
}

type whisperTransport struct {
	managed          *activityedge.WhisperInferenceClient
	multipartPrompts bool
}

func transcribeBytes(
	ctx context.Context,
	whisperURL string,
	httpClient HTTPDoer,
	transport whisperTransport,
	engine *audioformat.Engine,
	audio []byte,
	format, language, initialPrompt string,
	vadFilter bool,
) (TranscriptionResult, error) {
	// Entry trace: when a transcription hangs or comes back empty, this is
	// the breadcrumb that tells operators which Whisper endpoint was selected and
	// how much audio went in. Paired with the event=whisper_response /
	// event=whisper_error completion lines below.
	packageLogger.Printf("event=whisper_request audio_bytes=%d format=%q language=%q vad_filter_requested=%t whisper_url=%q",
		len(audio), format, language, vadFilter, whisperURL)

	if engine == nil {
		engine = audioformat.New()
	}
	codec := audioformat.CodecFromString(format)
	if codec == audioformat.CodecUnknown {
		// Undeclared: sniff the leading bytes. Detect returns ErrUnknownFormat
		// if the stream is neither declared nor recognizable.
		head := audio
		if len(head) > 64 {
			head = head[:64]
		}
		sniffed, derr := audioformat.Detect(audioformat.CodecUnknown, head)
		if derr != nil {
			return TranscriptionResult{}, derr
		}
		codec = sniffed
	}
	if codec.RequiresNativeWhisperDecode() {
		// The packaged native decoder rejects these containers. Normalize
		// once for the local request. Durable recordings already arrive as PCM.
		pcm, err := engine.NormalizeBounded(ctx, codec, audio, MaxAudioSize)
		if err != nil {
			return TranscriptionResult{}, fmt.Errorf("prepare %s for local Whisper: %w", codec, err)
		}
		audio, codec = pcm, audioformat.CodecPCMS16LE
	}
	if engine.IsExactWhisperSilence(ctx, codec, audio) {
		if err := ctx.Err(); err != nil {
			return TranscriptionResult{}, err
		}
		packageLogger.Printf("event=whisper_skipped reason=exact_silence audio_bytes=%d format=%q", len(audio), codec)
		return TranscriptionResult{}, nil
	}
	transcoded, filename, err := engine.PrepareForWhisper(codec, audio)
	if err != nil {
		return TranscriptionResult{}, err
	}

	endpoint, err := url.Parse(whisperURL)
	if err != nil {
		return TranscriptionResult{}, &whisperRequestError{reason: "invalid_request", cause: err}
	}
	query := endpoint.Query()
	if code := whisperLanguageCode(language); code != "" {
		query.Set("language", code)
	}
	// Only legacy query-based servers require vocabulary in the URL.
	bodyPrompt := transport.managed != nil || transport.multipartPrompts
	if initialPrompt != "" && !bodyPrompt {
		query.Set("initial_prompt", initialPrompt)
		query.Set("prompt", initialPrompt)
	}
	if vadFilter {
		query.Set("vad_filter", "true")
	}
	query.Set("word_timestamps", "true")
	endpoint.RawQuery = query.Encode()
	targetURL := endpoint.String()

	pr, pw := io.Pipe()
	defer pr.Close()
	writer := multipart.NewWriter(pw)

	go func() {
		defer pw.Close()
		part, err := writer.CreateFormFile("audio_file", filename)
		if err != nil {
			pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, bytes.NewReader(transcoded)); err != nil {
			pw.CloseWithError(err)
			return
		}
		if err := WriteWhisperDecodeOptions(writer); err != nil {
			pw.CloseWithError(err)
			return
		}
		// Keep workspace vocabulary out of managed request URLs and access logs.
		if bodyPrompt && initialPrompt != "" {
			if err := writer.WriteField("initial_prompt", initialPrompt); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		writer.Close()
	}()

	body := &whisperBody{PipeReader: pr}
	req, err := http.NewRequestWithContext(ctx, "POST", targetURL, body)
	if err != nil {
		return TranscriptionResult{}, &whisperRequestError{reason: "invalid_request", cause: err}
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	if httpClient == nil {
		return TranscriptionResult{}, fmt.Errorf("voice transcription HTTP client is not configured")
	}
	httpStart := time.Now()
	resp, identity, err := transport.managed.Do(req, httpClient)
	if err != nil {
		latencyMS := time.Since(httpStart).Milliseconds()
		_ = pr.Close()
		failure := &whisperRequestError{reason: "transport", cause: err}
		var op *net.OpError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			failure.reason = "deadline_exceeded"
		case errors.Is(err, context.Canceled):
			failure.reason = "canceled"
		case errors.Is(err, activityedge.ErrWhisperOwnerAbsent):
			failure.reason = "managed_owner_absent"
		case errors.Is(err, activityedge.ErrWhisperLaunchMismatch):
			failure.reason = "managed_launch_mismatch"
		case errors.Is(err, activityedge.ErrWhisperInferenceIdentity):
			failure.reason = "managed_identity"
		case errors.Is(err, activityedge.ErrWhisperRetryLater):
			failure.reason = "managed_retry_later"
		case errors.As(err, &op) && op.Op == "dial" && !body.started.Load():
			failure.reason = "dial"
			failure.retryDial = isBackendUnreachable(err)
		}
		packageLogger.Printf("event=whisper_error reason=%s body_started=%t latency_ms=%d whisper_url=%q error_type=%T",
			failure.reason, body.started.Load(), latencyMS, whisperURL, err)
		return TranscriptionResult{}, failure
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		latencyMS := time.Since(httpStart).Milliseconds()
		packageLogger.Printf("event=whisper_error reason=non_200 status=%d latency_ms=%d whisper_url=%q",
			resp.StatusCode, latencyMS, whisperURL)
		return TranscriptionResult{}, fmt.Errorf("whisper returned status %d", resp.StatusCode)
	}

	// The /asr?output=json response carries the full text plus a segments
	// array; each segment reports the per-segment confidence signals
	// faster-whisper computes. We keep the text (unchanged behaviour) and
	// fold the segment signals into a single TranscriptionResult so the
	// signal-domain egress stage can gate on them.
	var result struct {
		Text     string  `json:"text"`
		Duration float64 `json:"duration"`
		Segments []struct {
			NoSpeechProb *float64 `json:"no_speech_prob"`
			AvgLogprob   *float64 `json:"avg_logprob"`
			Words        []struct {
				Word        string   `json:"word"`
				Start       *float64 `json:"start"`
				End         *float64 `json:"end"`
				Probability float64  `json:"probability"`
			} `json:"words"`
		} `json:"segments"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		latencyMS := time.Since(httpStart).Milliseconds()
		packageLogger.Printf("event=whisper_error reason=decode status=%d latency_ms=%d error_type=%T",
			resp.StatusCode, latencyMS, err)
		return TranscriptionResult{}, err
	}

	// Completion trace: latency, status, transcript size, and an explicit
	// empty flag. An empty/whitespace transcript on a 200 OK is the exact
	// silent-loss failure mode this logging exists to make visible.
	normalizedText := NormalizeTranscriptText(result.Text)
	latencyMS := time.Since(httpStart).Milliseconds()
	empty := normalizedText == ""
	filterStatus := "not_requested"
	if vadFilter {
		filterStatus = "unconfirmed"
		if resp.Header.Get(activityedge.WhisperFilterHeader) == "unsupported" {
			filterStatus = "unsupported"
		}
	}
	packageLogger.Printf("event=whisper_response status=%d latency_ms=%d chars=%d empty=%t vad_filter_status=%s",
		resp.StatusCode, latencyMS, len([]rune(normalizedText)), empty, filterStatus)

	// Native Whisper serializes the decoded 16 kHz sample count divided by
	// the sample rate as float32. Recover sample precision for short inputs.
	decodedSamples := math.Round(result.Duration * audioformat.CanonicalSampleRate)
	if codec.IsCanonicalPCM() {
		decodedSamples = 0
		if len(audio)%audioformat.CanonicalBytesPerSample == 0 {
			decodedSamples = float64(len(audio) / audioformat.CanonicalBytesPerSample)
		}
	}
	out := TranscriptionResult{
		Text:                   normalizedText,
		ManagedWhisper:         identity,
		DecodedDurationSeconds: decodedSamples / audioformat.CanonicalSampleRate,
	}
	if n := len(result.Segments); n > 0 {
		var sumNoSpeech, sumLogprob float64
		complete := true
		missingWordGeometry := false
		for _, seg := range result.Segments {
			p, logp := seg.NoSpeechProb, seg.AvgLogprob
			if p == nil || logp == nil || *p < 0 || *p > 1 || *logp > 0 {
				complete = false
			} else {
				sumNoSpeech += *p
				sumLogprob += *logp
			}
			for _, w := range seg.Words {
				if w.Start == nil || w.End == nil {
					missingWordGeometry = true
					continue
				}
				out.Words = append(out.Words, TimedWord{
					Word:  w.Word,
					Start: *w.Start,
					End:   *w.End,
					Prob:  w.Probability,
				})
			}
		}
		if complete {
			out.HasConfidence = true
			out.NoSpeechProb = sumNoSpeech / float64(n)
			out.AvgLogProb = sumLogprob / float64(n)
		}
		out.WordTimingsPartial = missingWordGeometry
	}
	return out, nil
}

// whisperLanguageCode translates the product's BCP 47 locale hints (for
// example, en-US) into the ISO 639-1 language codes accepted by Whisper. An
// empty or unparseable hint leaves language detection to the model.
func whisperLanguageCode(hint string) string {
	hint = strings.TrimSpace(hint)
	if hint == "" || strings.EqualFold(hint, "und") {
		return ""
	}
	tag, err := language.Parse(hint)
	if err != nil {
		return ""
	}
	base, _ := tag.Base()
	code := base.String()
	if code == "und" {
		return ""
	}
	return code
}

// whisperHallucinations contains phrases Whisper commonly produces when
// transcribing silent or near-silent audio. Stored WITHOUT trailing
// punctuation — IsWhisperHallucination strips trailing punctuation before
// lookup so "Thanks for watching!" matches "thanks for watching".
var whisperHallucinations = map[string]struct{}{
	"":                       {},
	"...":                    {},
	"bye":                    {},
	"beep":                   {},
	"blank_audio":            {},
	"goodbye":                {},
	"like and subscribe":     {},
	"please subscribe":       {},
	"so":                     {},
	"subscribe":              {},
	"the end":                {},
	"thank you":              {},
	"thank you for watching": {},
	"thank you very much":    {},
	"thanks":                 {},
	"thanks for watching":    {},
	"you":                    {},
	"[blank_audio]":          {},
	"(blank_audio)":          {},
}

const (
	dominantRepeatMinTokens      = 24
	dominantRepeatMinPhraseWords = 3
	dominantRepeatMaxPhraseWords = 6
	dominantRepeatMinCount       = 8
	dominantRepeatShareNumerator = 4
	dominantRepeatShareDenom     = 5
)

// IsAmbiguousPhrase excludes empty output, non-speech markers and decoder loops.
// Only ordinary words from the existing suppression vocabulary merit review.
func IsAmbiguousPhrase(text string) bool {
	key := strings.TrimRight(strings.ToLower(strings.TrimSpace(text)), ".,;:!?")
	_, known := whisperHallucinations[key]
	return known && key != "" && !strings.ContainsAny(key, "[]()_")
}

func IsWhisperHallucination(text string) bool {
	return WhisperSuppressionRule(text) != ""
}

// WhisperSuppressionRule identifies the text rule for offline diagnostics.
// The public gate reason remains "hallucination" for each matched rule.
func WhisperSuppressionRule(text string) string {
	normalized := strings.ToLower(strings.TrimSpace(text))
	normalized = strings.Trim(normalized, "[]()")
	// Decoder segment boundaries can put spaces between punctuation tokens.
	// Treat punctuation alone like empty output without stripping spaces
	// from real phrases or changing which words require review.
	if strings.TrimFunc(normalized, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(".,;:!?", r)
	}) == "" {
		return "empty_or_punctuation"
	}
	normalized = strings.TrimRight(normalized, ".,;:!?")
	if _, found := whisperHallucinations[normalized]; found {
		return "known_phrase"
	}
	if isDecoderLoop(normalized, dominantRepeatMinPhraseWords) {
		return "dominant_repetition"
	}
	return ""
}

// NeedsContextRetry permits a second decode for extreme letter or phrase loops
// without classifying ordinary repeated speech as a hallucination.
func NeedsContextRetry(text string) bool {
	return strings.TrimSpace(text) == "" || isDecoderLoop(text, 2)
}

func isDecoderLoop(text string, minWords int) bool {
	return isRepeatedLetterLoop(text) || isDominantRepeatedPhrase(text, minWords)
}

// Noise can decode into pages of one letter with irregular line breaks.
// Require a long unbroken run too, to preserve individually spoken letters.
func isRepeatedLetterLoop(text string) bool {
	const minLetters, minRun = 128, 32
	if len(text) < minLetters {
		return false
	}
	var letter rune
	var count, run, longest int
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			run = 0
			continue
		}
		if !unicode.IsLetter(r) {
			return false
		}
		r = unicode.ToLower(r)
		if count > 0 && letter != r {
			return false
		}
		letter = r
		count++
		run++
		longest = max(longest, run)
	}
	return count >= minLetters && longest >= minRun
}

// isDominantRepeatedPhrase catches severe decoder loops such as Whisper
// emitting the same three-word phrase dozens of times for a four-second clip.
// The deliberately high floor leaves ordinary stutters and repeated words
// untouched; only a 3–6 word phrase with three distinct words, repeated at
// least eight times and covering at least 80% of a 24+ token transcript is
// treated as a hallucination.
func isDominantRepeatedPhrase(text string, minWords int) bool {
	words := strings.Fields(text)
	if len(words) < dominantRepeatMinTokens {
		return false
	}
	minimumCoveredWords := (len(words)*dominantRepeatShareNumerator + dominantRepeatShareDenom - 1) / dominantRepeatShareDenom
	maxPhraseLen := min(dominantRepeatMaxPhraseWords, len(words))
	for i := range words {
		words[i] = NormalizeToken(words[i])
	}
	for phraseLen := minWords; phraseLen <= maxPhraseLen; phraseLen++ {
		type occurrenceCount struct {
			count    int
			nextWord int
		}
		counts := make(map[string]occurrenceCount)
		for i := 0; i+phraseLen <= len(words); i++ {
			phraseWords := words[i : i+phraseLen]
			phrase := strings.Join(phraseWords, " ")
			if phrase == "" || distinctTokenCount(phraseWords) < min(phraseLen, dominantRepeatMinPhraseWords) {
				continue
			}
			seen := counts[phrase]
			if i >= seen.nextWord {
				seen.count++
				seen.nextWord = i + phraseLen
				counts[phrase] = seen
			}
		}
		for _, occurrences := range counts {
			if occurrences.count >= dominantRepeatMinCount && occurrences.count*phraseLen >= minimumCoveredWords {
				return true
			}
		}
	}
	return false
}

func distinctTokenCount(words []string) int {
	seen := make(map[string]struct{}, len(words))
	for _, word := range words {
		seen[word] = struct{}{}
	}
	return len(seen)
}

// NormalizeTranscriptText unwraps provider segments without flattening lists or paragraphs.
func NormalizeTranscriptText(text string) string {
	return normalizer.Transcript(text)
}

// PromptHistory omits a decoder loop only from the next request. The
// transcript itself may contain intentional repetitions and stays intact.
func PromptHistory(text string, limit int) string {
	if isRepeatedLetterLoop(text) {
		return ""
	}
	history := LastNWords(text, limit)
	if isRepeatedToken(history) {
		return ""
	}
	return history
}

// UsableContextRetry checks a replacement only. A single repeated word
// should neither trigger a retry nor overwrite the original on recovery.
func UsableContextRetry(text string) bool {
	return !isRepeatedToken(text) && !NeedsContextRetry(text) && !IsWhisperHallucination(text)
}

func isRepeatedToken(text string) bool {
	words := strings.Fields(text)
	if len(words) < dominantRepeatMinCount {
		return false
	}
	first := NormalizeToken(words[0])
	if first == "" {
		return false
	}
	for _, word := range words[1:] {
		if NormalizeToken(word) != first {
			return false
		}
	}
	return true
}

// LastNWords returns the last n whitespace-delimited words of s.
func LastNWords(s string, n int) string {
	if n <= 0 {
		return ""
	}
	words := strings.Fields(s)
	if len(words) <= n {
		return s
	}
	return strings.Join(words[len(words)-n:], " ")
}

func TruncateForLog(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "…"
}

func stripTokenPunctuation(w string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return r
	}, w)
}

// NormalizeToken returns the case- and punctuation/symbol-normalized
// form of a single whitespace-delimited token. Used by both the
// DeduplicateOverlap defense and the OverlapAgree strategy's
// longestAgreedPrefix gate so consecutive Whisper hypotheses that
// differ only in capitalization, quotes, or punctuation/symbol jitter
// ("Hello world" vs "hello world.") still register as agreeing.
func NormalizeToken(w string) string {
	w = strings.ToLower(strings.TrimSpace(w))
	// Numeric punctuation carries meaning (5.4 vs 54, -10 vs 10).
	// Ignore only surrounding sentence delimiters on these tokens.
	if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
		w = strings.TrimLeft(w, "!?;:()[]{}“”‘’\"'")
		return strings.TrimRight(w, ".,!?;:()[]{}“”‘’\"'")
	}
	return stripTokenPunctuation(w)
}

// DeduplicateOverlap merges newText into accumulated by detecting the longest
// suffix of accumulated (in words) that matches a prefix of newText.
// Comparison follows NormalizeToken, including its numeric safeguards.
func DeduplicateOverlap(accumulated, newText string) string {
	return DeduplicateOverlapBounded(accumulated, newText, 0)
}

// DeduplicateOverlapBounded merges newText into accumulated while considering
// at most maxOverlapWords words as transport/audio overlap. A zero or
// negative bound preserves the historical unbounded behaviour.
//
// Streaming segmenters must not search the entire committed transcript for an
// overlap: a repeated phrase later in a dictation can be identical to an old
// suffix and would then be deleted as though it were pre-roll. The caller
// should set the bound from the actual overlap it carried (or use a small
// provider-prompt bound when the provider may echo a prompt).
func DeduplicateOverlapBounded(accumulated, newText string, maxOverlapWords int) string {
	tail, _ := OverlapTail(accumulated, newText, maxOverlapWords)
	return normalizer.JoinSegments(accumulated, tail)
}

// OverlapTail reports lexical overlap independently of how the resulting
// segments will be spaced. No separator is needed between some scripts.
func OverlapTail(accumulated, newText string, maxOverlapWords int) (string, bool) {
	if accumulated == "" || newText == "" {
		return newText, false
	}
	accWords := strings.Fields(accumulated)
	newWords := strings.Fields(newText)
	maxCheck := min(len(accWords), len(newWords))
	if maxOverlapWords > 0 && maxCheck > maxOverlapWords {
		maxCheck = maxOverlapWords
	}

	bestOverlap := 0
	for k := maxCheck; k >= 1; k-- {
		match := true
		for i := range k {
			if NormalizeToken(accWords[len(accWords)-k+i]) != NormalizeToken(newWords[i]) {
				match = false
				break
			}
		}
		if match {
			bestOverlap = k
			break
		}
	}

	_, tail := normalizer.SplitWords(newText, bestOverlap)
	return tail, bestOverlap > 0
}

// WriteWhisperDecodeOptions keeps production and local route probes on the
// same decoding settings. Each transport selects its own response envelope.
func WriteWhisperDecodeOptions(writer *multipart.Writer) error {
	// Whisper.cpp defaults to a temperature fallback ramp. Low-confidence
	// noisy segments can then produce different text for identical audio.
	// Keep the production path deterministic; callers can still recover via
	// the normal provider/strategy fallback instead of sampled decoder retries.
	// Native verbose JSON inserts newlines between segments. Split at
	// words so whitespace normalization cannot turn "512" into "5 12".
	for _, option := range [][2]string{{"temperature", "0"}, {"temperature_inc", "0"}, {"split_on_word", "true"}} {
		if err := writer.WriteField(option[0], option[1]); err != nil {
			return err
		}
	}
	return nil
}
