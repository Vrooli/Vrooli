package credentials

import (
	"io"
	"os"
	"testing"
)

func TestAStoreIsMadeWithNobodyThere(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if passphrase, err := storePassphrase(null, io.Discard); err != nil || passphrase != "" {
		t.Fatalf("got %q, %v; want no passphrase and no question", passphrase, err)
	}
}
