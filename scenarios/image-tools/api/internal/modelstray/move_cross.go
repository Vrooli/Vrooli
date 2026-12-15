package modelstray

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/bootscratch"
	"image-tools/internal/diskpolicy"
)

// copyAcrossFilesystems reserves the destination's peak, stages a bounded
// copy and verifies it before publication. The original remains in place:
// another application may still have it open or modify it during this work.
func copyAcrossFilesystems(ctx context.Context, src, dst string, disk sharedcapacity.DiskJobAdmitter) (runErr error) {
	if disk == nil {
		return errors.New("cross-filesystem adoption requires shared disk admission")
	}
	size, files, err := copyTreeSize(ctx, src)
	if err != nil {
		return err
	}
	if files > (math.MaxInt64-(64<<20))/4096 || size > math.MaxInt64-(64<<20)-files*4096 {
		return errors.New("cross-filesystem adoption size exceeds planning bounds")
	}
	peak := size + (64 << 20) + files*4096
	parent := filepath.Dir(dst)
	identity, hasIdentity := bootscratch.CurrentIdentity()
	if hasIdentity {
		if recovery, ok := disk.(adoptionDiskRecovery); ok {
			if err := recoverAdoptionParent(ctx, parent, identity, recovery); err != nil {
				return err
			}
		}
	}
	attempt := uuid.NewString()
	lease, err := disk.ReserveDiskJob(ctx, diskpolicy.Request("image-tools:stray-adopt", attempt, []sharedcapacity.DiskJobPath{{Path: parent, Role: "stray-adoption", PeakBytes: peak}}))
	if err != nil {
		return fmt.Errorf("reserve cross-filesystem adoption: %w", err)
	}
	if lease == nil {
		return errors.New("cross-filesystem adoption returned no disk lease")
	}
	workCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workCtx.Done():
				done <- nil
				return
			case <-ticker.C:
				if err := lease.Heartbeat(workCtx); err != nil {
					done <- err
					cancel()
					return
				}
			}
		}
	}()
	var stage string
	defer func() {
		cancel()
		heartbeatErr := <-done
		if heartbeatErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("adoption disk heartbeat: %w", heartbeatErr))
		}
		if stage != "" {
			if err := corestorage.RemoveTree(stage); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("adoption scratch cleanup: %w", err))
				return
			}
		}
		cleanup, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer finish()
		if _, err := lease.Complete(cleanup); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("complete adoption disk lease: %w", err))
		}
	}()
	stage, err = corestorage.CreateTempDir(parent, ".stray-adopt-"+attempt+"-")
	if err != nil {
		return err
	}
	if hasIdentity {
		if err := bootscratch.Mark(stage, ".stray-adopt-owner.json", identity); err != nil {
			return fmt.Errorf("mark adoption scratch: %w", err)
		}
	}
	payload := filepath.Join(stage, "payload")
	if err := copyTreeBounded(workCtx, src, payload, size, files); err != nil {
		return fmt.Errorf("copy adoption source: %w", err)
	}
	if err := verifyTreeSubset(workCtx, src, payload); err != nil {
		return fmt.Errorf("verify adoption copy: %w", err)
	}
	if err := workCtx.Err(); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("destination %s already exists", dst)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := renameNoReplace(payload, dst); err != nil {
		return fmt.Errorf("publish adoption copy: %w", err)
	}
	return nil
}

type adoptionDiskRecovery interface {
	RecoverAdoptionDiskJob(ctx context.Context, attempt, parent string, cleanup, finish func() error) error
}

type adoptionRecoveryParents interface {
	AdoptionRecoveryParents(context.Context) ([]string, error)
}

// RecoverPreviousBootAdoptions discovers prior attempts from the disk ledger.
// Unknown or inaccessible paths are never followed outside the managed root.
func (s *Scanner) RecoverPreviousBootAdoptions(ctx context.Context) error {
	identity, ok := bootscratch.CurrentIdentity()
	if !ok {
		return nil
	}
	recovery, ok := s.cfg.Disk.(adoptionDiskRecovery)
	if !ok {
		return nil
	}
	parents, ok := s.cfg.Disk.(adoptionRecoveryParents)
	if !ok {
		return nil
	}
	return s.recoverPreviousBootAdoptions(ctx, identity, parents, recovery)
}

func (s *Scanner) recoverPreviousBootAdoptions(ctx context.Context, identity bootscratch.Identity, source adoptionRecoveryParents, recovery adoptionDiskRecovery) error {
	root, err := filepath.EvalSymlinks(s.cfg.Root)
	if err != nil {
		return fmt.Errorf("resolve managed root: %w", err)
	}
	parents, err := source.AdoptionRecoveryParents(ctx)
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	var errs []error
	for _, parent := range parents {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if !filepath.IsAbs(parent) {
			continue
		}
		canonical, err := filepath.EvalSymlinks(parent)
		if err != nil || !inside(root, canonical) || seen[canonical] {
			continue
		}
		seen[canonical] = true
		if err := recoverAdoptionParent(ctx, canonical, identity, recovery); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func copyTreeSize(ctx context.Context, root string) (int64, int64, error) {
	var total, files int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			files++
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			files++
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported source file type: %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() < 0 || total > math.MaxInt64-info.Size() {
			return errors.New("source size exceeds planning bounds")
		}
		total += info.Size()
		files++
		return nil
	})
	return total, files, err
}

type boundedCopyReader struct {
	ctx       context.Context
	r         io.Reader
	remaining *int64
}

func (r boundedCopyReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if *r.remaining == 0 {
		var probe [1]byte
		n, err := r.r.Read(probe[:])
		if n > 0 {
			return 0, errors.New("source grew beyond reserved copy size")
		}
		return 0, err
	}
	if int64(len(p)) > *r.remaining {
		p = p[:*r.remaining]
	}
	n, err := r.r.Read(p)
	*r.remaining -= int64(n)
	return n, err
}

func copyTreeBounded(ctx context.Context, src, dst string, bytes, entries int64) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if entries <= 0 {
			return errors.New("source grew beyond reserved entry count")
		}
		entries--
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return corestorage.EnsureDirectory(target, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return corestorage.CreateSymlink(link, target)
		case d.Type().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := corestorage.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, boundedCopyReader{ctx: ctx, r: in, remaining: &bytes})
			if copyErr == nil {
				copyErr = out.Sync()
			}
			return errors.Join(copyErr, out.Close())
		default:
			return fmt.Errorf("unsupported source file type: %s", p)
		}
	})
}

// recoverAdoptionParent validates the prior boot marker before transferring a
// matching receipt and removing only that attempt's staged payload.
func recoverAdoptionParent(ctx context.Context, parent string, identity bootscratch.Identity, recovery adoptionDiskRecovery) error {
	if _, err := bootscratch.VisitPreviousBoot(parent, ".stray-adopt-", ".stray-adopt-owner.json", identity, func(dir, attempt string) error {
		return recovery.RecoverAdoptionDiskJob(ctx, attempt, parent, func() error {
			// Preserve the owner marker until the ledger is settled. A crash
			// during cleanup leaves enough evidence for a later retry.
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if entry.Name() == ".stray-adopt-owner.json" {
					continue
				}
				if err := corestorage.RemoveTree(filepath.Join(dir, entry.Name())); err != nil {
					return err
				}
			}
			return nil
		}, func() error {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if entry.Name() != ".stray-adopt-owner.json" {
					return errors.New("adoption scratch still contains payload")
				}
			}
			return corestorage.RemoveTree(dir)
		})
	}); err != nil {
		return fmt.Errorf("recover previous-boot adoption scratch: %w", err)
	}
	return nil
}
