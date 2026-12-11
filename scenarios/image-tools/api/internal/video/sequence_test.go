package video

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSequenceRejectsWrongFrameDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sequence.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, data := range map[string]string{
		"frames/000000.png": "payload",
		"frames/000001.png": "payload",
		"manifest.json":     fmt.Sprintf(`{"profile":"image-tools-layered-parallax-v1","width":32,"height":24,"fps":24,"frames":[{"name":"frames/000000.png","sha256":"%[1]s"},{"name":"frames/000001.png","sha256":"%[1]s"}]}`, strings.Repeat("0", 64)),
	} {
		part, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	sequence, err := OpenSequence(path)
	if err != nil {
		t.Fatal(err)
	}
	defer sequence.Close()
	if err := sequence.Visit(context.Background(), func([]byte) error {
		t.Fatal("unverified frame reached consumer")
		return nil
	}); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("missing checksum failure: %v", err)
	}
}
