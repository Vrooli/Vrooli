package steps

import (
	"context"
	"crypto/sha256"
	"image"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"image-tools/internal/access"
)

// A strip of tools requests several transforms of one picture at once. Keep
// only the latest reduced source (at most 1024² RGBA pixels) per engine.
// Never cache original bytes, decisions, references or finished results.
type previewSourceCache struct {
	mu      sync.Mutex
	current *previewFrame
}

type previewFrame struct {
	owner    string
	hash     [32]byte
	edge     int
	ready    chan struct{}
	pixels   *image.NRGBA
	original image.Point
	expiry   *time.Timer
}

// Called only after this request reads and guards the source and passes
// BeginEdit. Always give each transform its own writable pixels.
func (c *previewSourceCache) source(ctx context.Context, data []byte, edge int) (image.Image, image.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	owner, hash := access.Owner(ctx), sha256.Sum256(data)
	c.mu.Lock()
	prev := c.current
	if prev != nil && prev.owner == owner && prev.hash == hash && prev.edge == edge {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, image.Point{}, ctx.Err()
		case <-prev.ready:
			if prev.pixels != nil {
				return imaging.Clone(prev.pixels), prev.original, ctx.Err()
			}
			// A cancelled request or an unscaled image leaves no shared pixels.
			return previewSource(ctx, data, edge)
		}
	}
	if prev != nil && prev.expiry != nil {
		prev.expiry.Stop()
	}
	f := &previewFrame{owner: owner, hash: hash, edge: edge, ready: make(chan struct{})}
	c.current = f
	c.mu.Unlock()

	src, original, err := previewSource(ctx, data, edge)
	if err == nil && original != src.Bounds().Size() {
		f.original = original
		f.pixels = imaging.Clone(src)
	}
	close(f.ready)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current == f {
		if f.pixels == nil {
			c.current = nil
		} else {
			f.expiry = time.AfterFunc(30*time.Second, func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				if c.current == f {
					c.current = nil
				}
			})
		}
	}
	return src, original, err
}
