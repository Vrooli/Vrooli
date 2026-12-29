package gocache

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
)

type countedOutput struct {
	data   bytes.Buffer
	writes int
}

func (w *countedOutput) Write(data []byte) (int, error) {
	w.writes++
	return w.data.Write(data)
}

func TestCacheOutputBatchesDecodedWritesAndResetsAfterErrors(t *testing.T) {
	var s session
	reader, writer := io.Pipe()
	reader.Close()
	if _, err := s.copyOutput(writer, strings.NewReader("tail")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("lost flush error: %v", err)
	}
	writer.Close()
	raw := bytes.Repeat([]byte("cache"), 200001)
	encoded := base64.StdEncoding.EncodeToString(raw)
	var out countedOutput
	n, err := s.copyOutput(&out, base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil || n != int64(len(raw)) || !bytes.Equal(out.data.Bytes(), raw) {
		t.Fatalf("decoded output after failed flush: %d/%d bytes, %v", n, len(raw), err)
	}
	if out.writes == 0 || out.writes > 32 {
		t.Fatalf("too many small writes for 1 MB: %d", out.writes)
	}
}
