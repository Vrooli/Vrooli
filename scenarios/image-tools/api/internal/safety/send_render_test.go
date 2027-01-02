package safety

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/stretchr/testify/require"
	"image-tools/internal/ops"
)

func renderedPicture(t *testing.T, raw []byte, request SendRequest) image.Image {
	t.Helper()
	output, err := render(raw, request)
	require.NoError(t, err)
	require.NotContains(t, string(output), "Exif\x00\x00")
	img, _, err := ops.Decode(output)
	require.NoError(t, err)
	return img
}

func TestExportBakesInPhoneOrientationBeforeStrippingMetadata(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 48, 24))
	draw.Draw(src, image.Rect(0, 0, 24, 24), image.White, image.Point{}, draw.Src)
	raw, err := ops.Encode(src, "jpeg", ops.EncodeOptions{})
	require.NoError(t, err)
	// Little-endian TIFF IFD with one orientation tag (6 = rotate 90° clockwise).
	exif := []byte("\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	photo := bytes.Join([][]byte{raw[:2], exif, raw[2:]}, nil)
	got := renderedPicture(t, photo, SendRequest{Format: "jpeg", Width: 24, Height: 48, Fit: "contain"})
	require.Equal(t, image.Rect(0, 0, 24, 48), got.Bounds())
	require.Greater(t, color.GrayModel.Convert(got.At(12, 6)).(color.Gray).Y, uint8(240))
	require.Less(t, color.GrayModel.Convert(got.At(12, 40)).(color.Gray).Y, uint8(15))
}

func TestExportFitHonoursRoundedPreviewWithoutStretchingOrUpscaling(t *testing.T) {
	raw, err := ops.Encode(image.NewNRGBA(image.Rect(0, 0, 300, 200)), "png", ops.EncodeOptions{})
	require.NoError(t, err)
	for _, test := range []struct{ w, h, outW, outH int }{
		{128, 85, 128, 85}, {128, 128, 128, 85}, {512, 512, 300, 200},
	} {
		img := renderedPicture(t, raw, SendRequest{Format: "png", Width: test.w, Height: test.h, Fit: "contain"})
		require.Equal(t, image.Rect(0, 0, test.outW, test.outH), img.Bounds())
		require.Equal(t, color.NRGBA{}, color.NRGBAModel.Convert(img.At(0, 0)))
	}
}

func TestExportJPEGUsesWhiteForTransparentPixels(t *testing.T) {
	raw, err := ops.Encode(image.NewNRGBA(image.Rect(0, 0, 32, 32)), "png", ops.EncodeOptions{})
	require.NoError(t, err)
	img := renderedPicture(t, raw, SendRequest{Format: "jpeg"})
	require.Greater(t, color.GrayModel.Convert(img.At(0, 0)).(color.Gray).Y, uint8(250))
}

func TestSendQuestionsFollowPendingRulesAndNeverOverrideARefusal(t *testing.T) {
	answer := Answer{Verdict: "ask", Because: []Reason{{ID: "source-sell-ask"}, {ID: "model-sell-ask"}, {ID: "public-real"}, {ID: "likeness"}}}
	require.ElementsMatch(t, []string{"terms", "likeness"}, sendConfirmations(answer))
	answer.Verdict = "refuse"
	require.Empty(t, sendConfirmations(answer))
}
