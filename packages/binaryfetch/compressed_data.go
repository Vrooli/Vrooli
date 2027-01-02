package binaryfetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

// SingleZstdFile is a Zstandard stream containing one data file. Its
// declared expanded size is exact and its output has a separate digest.
const SingleZstdFile = "zstd-file"

func extractExactZstdFile(ctx context.Context, spec Target, source, destination string) error {
	decompressor, ok := registeredArchiveDecompressor(SingleZstdFile)
	if !ok {
		return errors.New("binaryfetch: no zstd-file decoder registered")
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	stream, err := decompressor(input)
	if err != nil {
		return err
	}
	defer stream.Close()
	out, err := os.Create(destination)
	if err != nil {
		return err
	}
	bounded := deadlineReader{r: stream, opts: ExtractOptions{Context: ctx}}
	_, copyErr := io.CopyN(out, bounded, spec.MaxExpandedBytes)
	closeErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("binaryfetch: decode exact zstd-file size: %w", copyErr)
	}
	if closeErr != nil {
		return closeErr
	}
	n, err := io.CopyN(io.Discard, bounded, 1)
	if n != 0 {
		return errors.New("binaryfetch: zstd-file exceeds declared expanded size")
	}
	if err != io.EOF {
		return fmt.Errorf("binaryfetch: finish zstd-file: %w", err)
	}
	return verifyChecksum(ctx, destination, spec.ExpandedSHA256)
}
