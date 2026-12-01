//go:build cgo && sherpa_onnx

package main

/*
#cgo linux LDFLAGS: -lsherpa-onnx-c-api -lonnxruntime
#cgo darwin LDFLAGS: -lsherpa-onnx-c-api -lonnxruntime
#cgo windows LDFLAGS: -lsherpa-onnx-c-api -lonnxruntime
#include <stdlib.h>
#include <sherpa-onnx/c-api/c-api.h>
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

type nativeStreamingEngine struct {
	// mu protects the recognizer/punctuation lifetimes. CPU operations hold a
	// read lock so independent OnlineStreams can decode concurrently; Close
	// takes the write lock and drains every remaining stream before destruction.
	mu sync.RWMutex
	// backendMu keeps non-CPU providers serialized until their provider-specific
	// concurrent execution has been qualified.
	backendMu sync.Mutex
	// The punctuation instance is shared and remains serialized independently
	// from online stream decoding.
	punctMu          sync.Mutex
	streamsMu        sync.Mutex
	recognizer       *C.SherpaOnnxOnlineRecognizer
	punct            *C.SherpaOnnxOfflinePunctuation
	streams          map[*nativeSTTStream]struct{}
	concurrentDecode bool
	composition      string
}

type nativeSTTStream struct {
	// sherpa OnlineStream is not thread-safe; serialize every operation on this
	// stream while allowing separate CPU streams to use the recognizer together.
	mu                sync.Mutex
	engine            *nativeStreamingEngine
	stream            *C.SherpaOnnxOnlineStream
	totalSamples      int64
	segmentStart      int64
	lastText          string
	closed            bool
	finished          bool
	maxSegmentSamples int64
	finishTailMS      int
	// pcmScratch retains only ordinary packets; oversized packet storage is
	// discarded after AcceptWaveform returns.
	pcmScratch []float32
}

func newStreamingEngineFromEnv() (StreamingSTT, error) {
	modelDir := os.Getenv("SHERPA_ONNX_STREAMING_MODEL_DIR")
	if modelDir == "" {
		dataDir := os.Getenv("RESOURCE_DATA_DIR")
		if dataDir == "" {
			return nil, fmt.Errorf("SHERPA_ONNX_STREAMING_MODEL_DIR or RESOURCE_DATA_DIR is required")
		}
		modelDir = filepath.Join(dataDir, "models", "asr", "sherpa-onnx-streaming-zipformer-en-2023-06-26")
	}
	modelDir, err := filepath.Abs(modelDir)
	if err != nil {
		return nil, fmt.Errorf("resolve streaming model directory: %w", err)
	}
	encoder := resolveStreamingModelFile(modelDir, os.Getenv("SHERPA_ONNX_STREAMING_ENCODER"),
		"encoder-epoch-99-avg-1-chunk-16-left-128.onnx", "encoder-epoch-99-avg-1.int8.onnx", "encoder.onnx")
	decoder := resolveStreamingModelFile(modelDir, os.Getenv("SHERPA_ONNX_STREAMING_DECODER"),
		"decoder-epoch-99-avg-1-chunk-16-left-128.onnx", "decoder-epoch-99-avg-1.onnx", "decoder.onnx")
	joiner := resolveStreamingModelFile(modelDir, os.Getenv("SHERPA_ONNX_STREAMING_JOINER"),
		"joiner-epoch-99-avg-1-chunk-16-left-128.onnx", "joiner-epoch-99-avg-1.int8.onnx", "joiner.onnx")
	tokens := resolveStreamingModelFile(modelDir, os.Getenv("SHERPA_ONNX_STREAMING_TOKENS"), "tokens.txt")
	for label, value := range map[string]string{"encoder": encoder, "decoder": decoder, "joiner": joiner, "tokens": tokens} {
		if _, err := os.Stat(value); err != nil {
			return nil, fmt.Errorf("streaming %s %q is unavailable: %w", label, value, err)
		}
	}

	encoderC := C.CString(encoder)
	decoderC := C.CString(decoder)
	joinerC := C.CString(joiner)
	tokensC := C.CString(tokens)
	provider := strings.ToLower(strings.TrimSpace(envOr("SHERPA_ONNX_PROVIDER", "cpu")))
	providerC := C.CString(provider)
	decodingC := C.CString(envOr("SHERPA_ONNX_STREAMING_DECODING", "greedy_search"))
	modelType := envOr("SHERPA_ONNX_STREAMING_MODEL_TYPE", "zipformer2")
	if modelType == "auto" {
		// An empty model type lets sherpa-onnx infer the online transducer
		// implementation from the model metadata. Some older Zipformer
		// checkpoints predate the Zipformer2 metadata fields.
		modelType = ""
	}
	modelTypeC := C.CString(modelType)
	defer C.free(unsafe.Pointer(encoderC))
	defer C.free(unsafe.Pointer(decoderC))
	defer C.free(unsafe.Pointer(joinerC))
	defer C.free(unsafe.Pointer(tokensC))
	defer C.free(unsafe.Pointer(providerC))
	defer C.free(unsafe.Pointer(decodingC))
	defer C.free(unsafe.Pointer(modelTypeC))

	var config C.SherpaOnnxOnlineRecognizerConfig
	config.feat_config.sample_rate = C.int32_t(streamingSampleRate)
	config.feat_config.feature_dim = C.int32_t(80)
	config.model_config.transducer.encoder = encoderC
	config.model_config.transducer.decoder = decoderC
	config.model_config.transducer.joiner = joinerC
	config.model_config.tokens = tokensC
	config.model_config.provider = providerC
	config.model_config.num_threads = C.int32_t(envInt("SHERPA_ONNX_THREADS", 2))
	config.model_config.model_type = modelTypeC
	config.decoding_method = decodingC
	if envBool("SHERPA_ONNX_STREAMING_ENABLE_ENDPOINT", true) {
		config.enable_endpoint = 1
	}
	config.rule1_min_trailing_silence = C.float(2.4)
	config.rule2_min_trailing_silence = C.float(1.0)
	config.rule3_min_utterance_length = C.float(20)

	recognizer := C.SherpaOnnxCreateOnlineRecognizer(&config)
	if recognizer == nil {
		return nil, fmt.Errorf("sherpa-onnx failed to load streaming model %q", modelDir)
	}
	punctDir := os.Getenv("SHERPA_ONNX_PUNCTUATION_MODEL_DIR")
	if punctDir == "" {
		dataDir := os.Getenv("RESOURCE_DATA_DIR")
		if dataDir == "" {
			C.SherpaOnnxDestroyOnlineRecognizer(recognizer)
			return nil, fmt.Errorf("SHERPA_ONNX_PUNCTUATION_MODEL_DIR or RESOURCE_DATA_DIR is required")
		}
		punctDir = filepath.Join(dataDir, "models", "punctuation", "sherpa-onnx-punct-ct-transformer-zh-en-vocab272727-2024-04-12-int8")
	}
	punctModel := filepath.Join(punctDir, "model.int8.onnx")
	composition, err := streamingComposition(encoder, decoder, joiner, tokens, punctModel)
	if err != nil {
		C.SherpaOnnxDestroyOnlineRecognizer(recognizer)
		return nil, err
	}
	punctModelC := C.CString(punctModel)
	providerPunctC := C.CString(provider)
	var punctConfig C.SherpaOnnxOfflinePunctuationConfig
	punctConfig.model.ct_transformer = punctModelC
	punctConfig.model.num_threads = C.int32_t(envInt("SHERPA_ONNX_THREADS", 2))
	punctConfig.model.provider = providerPunctC
	punct := C.SherpaOnnxCreateOfflinePunctuation(&punctConfig)
	C.free(unsafe.Pointer(punctModelC))
	C.free(unsafe.Pointer(providerPunctC))
	if punct == nil {
		C.SherpaOnnxDestroyOnlineRecognizer(recognizer)
		return nil, fmt.Errorf("sherpa-onnx failed to load punctuation model %q", punctModel)
	}
	return &nativeStreamingEngine{
		recognizer:       recognizer,
		punct:            punct,
		streams:          make(map[*nativeSTTStream]struct{}),
		concurrentDecode: provider == "cpu",
		composition:      composition,
	}, nil
}

func (e *nativeStreamingEngine) CompositionSHA256() string { return e.composition }

func (e *nativeStreamingEngine) NewStream() (STTStream, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.recognizer == nil {
		return nil, fmt.Errorf("streaming recognizer is closed")
	}
	if !e.concurrentDecode {
		e.backendMu.Lock()
		defer e.backendMu.Unlock()
	}
	stream := C.SherpaOnnxCreateOnlineStream(e.recognizer)
	if stream == nil {
		return nil, fmt.Errorf("sherpa-onnx failed to create streaming session")
	}
	maxSeconds := envInt("SHERPA_ONNX_STREAMING_MAX_SEGMENT_SECONDS", 15)
	finishTailMS := boundedFinishTailMS(envNonNegativeInt("SHERPA_ONNX_STREAMING_FINISH_TAIL_MS", defaultStreamingFinishTailMS))
	result := &nativeSTTStream{
		engine:            e,
		stream:            stream,
		maxSegmentSamples: int64(maxSeconds) * streamingSampleRate,
		finishTailMS:      finishTailMS,
	}
	e.streamsMu.Lock()
	e.streams[result] = struct{}{}
	e.streamsMu.Unlock()
	return result, nil
}

// envNonNegativeInt differs from envInt because zero is meaningful for the
// finish tail: it disables synthetic padding and is useful for controlled
// regression comparisons. Most runtime tuning values must stay positive.
func envNonNegativeInt(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func (e *nativeStreamingEngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.streamsMu.Lock()
	for stream := range e.streams {
		stream.mu.Lock()
		if stream.stream != nil {
			C.SherpaOnnxDestroyOnlineStream(stream.stream)
			stream.stream = nil
		}
		stream.closed = true
		stream.mu.Unlock()
		delete(e.streams, stream)
	}
	e.streamsMu.Unlock()
	if e.recognizer != nil {
		if e.punct != nil {
			C.SherpaOnnxDestroyOfflinePunctuation(e.punct)
			e.punct = nil
		}
		C.SherpaOnnxDestroyOnlineRecognizer(e.recognizer)
		e.recognizer = nil
	}
}

func (e *nativeStreamingEngine) punctuate(text string) (string, error) {
	if e.punct == nil || text == "" {
		return text, nil
	}
	e.punctMu.Lock()
	defer e.punctMu.Unlock()
	textC := C.CString(text)
	defer C.free(unsafe.Pointer(textC))
	result := C.SherpaOfflinePunctuationAddPunct(e.punct, textC)
	if result == nil {
		return "", fmt.Errorf("sherpa-onnx punctuation returned no text")
	}
	punctuated := C.GoString(result)
	C.SherpaOfflinePunctuationFreeText(result)
	return punctuated, nil
}

func (s *nativeSTTStream) AcceptPCM(ctx context.Context, pcm []byte) ([]STTEvent, error) {
	if len(pcm)%2 != 0 {
		return nil, fmt.Errorf("PCM frame has odd byte length")
	}
	if len(pcm) == 0 {
		return nil, nil
	}
	s.engine.mu.RLock()
	defer s.engine.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fmt.Errorf("streaming session is closed")
	}
	if s.finished {
		return nil, fmt.Errorf("streaming session is already finished")
	}
	if s.engine.recognizer == nil || s.stream == nil {
		return nil, fmt.Errorf("streaming recognizer is closed")
	}
	if !s.engine.concurrentDecode {
		s.engine.backendMu.Lock()
		defer s.engine.backendMu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	samples := decodePCM16LE(s.pcmScratch, pcm)
	C.SherpaOnnxOnlineStreamAcceptWaveform(s.stream, C.int32_t(streamingSampleRate), (*C.float)(unsafe.Pointer(&samples[0])), C.int32_t(len(samples)))
	s.pcmScratch = retainPCMScratch(samples)
	s.totalSamples += int64(len(samples))
	return s.collectLocked(ctx, false)
}

func (s *nativeSTTStream) Finish(ctx context.Context) ([]STTEvent, error) {
	s.engine.mu.RLock()
	defer s.engine.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.finished {
		return nil, nil
	}
	if s.engine.recognizer == nil || s.stream == nil {
		return nil, fmt.Errorf("streaming recognizer is closed")
	}
	if !s.engine.concurrentDecode {
		s.engine.backendMu.Lock()
		defer s.engine.backendMu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.finishInputLocked()
	s.finished = true
	return s.collectLocked(ctx, true)
}

func (s *nativeSTTStream) finishInputLocked() {
	// The online transducer needs right context to settle its last tokens.
	// Synthetic samples never change the client PCM cursor or segment time.
	finishOnlineInput(s.finishTailMS, streamingSampleRate, func(tail []float32) {
		C.SherpaOnnxOnlineStreamAcceptWaveform(s.stream, C.int32_t(streamingSampleRate), (*C.float)(unsafe.Pointer(&tail[0])), C.int32_t(len(tail)))
	}, func() {
		C.SherpaOnnxOnlineStreamInputFinished(s.stream)
	})
}

func (s *nativeSTTStream) decodeLocked(ctx context.Context) error {
	for C.SherpaOnnxIsOnlineStreamReady(s.engine.recognizer, s.stream) != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		C.SherpaOnnxDecodeOnlineStream(s.engine.recognizer, s.stream)
	}
	return ctx.Err()
}

func (s *nativeSTTStream) collectLocked(ctx context.Context, finished bool) ([]STTEvent, error) {
	if err := s.decodeLocked(ctx); err != nil {
		return nil, err
	}
	endpoint := C.SherpaOnnxOnlineStreamIsEndpoint(s.engine.recognizer, s.stream) != 0
	force := !finished && !endpoint && s.maxSegmentSamples > 0 && s.totalSamples-s.segmentStart >= s.maxSegmentSamples
	if force {
		// A duration cap can cut speech before the decoder has consumed its
		// right context. Drain this segment before committing and rotating.
		s.finishInputLocked()
		if err := s.decodeLocked(ctx); err != nil {
			return nil, err
		}
	}
	result := C.SherpaOnnxGetOnlineStreamResult(s.engine.recognizer, s.stream)
	if result == nil {
		return nil, fmt.Errorf("sherpa-onnx returned no streaming result")
	}
	text := C.GoString(result.text)
	C.SherpaOnnxDestroyOnlineRecognizerResult(result)
	if text == "" {
		if finished || endpoint || force {
			return nil, s.resetLocked(force)
		}
		return nil, nil
	}
	if !finished && !endpoint && !force {
		if text == s.lastText {
			return nil, nil
		}
		s.lastText = text
		return []STTEvent{{Text: text, StartSample: s.segmentStart, EndSample: s.totalSamples}}, nil
	}
	event := STTEvent{Text: text, Final: true, StartSample: s.segmentStart, EndSample: s.totalSamples}
	punctuated, err := s.engine.punctuate(text)
	if err != nil {
		return nil, err
	}
	event.Text = restoreCapitalization(restoreSentenceSpacing(text, normalizePunctuation(punctuated)))
	if err := s.resetLocked(force); err != nil {
		return nil, err
	}
	return []STTEvent{event}, nil
}

func (s *nativeSTTStream) resetLocked(inputFinished bool) error {
	if inputFinished {
		// InputFinished closes the feature stream. A recognizer reset only
		// resets decoding state, so subsequent audio needs a new stream.
		next := C.SherpaOnnxCreateOnlineStream(s.engine.recognizer)
		if next == nil {
			return fmt.Errorf("sherpa-onnx failed to reopen streaming session at segment boundary")
		}
		C.SherpaOnnxDestroyOnlineStream(s.stream)
		s.stream = next
	} else {
		C.SherpaOnnxOnlineStreamReset(s.engine.recognizer, s.stream)
	}
	s.segmentStart = s.totalSamples
	s.lastText = ""
	return nil
}

func (s *nativeSTTStream) Close() {
	s.engine.mu.RLock()
	defer s.engine.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if !s.engine.concurrentDecode {
		s.engine.backendMu.Lock()
		defer s.engine.backendMu.Unlock()
	}
	if s.stream != nil {
		C.SherpaOnnxDestroyOnlineStream(s.stream)
		s.stream = nil
	}
	s.closed = true
	s.engine.streamsMu.Lock()
	delete(s.engine.streams, s)
	s.engine.streamsMu.Unlock()
}
