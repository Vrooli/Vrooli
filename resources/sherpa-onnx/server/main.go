package main

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

func main() {
	var engine TTS
	if envBool("SHERPA_ONNX_TTS_ENABLED", true) {
		loaded, err := newEngineFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		engine = loaded
		defer engine.Close()
	} else {
		fmt.Fprintln(os.Stderr, "TTS disabled by SHERPA_ONNX_TTS_ENABLED=false")
	}
	var streaming StreamingSTT
	if envBool("SHERPA_ONNX_STREAMING_ENABLED", true) {
		loaded, err := newStreamingEngineFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, "streaming STT disabled:", err)
		} else {
			streaming = limitStreaming(loaded, streamingSessionLimit())
			defer streaming.Close()
		}
	}
	var speaker SpeakerRuntime
	if envBool("SHERPA_ONNX_SPEAKER_ENABLED", true) {
		loaded, err := newSpeakerRuntimeFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, "speaker runtime disabled:", err)
		} else {
			speaker = loaded
			defer speaker.Close()
		}
	} else {
		fmt.Fprintln(os.Stderr, "speaker runtime disabled by SHERPA_ONNX_SPEAKER_ENABLED=false")
	}
	var offline offlineSTT
	if dir := strings.TrimSpace(os.Getenv("SHERPA_ONNX_OFFLINE_MODEL_DIR")); dir != "" {
		loaded, err := newOfflineSTT(dir, os.Getenv("SHERPA_ONNX_OFFLINE_MODEL_KIND"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "offline STT disabled:", err)
		} else {
			offline = loaded
			defer offline.Close()
		}
	}
	addr := envOr("RESOURCE_LISTEN_ADDR", "127.0.0.1:8881")
	handler := newSpeechServiceHandler(engine, newFFmpegEncoder(), streaming, speaker, offline)
	if err := http.ListenAndServe(addr, handler); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func streamingSessionLimit() int {
	const fallback = 4
	value := strings.TrimSpace(os.Getenv("SHERPA_ONNX_STREAMING_MAX_SESSIONS"))
	if value == "" {
		return fallback
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > 64 {
		fmt.Fprintf(os.Stderr, "invalid SHERPA_ONNX_STREAMING_MAX_SESSIONS %q; using %d\n", value, fallback)
		return fallback
	}
	return limit
}
