package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

func (o *objects) get(ctx context.Context, name string, screenshot bool) (io.ReadCloser, *ObjectInfo, error) {
	if err := o.store.authorize(ctx); err != nil {
		return nil, nil, err
	}
	key, ok := strings.CutPrefix(name, o.prefix)
	if !ok || !readableObject(key, screenshot) {
		return nil, nil, ErrInvalidAsset
	}
	return o.store.open(ctx, name)
}

func (o *objects) GetScreenshot(ctx context.Context, name string) (io.ReadCloser, *ObjectInfo, error) {
	return o.get(ctx, name, true)
}

func (o *objects) GetArtifact(ctx context.Context, name string) (io.ReadCloser, *ObjectInfo, error) {
	return o.get(ctx, name, false)
}

func (o *objects) HealthCheck(ctx context.Context) error {
	if err := o.store.authorize(ctx); err != nil {
		return err
	}
	return o.store.health(ctx)
}

func (o *objects) StoreScreenshot(ctx context.Context, id uuid.UUID, step string, data []byte, media string) (*ScreenshotInfo, error) {
	if err := o.store.authorize(ctx); err != nil {
		return nil, err
	}
	ext := screenshotExtension(media)
	if ext == "" {
		return nil, ErrInvalidAsset
	}
	key := id.String() + "/artifacts/screenshots/" + filename(step, "step") + ext
	if !readableObject(key, true) {
		return nil, ErrInvalidAsset
	}
	name := o.prefix + key
	path, err := o.store.put(ctx, name, bytes.NewReader(data), int64(len(data)), media)
	if err != nil {
		return nil, err
	}
	width, height := decodeDimensions(data)
	url := "/api/v1/browser/screenshots/" + name
	return &ScreenshotInfo{URL: url, ThumbnailURL: url, SizeBytes: int64(len(data)), Width: width, Height: height, ObjectName: name, Path: path}, nil
}

func (o *objects) StoreArtifact(ctx context.Context, key string, data []byte, media string) (*ArtifactInfo, error) {
	if err := o.store.authorize(ctx); err != nil {
		return nil, err
	}
	media = artifactType(key, media, bytes.NewReader(data))
	return o.putArtifact(ctx, key, bytes.NewReader(data), int64(len(data)), media)
}

func (o *objects) StoreArtifactFromFile(ctx context.Context, id uuid.UUID, label, source, media string) (*ArtifactInfo, error) {
	if err := o.store.authorize(ctx); err != nil {
		return nil, err
	}
	if id == uuid.Nil {
		return nil, ErrInvalidAsset
	}
	key := artifactObjectName(id, label, filepath.Ext(source))
	if !readableObject(key, false) {
		return nil, ErrInvalidAsset
	}
	file, err := openArtifactSource(source)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	media = artifactType(source, media, io.NewSectionReader(file, 0, stat.Size()))
	return o.putArtifact(ctx, key, file, stat.Size(), media)
}

func (o *objects) putArtifact(ctx context.Context, key string, src io.Reader, size int64, media string) (*ArtifactInfo, error) {
	if !readableObject(key, false) {
		return nil, ErrInvalidAsset
	}
	name := o.prefix + key
	hash := sha256.New()
	reader := &io.LimitedReader{R: io.TeeReader(src, hash), N: size}
	path, err := o.store.put(ctx, name, reader, size, media)
	if err != nil {
		return nil, err
	}
	if reader.N != 0 {
		return nil, io.ErrUnexpectedEOF
	}
	return &ArtifactInfo{URL: artifactURL(name), SizeBytes: size, SHA256: hex.EncodeToString(hash.Sum(nil)), ContentType: media, ObjectName: name, Path: path}, nil
}
