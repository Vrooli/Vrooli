package windowsevidence

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func packZip(t *testing.T, extraNames ...string) *zip.Reader {
	t.Helper()
	pack := validPack()
	manifest, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	write := func(name string, data []byte) {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write("evidence.json", manifest)
	for _, recording := range pack.Recordings {
		write(recording.Path, []byte("video:"+recording.ID))
	}
	for _, name := range extraNames {
		write(name, []byte("unbound clip"))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestExtractPackZipRefusesUnboundOrExtraneousClips(t *testing.T) {
	dir := t.TempDir()
	if err := ExtractPackZip(packZip(t), dir); err != nil {
		t.Fatalf("referenced pack rejected: %v", err)
	}
	if _, err := os.Stat(dir + "/recordings/install.mp4"); err != nil {
		t.Fatal(err)
	}
	extraDir := t.TempDir()
	if err := ExtractPackZip(packZip(t, "recordings/extra-clip-01.mp4"), extraDir); err == nil {
		t.Fatal("unbound extraneous clip member was extracted")
	}
}
