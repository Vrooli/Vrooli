package audioformat

import "errors"

// ErrUnknownFormat is returned by Detect when the codec was neither
// declared nor sniffable from the leading bytes. The substrate never
// guesses — an undeclared, unrecognized stream is a typed failure so the
// caller can reject it instead of feeding corrupt bytes to a strategy.
var ErrUnknownFormat = errors.New("audio-tools/audioformat: could not determine audio codec (declare input_format)")

// ErrFfmpegRequired is returned when a non-PCM codec must be decoded or a
// non-WAV container must be encoded but ffmpeg is unavailable. Callers map
// this to a capability decision (STT: BufferedFallback; TTS: FailedPrecondition).
var ErrFfmpegRequired = errors.New("audio-tools/audioformat: ffmpeg required for this codec")

// ErrPCMOutputLimit indicates a compressed batch upload expands beyond its decoded size limit.
var ErrPCMOutputLimit = errors.New("audio-tools/audioformat: decoded audio exceeds the short transcription limit")

// ErrUnsupportedOutput is returned by Encode for an output format outside
// the {mp3,wav,opus,flac} set.
var ErrUnsupportedOutput = errors.New("audio-tools/audioformat: unsupported output format")

// ErrStreamDecode is wrapped around a decode subprocess failure observed while
// frames were streaming. Callers must surface it: a closed Frames channel alone
// is indistinguishable from a clean end-of-stream, so treating it as EOF
// silently truncates the turn and marks incomplete audio as complete.
var ErrStreamDecode = errors.New("audio-tools/audioformat: stream decode failed")
