package capture

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// [REQ:SEO-AUDIT-CORE]
func TestSharingImageRequiresDecodableBytes(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 600, 315))); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if got := inspectImageBytes(raw, "image/png"); got.Status != "pass" || got.Width != 600 || got.Height != 315 || got.Screenshot == "" || got.SHA256 != Digest(raw) {
		t.Fatal(got.Detail)
	}
	if inspectImageBytes(raw, "image/jpeg").Status != "fail" || inspectImageBytes(raw[:len(raw)/2], "image/png").Status != "fail" {
		t.Fatal("mislabeled or truncated image accepted")
	}
	if InspectImage(t.Context(), "http://localhost/image").Status != "fail" {
		t.Fatal("invalid origin accepted")
	}
}
