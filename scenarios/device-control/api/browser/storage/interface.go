package storage

import (
	"context"
	"io"

	"github.com/google/uuid"
)

// StorageInterface publishes and reads browser evidence. Retention owns deletion.
type StorageInterface interface {
	GetScreenshot(context.Context, string) (io.ReadCloser, *ObjectInfo, error)
	StoreScreenshot(context.Context, uuid.UUID, string, []byte, string) (*ScreenshotInfo, error)
	GetArtifact(context.Context, string) (io.ReadCloser, *ObjectInfo, error)
	StoreArtifactFromFile(context.Context, uuid.UUID, string, string, string) (*ArtifactInfo, error)
	StoreArtifact(context.Context, string, []byte, string) (*ArtifactInfo, error)
	HealthCheck(context.Context) error
}

type ObjectInfo struct {
	Size        int64
	ContentType string
}

type ScreenshotInfo struct {
	URL, ThumbnailURL string
	SizeBytes         int64
	Width, Height     int
	ObjectName, Path  string
}

// Backend methods receive only validated, fully scoped names. Providers
// report a local path only for bytes they actually committed to disk.
type backend interface {
	authorize(context.Context) error
	open(context.Context, string) (io.ReadCloser, *ObjectInfo, error)
	put(context.Context, string, io.Reader, int64, string) (string, error)
	health(context.Context) error
}

type objects struct {
	store  backend
	prefix string
}
