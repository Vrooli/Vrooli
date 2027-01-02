package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExportChunkStreamsResumableHashesAndBounds(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "files"), 0o700))
	path := filepath.Join(root, "files", "large.bin")
	content := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	require.NoError(t, os.WriteFile(path, content, 0o600))

	var assembled []byte
	var offset uint64
	chunks := 0
	for {
		chunk, err := ExportFileChunk(context.Background(), []string{root}, "files/large.bin", offset, 10)
		require.NoError(t, err)
		require.Equal(t, offset, chunk.Offset)
		require.Equal(t, uint64(len(content)), chunk.SizeBytes)
		sum := sha256.Sum256(chunk.Data)
		require.Equal(t, hex.EncodeToString(sum[:]), chunk.SHA256)
		assembled = append(assembled, chunk.Data...)
		chunks++
		offset = chunk.NextOffset
		if chunk.EOF {
			break
		}
	}
	require.Equal(t, content, assembled)
	require.Equal(t, 4, chunks)
	require.Equal(t, uint64(len(content)), offset)

	empty, err := ExportFileChunk(context.Background(), []string{root}, "files/large.bin", offset, 10)
	require.NoError(t, err)
	require.True(t, empty.EOF)
	require.Empty(t, empty.Data)
	require.Equal(t, offset, empty.NextOffset)
	_, err = ExportFileChunk(context.Background(), []string{root}, "files/large.bin", offset+1, 10)
	require.ErrorIs(t, err, ErrInvalidOffset)
	_, err = ExportFileChunk(context.Background(), []string{root}, "files/large.bin", 0, MaxExportBytes+1)
	require.Error(t, err)
	_, err = ExportFileChunk(context.Background(), []string{root}, "files/large.bin", 0, -1)
	require.Error(t, err)
	for _, relative := range []string{"", "../large.bin", "/etc/passwd", "files/missing.bin", "files"} {
		_, err := ExportFileChunk(context.Background(), []string{root}, relative, 0, 10)
		require.Error(t, err, relative)
	}
}

func TestExportChunkSupportsOffsetsAboveThirtyTwoMegabytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.bin")
	const size = int64(33<<20 + 123)
	file, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, file.Truncate(size))
	_, err = file.WriteAt([]byte("tail-marker"), size-11)
	require.NoError(t, err)
	require.NoError(t, file.Close())

	offset := uint64(size - 11)
	chunk, err := ExportFileChunk(context.Background(), []string{root}, "large.bin", offset, 64)
	require.NoError(t, err)
	require.Equal(t, uint64(size), chunk.SizeBytes)
	require.Equal(t, []byte("tail-marker"), chunk.Data)
	require.True(t, chunk.EOF)
	require.Equal(t, uint64(size), chunk.NextOffset)
}
