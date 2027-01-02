package appdatahelper

import (
	"bytes"
	"testing"
)

func TestEmbeddedDexMatchesPinnedDigest(t *testing.T) {
	if len(Dex) == 0 {
		t.Fatal("embedded dex is empty")
	}
	if !bytes.HasPrefix(Dex, []byte("dex\n")) {
		t.Fatalf("embedded helper is not a dex: %q", Dex[:min(8, len(Dex))])
	}
	if got := Digest(); got != DexSHA256 {
		t.Fatalf("embedded dex digest = %s, pinned = %s; rebuild through build.sh and update the pin", got, DexSHA256)
	}
}
