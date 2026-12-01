package stt

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	audiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
)

const (
	streamSampleRate  = 16000
	streamSampleBytes = 2
)

// readStreamPCM normalizes before opening the durable stream. Its ledger
// records the transmitted coordinates before the server's decoder runs.
func (h *handlers) readStreamPCM(ctx context.Context, path, format string) ([]byte, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "" && format != "auto" && format != "pcm_s16le" {
		return nil, fmt.Errorf("--format must be auto or pcm_s16le: %q", format)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) == 0 {
		return nil, errors.New("audio file is empty")
	}

	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case format == "pcm_s16le" || ext == ".pcm" || ext == ".s16le":
	case isRIFFWave(data):
		if pcm := canonicalWAVPCM(data); pcm != nil {
			return pcm, validateStreamPCM(pcm)
		}
		fallthrough
	default:
		// Leave InputFormat unspecified so the Audio Tools transform can
		// distinguish containers such as ADTS AAC and AAC in MP4 itself.
		reply, err := h.audio.Transcode(ctx, connect.NewRequest(&audiov1.TranscodeRequest{
			Audio: data, OutputFormat: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
			SampleRate: streamSampleRate, Channels: 1,
		}))
		if err != nil {
			return nil, cliapp.WrapAPIError("normalize stream audio", err, nil)
		}
		data = reply.Msg.GetAudio()
	}
	return data, validateStreamPCM(data)
}

func validateStreamPCM(data []byte) error {
	if len(data) == 0 || len(data)%streamSampleBytes != 0 {
		return errors.New("stream audio must contain complete 16-bit PCM samples")
	}
	return nil
}

func isRIFFWave(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

// canonicalWAVPCM extracts an unambiguous PCM data chunk from an ordinary
// RIFF file. More complex WAV variants go through the normal transcoder.
func canonicalWAVPCM(data []byte) []byte {
	limit := uint64(binary.LittleEndian.Uint32(data[4:8])) + 8
	if limit < 12 || limit > uint64(len(data)) {
		return nil
	}
	var format, pcm []byte
	for pos := uint64(12); pos < limit; {
		if limit-pos < 8 {
			return nil
		}
		size := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		end := pos + 8 + size
		next := end + size%2
		if next > limit {
			return nil
		}
		switch string(data[pos : pos+4]) {
		case "fmt ":
			if format != nil {
				return nil
			}
			format = data[pos+8 : end]
		case "data":
			if pcm != nil {
				return nil
			}
			pcm = data[pos+8 : end]
		}
		pos = next
	}
	if len(pcm) == 0 || len(format) < 16 ||
		binary.LittleEndian.Uint16(format[0:2]) != 1 ||
		binary.LittleEndian.Uint16(format[2:4]) != 1 ||
		binary.LittleEndian.Uint32(format[4:8]) != streamSampleRate ||
		binary.LittleEndian.Uint32(format[8:12]) != streamSampleRate*streamSampleBytes ||
		binary.LittleEndian.Uint16(format[12:14]) != streamSampleBytes ||
		binary.LittleEndian.Uint16(format[14:16]) != streamSampleBytes*8 {
		return nil
	}
	return pcm
}
