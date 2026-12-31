package catalog

import (
	"errors"
	"fmt"
	"io"
	"os"
)

const maxInput = 16 << 20

// Optional artwork treats an unreadable asset as unusable. Required inputs
// preserve the reason so a failed scan cannot be mistaken for a headless app.
func read(root *os.Root, rel string) []byte {
	b, _ := readInput(root, rel)
	return b
}

func readInput(root *os.Root, rel string) ([]byte, error) {
	if rel == "" {
		return nil, os.ErrNotExist
	}
	info, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxInput {
		return nil, fmt.Errorf("%s must be a regular file up to 16 MiB", rel)
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("%s exceeds 16 MiB", rel)
	}
	return b, nil
}

func webPage(root *os.Root) (*page, error) {
	const index = "ui/index.html"
	b, err := readInput(root, index)
	if errors.Is(err, os.ErrNotExist) {
		if _, e := root.Lstat(index); errors.Is(e, os.ErrNotExist) {
			return parseDocument(root, nil), nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", index, err)
	}
	return parseDocument(root, b), nil
}

// InspectionMessage keeps the actionable file name without revealing a
// host path, storage namespace or the contents of a corrupt document.
func InspectionMessage(err error) string {
	switch {
	case errors.Is(err, errManifest):
		if errors.Is(err, os.ErrNotExist) {
			return "Missing .vrooli/service.json. Restore the service manifest and run checks again."
		}
		return "Cannot read .vrooli/service.json. Check permissions and the manifest JSON."
	case errors.Is(err, errPage):
		return "Cannot read ui/index.html. Check that it is a regular file up to 16 MiB."
	case errors.Is(err, errVersion):
		return "Cannot verify the approved version. Check the brand record and refresh the app files."
	default:
		return "Cannot inspect the app. Check the scenario folder and read permissions."
	}
}
