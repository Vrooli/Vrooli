//go:build !cgo || !sherpa_onnx

package main

import "errors"

func newOfflineSTT(_, _ string) (offlineSTT, error) {
	return nil, errors.New("offline STT requires cgo and the sherpa_onnx build tag")
}
