package video

import "image-tools/internal/opid"

const (
	GenerateOperation   = opid.TextToVideo
	FaceSwapOperation   = opid.VideoFaceSwap
	AppearanceOperation = opid.VideoAppearanceTransfer
	DeblurOperation     = opid.VideoDeblur
)
