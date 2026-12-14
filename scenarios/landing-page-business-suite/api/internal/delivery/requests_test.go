package delivery

import (
	"strings"
	"testing"
)

func TestBuildObjectKeyUsesStableDigestForIdempotentUploads(t *testing.T) {
	req := PresignUploadRequest{
		Filename: "component.tar.gz", AppKey: "sample-component", Platform: "linux-x64",
		ReleaseVersion: "1.2.3", IdempotencyKey: strings.Repeat("a", 64),
	}
	first, err := BuildObjectKey(StorageSettings{DefaultPrefix: "releases/"}, "bundle", req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildObjectKey(StorageSettings{DefaultPrefix: "releases/"}, "bundle", req)
	if err != nil || first != second {
		t.Fatalf("same signed bytes produced unstable keys: %q %q (%v)", first, second, err)
	}
	if !strings.Contains(first, "sha256-"+req.IdempotencyKey+"-component.tar.gz") {
		t.Fatalf("stable digest missing from object identity: %q", first)
	}
	req.IdempotencyKey = "not-a-sha256"
	if _, err := BuildObjectKey(StorageSettings{}, "bundle", req); err == nil {
		t.Fatal("invalid idempotency key accepted")
	}
}
