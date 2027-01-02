package publication

import "testing"

func TestMatchedMedia(t *testing.T) {
	cut := Media{"portrait", "", "video/mp4", "studio", "v1"}
	cover := Media{"portrait-thumbnail", "", "image/jpeg", "studio", "v1"}
	captions := Media{"portrait-captions", "en-US", "text/vtt", "studio", "v1"}
	for _, items := range [][]Media{{cut}, {cut, cover}, {cut, captions}, {cut, cover, captions}} {
		if err := CheckVideoPackage(items); err != nil {
			t.Fatal(err)
		}
	}
	wrong := cover
	wrong.Role = "thumbnail"
	stale := captions
	stale.ProducerVersion = "v2"
	missing := captions
	missing.Language = ""
	for _, items := range [][]Media{nil, {cover}, {cut, wrong}, {cut, stale}, {cut, missing}, {cut, cover, cover}, {cut, captions, cover}, {cut, cover, captions, captions}} {
		if err := CheckVideoPackage(items); err == nil {
			t.Errorf("unexpectedly allowed %v", items)
		}
	}
}
