package audioformat

// RequiresNativeWhisperDecode reports the formats that Audio Tools decodes
// before dispatch to the packaged local whisper.cpp adapter.
func (c Codec) RequiresNativeWhisperDecode() bool {
	switch c {
	case CodecWebM, CodecOGG, CodecOpus, CodecAAC:
		return true
	default:
		return false
	}
}

// PrepareForWhisper converts batch / per-segment audio into a payload the
// Whisper HTTP endpoint accepts, returning the bytes and a filename whose
// extension matches the container (Whisper keys decoding off the upload's
// content, but a correct extension avoids ambiguity).
//
// Containers pass through untouched. Callers normalize containers that the
// selected backend cannot decode. Canonical PCM is wrapped in a 44-byte WAV
// header without ffmpeg. Unknown codecs return ErrUnknownFormat.
func (e *Engine) PrepareForWhisper(codec Codec, in []byte) (payload []byte, filename string, err error) {
	switch codec {
	case CodecPCMS16LE:
		return encodeWAV(in), "recording.wav", nil
	case CodecUnknown:
		return nil, "", ErrUnknownFormat
	default:
		return in, "recording." + containerExt(codec), nil
	}
}

// containerExt returns the conventional file extension for a container
// codec (used only to name the multipart upload field).
func containerExt(c Codec) string {
	switch c {
	case CodecWAV:
		return "wav"
	case CodecMP3:
		return "mp3"
	case CodecFLAC:
		return "flac"
	case CodecOGG, CodecOpus:
		return "ogg"
	case CodecWebM:
		return "webm"
	case CodecAAC:
		return "m4a"
	default:
		return "bin"
	}
}
