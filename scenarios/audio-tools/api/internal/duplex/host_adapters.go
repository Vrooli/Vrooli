package duplex

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"

	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/chain"
)

const maxLocalTurnPCMBytes = 16 << 20 // ~8 minutes of 16 kHz mono PCM16

// ChainSTT adapts the existing local STT chain to the streaming recognizer
// seam. Recognition runs on the final turn audio (the existing local Whisper
// engine is unary), so latency is honest host-engine latency rather than a
// fabricated streaming partial.
type ChainSTT struct {
	Chain *sttchain.Chain
}

func (a *ChainSTT) Start(ctx context.Context, request Request) (RecognizerSession, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if a == nil || a.Chain == nil {
		return nil, errors.New("audio-tools/duplex: local STT chain is not configured")
	}
	return &chainSTTSession{ctx: ctx, chain: a.Chain, language: request.Language}, nil
}

type chainSTTSession struct {
	ctx      context.Context
	chain    *sttchain.Chain
	language string
	mu       sync.Mutex
	pcm      []byte
}

func (s *chainSTTSession) Accept(frame []byte) error {
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pcm)+len(frame) > maxLocalTurnPCMBytes {
		return errors.New("audio-tools/duplex: local turn exceeds bounded audio buffer")
	}
	s.pcm = append(s.pcm, frame...)
	return nil
}

func (s *chainSTTSession) Partial() string { return "" }

func (s *chainSTTSession) Finish() (string, error) {
	s.mu.Lock()
	pcm := append([]byte(nil), s.pcm...)
	s.mu.Unlock()
	if len(pcm) == 0 {
		return "", nil
	}
	wav := audioformat.WAVFromPCM16Mono(pcm, localSampleRate)
	result, err := s.chain.Execute(s.ctx, sttchain.Request{
		Audio: wav, Format: "wav", Language: s.language, SkipSpeakerVerification: true,
	})
	if err != nil {
		return "", fmt.Errorf("local STT chain: %w", err)
	}
	return strings.TrimSpace(result.Text), nil
}

func (s *chainSTTSession) Close() error { return nil }

// ChainTTS adapts the existing local TTS chain to the streaming synthesizer
// seam. The local Kokoro engine synthesizes the whole reply before its first
// frame; playback then paces 20 ms frames as real audio would.
type ChainTTS struct {
	Chain *ttschain.Chain
}

func (a *ChainTTS) Start(ctx context.Context, request Request, text string) (SpeechStream, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if a == nil || a.Chain == nil {
		return nil, errors.New("audio-tools/duplex: local TTS chain is not configured")
	}
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("audio-tools/duplex: synthesis text is empty")
	}
	result, err := a.Chain.Execute(ctx, ttschain.Request{
		Text: text, Voice: request.Voice, ResponseFormat: "wav", LocalOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("local TTS chain: %w", err)
	}
	pcm, rate, err := PCMFromWAV(result.Audio)
	if err != nil {
		return nil, err
	}
	frameBytes := int(rate) / 1000 * localFrameMs * 2
	if frameBytes <= 0 {
		return nil, errors.New("audio-tools/duplex: invalid local TTS sample rate")
	}
	frames := make([][]byte, 0, len(pcm)/frameBytes+1)
	for off := 0; off < len(pcm); off += frameBytes {
		end := off + frameBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		frames = append(frames, append([]byte(nil), pcm[off:end]...))
	}
	return &bufferedSpeechStream{ctx: ctx, frames: frames, sampleRate: rate}, nil
}

type bufferedSpeechStream struct {
	ctx        context.Context
	frames     [][]byte
	sampleRate int
	index      int
}

func (s *bufferedSpeechStream) Next(ctx context.Context) ([]byte, bool, error) {
	if err := s.ctx.Err(); err != nil {
		return nil, false, err
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if s.index >= len(s.frames) {
		return nil, false, nil
	}
	f := s.frames[s.index]
	s.index++
	return append([]byte(nil), f...), true, nil
}
func (s *bufferedSpeechStream) Cancel()           {}
func (s *bufferedSpeechStream) Close() error      { return nil }
func (s *bufferedSpeechStream) SampleRate() int32 { return int32(s.sampleRate) }

// PCMFromWAV extracts mono PCM16 samples and sample rate from a RIFF/WAVE
// container. It rejects non-WAV data so a wrong provider format fails closed.
func PCMFromWAV(wav []byte) ([]byte, int, error) {
	if len(wav) < 12 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, 0, errors.New("audio-tools/duplex: local TTS returned non-WAV audio")
	}
	offset := 12
	sampleRate := 0
	var data []byte
	for offset+8 <= len(wav) {
		id := string(wav[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(wav[offset+4 : offset+8]))
		bodyStart := offset + 8
		bodyEnd := bodyStart + size
		if bodyEnd > len(wav) {
			bodyEnd = len(wav)
		}
		switch id {
		case "fmt ":
			if bodyEnd-bodyStart >= 12 {
				channels := int(binary.LittleEndian.Uint16(wav[bodyStart+2 : bodyStart+4]))
				sampleRate = int(binary.LittleEndian.Uint32(wav[bodyStart+4 : bodyStart+8]))
				bits := int(binary.LittleEndian.Uint16(wav[bodyStart+14 : bodyStart+16]))
				if channels != 1 || bits != 16 {
					return nil, 0, fmt.Errorf("audio-tools/duplex: unsupported local TTS WAV (%d channels, %d bits)", channels, bits)
				}
			}
		case "data":
			data = append([]byte(nil), wav[bodyStart:bodyEnd]...)
		}
		offset = bodyEnd
		if size%2 == 1 {
			offset++
		}
	}
	if sampleRate <= 0 || len(data) == 0 {
		return nil, 0, errors.New("audio-tools/duplex: local TTS WAV has no PCM data")
	}
	return data, sampleRate, nil
}
