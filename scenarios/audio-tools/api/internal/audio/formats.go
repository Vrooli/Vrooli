package audio

import "strconv"

// CanonicalPCMSampleRate is the rate of the raw mono PCM format shared by
// audio transforms and STT. Container formats carry their own input geometry.
const CanonicalPCMSampleRate = 16000

func inputFormatArgs(format string) []string {
	if format == "" {
		return nil
	}
	args := []string{"-f", demuxerFor(format)}
	if format == "pcm_s16le" {
		args = append(args, "-sample_rate", strconv.Itoa(CanonicalPCMSampleRate), "-ch_layout", "mono")
	}
	return args
}

// Container inputs can be detected from their bytes. Preserve that behavior
// on paths where the format also selects the output container.
func rawPCMInputArgs(format string) []string {
	if format != "pcm_s16le" {
		return nil
	}
	return inputFormatArgs(format)
}

// Canonical AudioFormat short-codes (see handlers/audio/mappers.go) mostly
// match ffmpeg muxer/demuxer names, but not all of them. These helpers
// translate the exceptions once, at argv-construction time, so every
// operation and every caller stays consistent.
//
// Verified against ffmpeg 6.1 (`ffmpeg -hide_banner -muxers`):
// there is no "aac" muxer — raw AAC elementary streams are produced by
// the "adts" muxer (content type audio/aac). Likewise there is no
// "opus" demuxer — Opus always travels inside an Ogg container, which
// the "ogg" demuxer reads.

// muxerFor maps an AudioFormat short-code to the ffmpeg muxer that
// emits that format on stdout.
func muxerFor(format string) string {
	switch format {
	case "aac":
		return "adts"
	case "pcm_s16le":
		return "s16le"
	default:
		return format
	}
}

// demuxerFor maps an AudioFormat short-code to the ffmpeg demuxer that
// reads that format from a file or pipe.
func demuxerFor(format string) string {
	switch format {
	case "opus":
		return "ogg"
	case "pcm_s16le":
		return "s16le"
	default:
		return format
	}
}
