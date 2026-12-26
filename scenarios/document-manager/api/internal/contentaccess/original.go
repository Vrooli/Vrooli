package contentaccess

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"document-manager/internal/intake"
)

type IntakeReader interface {
	Get(context.Context, string) (intake.Document, error)
}
type IntakeMetadata struct{ Intake IntakeReader }

func (a IntakeMetadata) GetContentMetadata(ctx context.Context, id string) (Metadata, error) {
	if a.Intake == nil || ctx.Err() != nil {
		return Metadata{}, ErrUnavailable
	}
	d, err := a.Intake.Get(ctx, id)
	if err != nil {
		return Metadata{}, ErrUnavailable
	}
	return Metadata{ID: d.ID, Hash: d.ContentSHA256, MediaType: d.DetectedMIME}, nil
}

// RoutedOriginals reads only content-hash names under a routed document root.
// os.Root prevents a symlink in the document store escaping that root.
type RoutedOriginals struct {
	Directory func(context.Context) (string, error)
}

func (r RoutedOriginals) ReadOriginal(ctx context.Context, m Metadata) ([]byte, error) {
	if r.Directory == nil || ctx.Err() != nil || len(m.Hash) != 64 || strings.ToLower(m.Hash) != m.Hash {
		return nil, ErrUnavailable
	}
	if _, err := hex.DecodeString(m.Hash); err != nil {
		return nil, ErrUnavailable
	}
	dir, err := r.Directory(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer root.Close()
	names := []string{m.Hash}
	if m.MediaType == "application/pdf" {
		names = []string{m.Hash + ".pdf", m.Hash}
	}
	for _, name := range names {
		f, e := root.Open(name)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return nil, ErrUnavailable
		}
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
			f.Close()
			return nil, ErrUnavailable
		}
		data, e := io.ReadAll(io.LimitReader(f, (64<<20)+1))
		closeErr := f.Close()
		if e != nil || closeErr != nil || len(data) > 64<<20 || ctx.Err() != nil {
			return nil, ErrUnavailable
		}
		return data, nil
	}
	return nil, ErrUnavailable
}
