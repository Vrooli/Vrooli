package storage

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

type boundedReadProbe struct {
	max  int
	data []byte
}

func (r *boundedReadProbe) Read(p []byte) (int, error) {
	if len(p) > r.max {
		return 0, io.ErrShortBuffer
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

func TestSniffContentTypeReadsAtMostDetectionPrefix(t *testing.T) {
	probe := &boundedReadProbe{max: 512, data: append([]byte("{\"artifact\":true}"), bytes.Repeat([]byte("x"), 1<<20)...)}
	require.Equal(t, "text/plain; charset=utf-8", SniffContentType(probe))
	require.Len(t, probe.data, (1<<20)+len("{\"artifact\":true}")-512)
}

func TestArtifactTypePreservesFallbackExtensionAndSniffOrder(t *testing.T) {
	data := []byte("plain text content")
	require.Equal(t, "text/plain; charset=utf-8", artifactType("opaque.unknown-ext", "", bytes.NewReader(data)))
	require.Equal(t, "text/plain; charset=utf-8", artifactType("capture.txt", "", nil))
	require.Equal(t, "application/custom", artifactType("capture.txt", "application/custom", nil))
}

func TestCopyArtifactFileReplacesDestination(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.bin")
	destination := filepath.Join(dir, "destination.bin")
	data := []byte("artifact bytes")
	require.NoError(t, os.WriteFile(source, data, 0o600))
	require.NoError(t, os.WriteFile(destination, []byte("long previous contents"), 0o600))

	require.NoError(t, CopyArtifactFile(source, destination))
	got, err := os.ReadFile(destination)
	require.NoError(t, err)
	require.Equal(t, data, got)
}

func TestCopyArtifactReaderRejectsPartialDownload(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "destination.bin")
	data := []byte("same source stream")
	require.NoError(t, CopyArtifactReader(bytes.NewReader(data), destination))
	truncated := io.MultiReader(bytes.NewReader([]byte("partial")), iotest.ErrReader(io.ErrUnexpectedEOF))
	require.ErrorIs(t, CopyArtifactReader(truncated, destination), io.ErrUnexpectedEOF)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	got, err := os.ReadFile(destination)
	require.NoError(t, err)
	require.Equal(t, data, got)
}

func TestCopyReaderToOpenFileOwnsCloseAndPreservesCreatedFileMode(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "private-artifact-*")
	require.NoError(t, err)
	path := file.Name()
	createdInfo, err := file.Stat()
	require.NoError(t, err)
	data := []byte("private downloaded artifact")

	written, err := CopyReaderToOpenFile(bytes.NewReader(data), file)
	require.NoError(t, err)
	require.Equal(t, int64(len(data)), written)
	_, err = file.Write([]byte("closed"))
	require.Error(t, err, "the shared writer owns closing the destination")
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, createdInfo.Mode().Perm(), info.Mode().Perm(), "shared copy must preserve the temp path's creation mode")
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, data, got)
}

func TestCopyArtifactFileReturnsSourceError(t *testing.T) {
	err := CopyArtifactFile(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "destination"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
