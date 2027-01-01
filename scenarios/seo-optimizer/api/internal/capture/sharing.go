package capture

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"mime"
)

// SharingImage records the exact bytes behind the preview. An unreachable
// origin cannot establish that the publisher supplied a broken image.
type SharingImage struct {
	Evidence
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

func InspectImage(ctx context.Context, address string) *SharingImage {
	img, _ := InspectImageWithBytes(ctx, address)
	return img
}

// InspectImageWithBytes returns the exact decoded file for a private receipt.
func InspectImageWithBytes(ctx context.Context, address string) (*SharingImage, []byte) {
	u, err := PublicURL(address)
	if err != nil || u.Scheme != "https" {
		return &SharingImage{Evidence: Evidence{Status: "fail", Detail: "Supply a public HTTPS sharing image without credentials."}}, nil
	}
	res, raw, err := fetch(ctx, u, "image/jpeg,image/png", 5<<20)
	if err != nil {
		status := "unknown"
		if res != nil && (res.StatusCode == 404 || res.StatusCode == 410) {
			status = "fail"
		}
		return &SharingImage{Evidence: Evidence{Status: status, Detail: "Could not verify the sharing image. " + err.Error()}}, nil
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	img := inspectImageBytes(raw, kind)
	if img.Status != "pass" {
		return img, nil
	}
	return img, raw
}
func inspectImageBytes(raw []byte, kind string) *SharingImage {
	result := &SharingImage{Evidence: Evidence{SHA256: Digest(raw), Status: "fail", Detail: "Provide a complete PNG or JPEG with a matching media type."}}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || "image/"+format != kind {
		return result
	}
	result.Width, result.Height = cfg.Width, cfg.Height
	if len(raw) > 5<<20 || cfg.Width < 600 || cfg.Height < 315 || cfg.Width > 4096 || cfg.Height > 4096 {
		result.Detail = "Use a sharing image between 600×315 and 4096×4096, up to 5 MiB."
		return result
	}
	if _, _, err = image.Decode(bytes.NewReader(raw)); err != nil {
		return result
	}
	result.Status = "pass"
	result.Detail = fmt.Sprintf("%d × %d · %s · %d bytes", cfg.Width, cfg.Height, format, len(raw))
	result.Screenshot = thumbnail(raw)
	return result
}
