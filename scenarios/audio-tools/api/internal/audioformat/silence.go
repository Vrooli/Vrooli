package audioformat

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

const (
	maxSilenceProbeBytes = 10 << 20
	maxSilenceProbeTime  = time.Second
)

// IsExactPCMSilence requires complete canonical samples. Even a single
// nonzero bit keeps quiet speech eligible for processing.
func IsExactPCMSilence(in []byte) bool {
	return len(in) > 0 && len(in)%CanonicalBytesPerSample == 0 && allSamplesEqual(in, 0)
}

// IsExactWhisperSilence proves that a complete local Whisper input consists
// of zero-valued samples. An unknown format, failed decode, or exhausted
// probe budget leaves the original input eligible for native recognition.
func (e *Engine) IsExactWhisperSilence(ctx context.Context, codec Codec, in []byte) bool {
	if codec == CodecPCMS16LE {
		return IsExactPCMSilence(in)
	}
	if codec == CodecWAV {
		if samples, zero := integerWAVSamples(in); samples != nil {
			return allSamplesEqual(samples, zero)
		}
	}
	switch codec {
	case CodecWAV, CodecFLAC, CodecMP3:
	default:
		return false
	}
	if len(in) == 0 || len(in) > maxSilenceProbeBytes || !e.hasFfmpeg() {
		return false
	}
	// Keep every channel and the source sample rate. Downmixing could cancel
	// opposing channels, and reducing sample precision could round real audio
	// to zero. The native request still gets the untouched input on uncertainty.
	ctx, cancel := context.WithTimeout(ctx, maxSilenceProbeTime)
	defer cancel()
	proc, err := e.process.Start(ctx, "ffmpeg", []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-filter_threads", "1",
		"-xerror", "-err_detect", "explode", "-protocol_whitelist", "pipe", "-threads", "1", "-f", codec.String(), "-i", "pipe:0",
		"-map", "0:a", "-f", "f64le", "-c:a", "pcm_f64le", "-flush_packets", "1", "pipe:1"})
	if err != nil {
		return false
	}
	var inputErr error
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		_, err := io.Copy(proc, bytes.NewReader(in))
		inputErr = errors.Join(err, proc.CloseInput())
	}()
	defer func() {
		_ = proc.Close()
		<-inputDone
	}()
	var pcm [streamReadChunk]byte
	for decoded := 0; ; {
		// Read one byte beyond the budget only to distinguish EOF from overflow.
		n, err := io.ReadFull(proc, pcm[:min(len(pcm), maxSilenceProbeBytes-decoded+1)])
		decoded += n
		if decoded > maxSilenceProbeBytes || !zeroFloatSamples(pcm[:n]) {
			return false
		}
		switch err {
		case nil:
		case io.EOF, io.ErrUnexpectedEOF:
			<-inputDone
			return decoded > 0 && inputErr == nil && ctx.Err() == nil
		default:
			return false
		}
	}
}

func zeroFloatSamples(pcm []byte) bool {
	if len(pcm)%8 != 0 {
		return false
	}
	for offset := 0; offset < len(pcm); offset += 8 {
		// IEEE 754 positive and negative zero are both silent.
		if binary.LittleEndian.Uint64(pcm[offset:])&0x7fffffffffffffff != 0 {
			return false
		}
	}
	return true
}

func allSamplesEqual(data []byte, value byte) bool {
	for _, b := range data {
		if b != value {
			return false
		}
	}
	return true
}

// integerWAVSamples recognizes complete ordinary RIFF integer PCM without
// launching a decoder. Other WAVE layouts require a decoder to prove silence.
func integerWAVSamples(in []byte) (samples []byte, zero byte) {
	if len(in) < 12 || string(in[:4]) != "RIFF" || string(in[8:12]) != "WAVE" ||
		uint64(binary.LittleEndian.Uint32(in[4:8]))+8 != uint64(len(in)) {
		return nil, 0
	}
	var alignment int
	for in = in[12:]; len(in) > 0; {
		if len(in) < 8 {
			return nil, 0
		}
		size := uint64(binary.LittleEndian.Uint32(in[4:8]))
		paddedSize := size + size%2
		if paddedSize > uint64(len(in)-8) {
			return nil, 0
		}
		chunk := in[8 : 8+size]
		switch string(in[:4]) {
		case "fmt ":
			if alignment != 0 || len(chunk) != 16 || binary.LittleEndian.Uint16(chunk[:2]) != 1 {
				return nil, 0
			}
			channels := int(binary.LittleEndian.Uint16(chunk[2:4]))
			rate := uint64(binary.LittleEndian.Uint32(chunk[4:8]))
			bits := int(binary.LittleEndian.Uint16(chunk[14:16]))
			if channels < 1 || rate == 0 || (bits != 8 && bits != 16 && bits != 24 && bits != 32) {
				return nil, 0
			}
			alignment = channels * (bits / 8)
			if int(binary.LittleEndian.Uint16(chunk[12:14])) != alignment ||
				uint64(binary.LittleEndian.Uint32(chunk[8:12])) != rate*uint64(alignment) {
				return nil, 0
			}
			if bits == 8 {
				zero = 0x80
			}
		case "data":
			if samples != nil || alignment == 0 || len(chunk) == 0 || len(chunk)%alignment != 0 {
				return nil, 0
			}
			samples = chunk
		case "LIST":
			if len(chunk) < 4 || string(chunk[:4]) != "INFO" {
				return nil, 0
			}
		case "JUNK", "PAD ", "bext", "cue ", "smpl":
		default:
			return nil, 0
		}
		in = in[8+paddedSize:]
	}
	return samples, zero
}
