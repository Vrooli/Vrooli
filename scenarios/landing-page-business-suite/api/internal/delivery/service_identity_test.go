package delivery

import "testing"

func TestSameImmutableObjectIncludesReleaseIdentity(t *testing.T) {
	existing := Artifact{
		SizeBytes: 17, SHA256: "sha256", SHA512: "sha512", ETag: "etag", AppKey: "component",
		ContentType: "application/gzip", OriginalFilename: "component.tar.gz", Platform: "linux",
		ReleaseVersion: "1.2.3",
	}
	if !sameImmutableObject(existing, 17, "sha256", "sha512", "etag", "component", "application/gzip", "component.tar.gz", "linux", "1.2.3") {
		t.Fatal("identical committed artifact identity was not idempotent")
	}
	for name, values := range map[string][5]string{
		"app":          {"other", "application/gzip", "component.tar.gz", "linux", "1.2.3"},
		"content type": {"component", "application/octet-stream", "component.tar.gz", "linux", "1.2.3"},
		"filename":     {"component", "application/gzip", "other.tar.gz", "linux", "1.2.3"},
		"platform":     {"component", "application/gzip", "component.tar.gz", "darwin", "1.2.3"},
		"version":      {"component", "application/gzip", "component.tar.gz", "linux", "2.0.0"},
	} {
		t.Run(name, func(t *testing.T) {
			v := values
			if sameImmutableObject(existing, 17, "sha256", "sha512", "etag", v[0], v[1], v[2], v[3], v[4]) {
				t.Fatal("mismatched release identity was accepted as a retry")
			}
		})
	}
}
