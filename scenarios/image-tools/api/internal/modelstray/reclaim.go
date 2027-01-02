package modelstray

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"image-tools/internal/fetch"

	corestorage "github.com/vrooli/api-core/storage"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

func (s *Scanner) find(ctx context.Context, id string) (Finding, error) {
	report, err := s.Scan(ctx)
	if err != nil {
		return Finding{}, err
	}
	for _, f := range report.Findings {
		if f.ID == id {
			return f, nil
		}
	}
	return Finding{}, fmt.Errorf("modelstray: no finding %q in a fresh scan (it may already have been handled); run the scan again", id)
}

// Adopt brings one finding under management and records a receipt.
func (s *Scanner) Adopt(ctx context.Context, id string) (Receipt, error) {
	f, err := s.find(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if f.Action != ActionAdopt {
		return Receipt{}, fmt.Errorf("modelstray: finding %s cannot be adopted (action %s): %s", id, f.Action, f.Reason)
	}
	receipt := Receipt{At: s.cfg.Now().UTC(), Action: ActionAdopt, FindingID: f.ID, Path: f.Path, Destination: f.Destination, Bytes: f.Bytes, Files: f.Files, Library: f.Library, Owner: f.Owner, CatalogIDs: f.CatalogIDs}
	if f.Kind == KindManagedUntracked {
		kind, entryID, _ := strings.Cut(f.CatalogIDs[0], ":")
		if s.cfg.Adopt == nil {
			return Receipt{}, errors.New("modelstray: receipt adoption is not wired")
		}
		if err := s.cfg.Adopt(ctx, kind, entryID); err != nil {
			return Receipt{}, fmt.Errorf("modelstray: adopt %s %s: %w", kind, entryID, err)
		}
		receipt.Destination = f.Path
		receipt.Note = "install receipt recorded in place; run `image-tools models install " + entryID + "` to revalidate the runtime"
	} else {
		if err := fetch.EnsureInsideRoot(s.cfg.Root, f.Destination); err != nil {
			return Receipt{}, err
		}
		copied, err := moveTree(ctx, f.Path, f.Destination, s.cfg.Disk)
		if err != nil {
			return Receipt{}, fmt.Errorf("modelstray: adopt %s: %w", f.Path, err)
		}
		if copied {
			receipt.Note = "cross-filesystem copy verified; source retained for separate reclamation"
		}
	}
	return receipt, s.record(receipt)
}

// Reclaim deletes one finding that is safe to delete and records a receipt.
func (s *Scanner) Reclaim(ctx context.Context, id string) (Receipt, error) {
	f, err := s.find(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if f.Action != ActionReclaim {
		return Receipt{}, fmt.Errorf("modelstray: finding %s cannot be reclaimed (action %s): %s", id, f.Action, f.Reason)
	}
	if f.Kind == KindDefaultCache {
		if err := verifyTreeSubset(ctx, f.Path, f.Destination); err != nil {
			return Receipt{}, fmt.Errorf("modelstray: refusing to delete %s: managed copy does not match: %w", f.Path, err)
		}
	}
	if err := corestorage.RemoveTree(f.Path); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return Receipt{}, fmt.Errorf("modelstray: %s is protected (%v); request a storage-manager deletion grant for that path and retry", f.Path, err)
		}
		return Receipt{}, fmt.Errorf("modelstray: reclaim %s: %w", f.Path, err)
	}
	if _, err := os.Lstat(f.Path); !os.IsNotExist(err) {
		return Receipt{}, fmt.Errorf("modelstray: %s still exists after reclaim", f.Path)
	}
	receipt := Receipt{At: s.cfg.Now().UTC(), Action: ActionReclaim, FindingID: f.ID, Path: f.Path, Destination: f.Destination, Bytes: f.Bytes, Files: f.Files, Library: f.Library, Owner: f.Owner, CatalogIDs: f.CatalogIDs}
	return receipt, s.record(receipt)
}

// verifyTreeSubset compares each source entry with its managed counterpart.
// A larger destination is permitted, but its extra bytes cannot stand in for
// a missing or different source file. Symlink targets are compared as well as
// link text because equal relative links can resolve to different content.
func verifyTreeSubset(ctx context.Context, src, dst string) error {
	leftRoot, err := os.Stat(src)
	if err != nil {
		return err
	}
	rightRoot, err := os.Stat(dst)
	if err != nil {
		return err
	}
	if os.SameFile(leftRoot, rightRoot) {
		return errors.New("source and managed copy resolve to the same filesystem object")
	}
	sourceRoot, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	managedRoot, err := filepath.EvalSymlinks(dst)
	if err != nil {
		return err
	}
	if leftRoot.IsDir() && pathInside(sourceRoot, managedRoot) {
		return errors.New("managed copy resolves inside the source tree")
	}
	return filepath.WalkDir(src, func(p string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		other, err := os.Lstat(target)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		switch {
		case entry.IsDir():
			if !other.IsDir() {
				return fmt.Errorf("%s is not a directory", rel)
			}
			return nil
		case entry.Type()&fs.ModeSymlink != 0:
			if other.Mode()&fs.ModeSymlink == 0 {
				return fmt.Errorf("%s is not a symlink", rel)
			}
			left, err := os.Readlink(p)
			if err != nil {
				return err
			}
			right, err := os.Readlink(target)
			if err != nil {
				return err
			}
			if left != right {
				return fmt.Errorf("%s symlink differs", rel)
			}
			resolved, err := filepath.EvalSymlinks(target)
			if err != nil {
				return err
			}
			if leftRoot.IsDir() && pathInside(sourceRoot, resolved) {
				return fmt.Errorf("%s managed symlink still points into the source tree", rel)
			}
			return compareRegularFiles(ctx, p, target)
		case entry.Type().IsRegular():
			if !other.Mode().IsRegular() {
				return fmt.Errorf("%s is not a regular file", rel)
			}
			return compareRegularFiles(ctx, p, target)
		default:
			return fmt.Errorf("%s has an unsupported file type", rel)
		}
	})
}

func pathInside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func compareRegularFiles(ctx context.Context, left, right string) error {
	a, err := os.Open(left)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := os.Open(right)
	if err != nil {
		return err
	}
	defer b.Close()
	as, err := a.Stat()
	if err != nil {
		return err
	}
	bs, err := b.Stat()
	if err != nil {
		return err
	}
	if !as.Mode().IsRegular() || !bs.Mode().IsRegular() || as.Size() != bs.Size() {
		return fmt.Errorf("file size or type differs for %s", left)
	}
	x, y := make([]byte, 128<<10), make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := io.ReadFull(a, x)
		m, otherErr := io.ReadFull(b, y)
		if n != m || !bytes.Equal(x[:n], y[:m]) {
			return fmt.Errorf("file contents differ for %s", left)
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			if !errors.Is(otherErr, readErr) {
				return fmt.Errorf("file length changed for %s", left)
			}
			break
		}
		if readErr != nil {
			return readErr
		}
		if otherErr != nil {
			return otherErr
		}
	}
	endA, err := a.Stat()
	if err != nil {
		return err
	}
	endB, err := b.Stat()
	if err != nil {
		return err
	}
	if endA.Size() != as.Size() || endB.Size() != bs.Size() || !endA.ModTime().Equal(as.ModTime()) || !endB.ModTime().Equal(bs.ModTime()) {
		return fmt.Errorf("file changed while comparing %s", left)
	}
	return nil
}

func (s *Scanner) record(r Receipt) error {
	p := ReceiptsPath(s.cfg.Root)
	if err := corestorage.EnsureDirectory(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	file, err := corestorage.OpenAppendFile(p, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return err
}

// moveTree renames src to dst on the same filesystem. Across filesystems it
// admits and verifies a copy while retaining the source for later reclamation.
// It refuses to overwrite a destination in either case.
func moveTree(ctx context.Context, src, dst string, disk sharedcapacity.DiskJobAdmitter) (bool, error) {
	if _, err := os.Lstat(dst); err == nil {
		return false, fmt.Errorf("destination %s already exists", dst)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := corestorage.EnsureDirectory(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	if err := renameNoReplace(src, dst); err == nil {
		return false, nil
	} else if !isCrossDevice(err) {
		return false, err
	}
	return true, copyAcrossFilesystems(ctx, src, dst, disk)
}
