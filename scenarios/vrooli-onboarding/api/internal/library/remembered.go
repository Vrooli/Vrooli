package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/storage"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Remembered keeps the last Home of every other computer, to show when that
// computer does not answer. Losing it costs only that.
type Remembered struct {
	Dir func(context.Context) (string, error)
	Now func() time.Time
}

// Keep stores what a computer says now.
func (r *Remembered) Keep(ctx context.Context, target string, overview *libraryv1.GetOverviewResponse) error {
	path, err := r.path(ctx, target)
	if err != nil {
		return err
	}
	overview.SeenAt = timestamppb.New(r.Now())
	data, err := protojson.Marshal(overview)
	overview.SeenAt = nil
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("remember a computer: %w", err)
	}
	return storage.WriteFileAtomic(path, data, 0o600)
}

// Last returns what a computer said when it last answered, with the moment it
// said so. Nothing can be changed through it.
func (r *Remembered) Last(ctx context.Context, target string) (*libraryv1.GetOverviewResponse, error) {
	path, err := r.path(ctx, target)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	overview := &libraryv1.GetOverviewResponse{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, overview); err != nil {
		return nil, err
	}
	if overview.Computer != nil {
		overview.Computer.CanChange = false
	}
	return overview, nil
}

// path never contains the name of a computer: that name comes from outside.
func (r *Remembered) path(ctx context.Context, target string) (string, error) {
	dir, err := r.Dir(ctx)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(target))
	return filepath.Join(dir, "computers", hex.EncodeToString(sum[:12])+".json"), nil
}
