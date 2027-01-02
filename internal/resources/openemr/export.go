package openemr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/capacity"
)

func (o *Owner) Export(ctx context.Context, id, destination string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	dest, err := filepath.Abs(destination)
	if err != nil {
		return Receipt{}, err
	}
	if inside(o.DataRoot, dest) || inside(o.pathsRootCredential(), dest) {
		return Receipt{}, errors.New("export destination cannot be inside resource state")
	}
	if err = rejectSymlinkPath(dest); err != nil {
		return Receipt{}, err
	}
	reservePath, err := existingAdmissionPath(dest)
	if err != nil {
		return Receipt{}, err
	}
	var result Receipt
	err = o.withAdmissionExtra(ctx, "export-"+id, 2<<30, 3<<30, []capacity.DiskJobPath{{Path: reservePath, Role: "OpenEMR snapshot export", PeakBytes: 1 << 30}}, func(opCtx context.Context) error { var e error; result, e = o.export(opCtx, id, dest); return e })
	return result, err
}

func (o *Owner) export(ctx context.Context, id, destination string) (Receipt, error) {
	r, err := o.snapshot(ctx, id)
	if err != nil {
		return r, err
	}
	dest, err := filepath.Abs(destination)
	if err != nil {
		return Receipt{}, err
	}
	if inside(o.DataRoot, dest) || inside(o.pathsRootCredential(), dest) {
		return Receipt{}, errors.New("export destination cannot be inside resource state")
	}
	if err = rejectSymlinkPath(dest); err != nil {
		return Receipt{}, err
	}
	if err = os.MkdirAll(dest, 0o700); err != nil {
		return Receipt{}, err
	}
	to := filepath.Join(dest, filepath.Base(r.Snapshot))
	if err = copyDirectory(r.Snapshot, to); err != nil {
		return Receipt{}, err
	}
	r.Snapshot = to
	r.Status = "export-verified"
	return r, nil
}
func copyDirectory(src, dst string) error { return copyTree(src, dst) }
func copyTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("export refuses non-regular snapshot member %s", rel)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		return errors.Join(copyErr, closeErr)
	})
}
