// Package desktopvideo encodes bounded native desktop frames for WebRTC.
package desktopvideo

import (
	"context"
	"errors"
)

const maxFrameBytes = 64 << 20

var ErrEncode = errors.New("desktop VP8 encode failed")

// EncodeRGBA makes a single, independently decodable picture. Live viewers
// reuse a VP8Encoder for their session instead.
func EncodeRGBA(ctx context.Context, width, height int, frame []byte) ([]byte, error) {
	var encoder VP8Encoder
	defer encoder.Close()
	return encoder.EncodeRGBA(ctx, width, height, frame)
}
