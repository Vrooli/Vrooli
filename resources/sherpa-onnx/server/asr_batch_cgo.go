//go:build cgo && sherpa_onnx

package main

/*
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
	"unsafe"
)

type nativeOfflineSTT struct {
	recognizer  *C.SherpaOnnxOfflineRecognizer
	composition string
}

func newOfflineSTT(dir, kind string) (offlineSTT, error) {
	var config C.SherpaOnnxOfflineRecognizerConfig
	dim, err := strconv.Atoi(os.Getenv("SHERPA_ONNX_OFFLINE_FEATURE_DIM"))
	if err != nil || (dim != 80 && dim != 128) {
		return nil, fmt.Errorf("SHERPA_ONNX_OFFLINE_FEATURE_DIM must be 80 or 128")
	}
	var allocated []*C.char
	defer func() {
		for _, value := range allocated {
			C.free(unsafe.Pointer(value))
		}
	}()
	cstring := func(value string) *C.char {
		result := C.CString(value)
		allocated = append(allocated, result)
		return result
	}
	var files []string
	switch kind {
	case "nemo_ctc":
		files = []string{"model.int8.onnx"}
	case "transducer":
		files = []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx"}
	default:
		return nil, fmt.Errorf("unknown offline recognizer kind %q", kind)
	}
	files = append(files, "tokens.txt")
	paths := make([]*C.char, 0, len(files))
	for _, name := range files {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("offline model file %q is missing or invalid", path)
		}
		paths = append(paths, cstring(path))
	}
	config.feat_config.sample_rate = C.int32_t(streamingSampleRate)
	config.feat_config.feature_dim = C.int32_t(dim)
	config.decoding_method = cstring("greedy_search")
	config.model_config.provider = cstring("cpu")
	config.model_config.num_threads = offlineSTTThreads
	config.model_config.tokens = paths[len(paths)-1]
	if kind == "nemo_ctc" {
		config.model_config.model_type = cstring("nemo_ctc")
		config.model_config.nemo_ctc.model = paths[0]
	} else {
		config.model_config.model_type = cstring("nemo_transducer")
		config.model_config.transducer.encoder = paths[0]
		config.model_config.transducer.decoder = paths[1]
		config.model_config.transducer.joiner = paths[2]
	}
	composition, err := offlineComposition(dir, kind, dim, files)
	if err != nil {
		return nil, err
	}
	if expected := os.Getenv("SHERPA_ONNX_OFFLINE_COMPOSITION_SHA256"); expected != "" && expected != composition {
		return nil, fmt.Errorf("offline model composition mismatch: got %s, want %s", composition, expected)
	}
	recognizer := C.SherpaOnnxCreateOfflineRecognizer(&config)
	if recognizer == nil {
		return nil, fmt.Errorf("could not load offline recognizer in %q", dir)
	}
	return &nativeOfflineSTT{recognizer: recognizer, composition: composition}, nil
}

func (e *nativeOfflineSTT) Transcribe(ctx context.Context, samples []float32) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	stream := C.SherpaOnnxCreateOfflineStream(e.recognizer)
	if stream == nil {
		return "", fmt.Errorf("could not create offline stream")
	}
	defer C.SherpaOnnxDestroyOfflineStream(stream)
	C.SherpaOnnxAcceptWaveformOffline(stream, C.int32_t(streamingSampleRate), (*C.float)(unsafe.Pointer(&samples[0])), C.int32_t(len(samples)))
	C.SherpaOnnxDecodeOfflineStream(e.recognizer, stream)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	result := C.SherpaOnnxGetOfflineStreamResult(stream)
	if result == nil {
		return "", fmt.Errorf("offline decoder returned no result")
	}
	defer C.SherpaOnnxDestroyOfflineRecognizerResult(result)
	return C.GoString(result.text), nil
}

func (e *nativeOfflineSTT) CompositionSHA256() string { return e.composition }

func (e *nativeOfflineSTT) Close() { C.SherpaOnnxDestroyOfflineRecognizer(e.recognizer) }
