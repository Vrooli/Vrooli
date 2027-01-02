package delivery

import (
	"context"
	"io"
	"strings"
	"testing"
)

type longInstallerFixture struct {
	Storage
	bytes *strings.Reader
}

func (f longInstallerFixture) ReadObject(context.Context, string, string) (io.ReadCloser, int64, string, error) {
	return io.NopCloser(f.bytes), 0, "", nil
}

func TestInstallerReadStopsAtObservedSize(t *testing.T) {
	fixture := longInstallerFixture{bytes: strings.NewReader(strings.Repeat("a", 512))}
	if err := verifyStoredObjectBytes(t.Context(), fixture, "bundle", "installer", 64, "", ""); err == nil {
		t.Fatal("accepted bytes beyond the object size")
	}
	if got := 512 - fixture.bytes.Len(); got != 65 {
		t.Fatalf("read %d bytes of a declared 64-byte artifact", got)
	}
}
