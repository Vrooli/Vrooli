package imagetools

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

var errBadArtwork = errors.New("unreadable or unexpected artwork")

// An HTTP success can still contain a proxy error page or a partial file.
// Identify images by their contents before assigning an extension or saving.
func artworkType(data []byte) (string, error) {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		var svg struct {
			XMLName xml.Name `xml:"svg"`
		}
		if xml.Unmarshal(data, &svg) != nil {
			return "", errBadArtwork
		}
		return "image/svg+xml", nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > (32<<20)/cfg.Height {
		return "", errBadArtwork
	}
	switch format {
	case "png", "jpeg", "webp":
	default:
		return "", errBadArtwork
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return "", errBadArtwork
	}
	return "image/" + format, nil
}

func validateOperation(operation string, data []byte) error {
	if operation == "icon_container" {
		if len(data) > 8 && (bytes.HasPrefix(data, []byte{0, 0, 1, 0}) || bytes.HasPrefix(data, []byte("icns"))) {
			return nil
		}
		return errBadArtwork
	}
	media, err := artworkType(data)
	if err != nil || (operation == "vectorize") != (media == "image/svg+xml") {
		return errBadArtwork
	}
	return nil
}
