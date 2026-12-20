package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func fileRevision(corpus, name, feed, hash string, size, modified, changed, limit int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("v1 %q %q %q %s %d %d %d %d", corpus, name, feed, hash, size, modified, changed, limit)))
	return hex.EncodeToString(sum[:])
}

// CheckCitations checks the current on-disk projection and policy. It never
// updates the index or invokes inference, and reveals no per-file failures.
func (s *Service) CheckCitations(ctx context.Context, corpus string, citations map[string]string) (bool, error) {
	corpus, root, err := s.root(corpus)
	if err != nil || len(citations) == 0 {
		return false, nil
	}
	selected := make(walkSelection)
	for name, revision := range citations {
		if len(name) > 4096 || !fs.ValidPath(name) || name == "." || strings.Contains(name, "\\") || len(revision) != sha256.Size*2 {
			return false, nil
		}
		var expected os.FileMode // regular file, then only directories
		for part := name; part != ""; {
			dir, base := path.Split(part)
			part = strings.TrimSuffix(dir, "/")
			if selected[part] == nil {
				selected[part] = map[string]os.FileMode{}
			}
			if prior, ok := selected[part][base]; ok {
				if prior != expected {
					return false, nil
				}
				break // this directory's ancestors are already selected
			}
			selected[part][base] = expected
			expected = os.ModeDir
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	visible := walkSelected(ctx, root, selected)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(visible.Entries) != len(citations) {
		return false, nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return false, nil
	}
	defer dir.Close()
	for _, entry := range visible.Entries {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if !entry.current(dir, corpus, citations[entry.Path]) {
			return false, nil
		}
	}
	return true, ctx.Err()
}

func (e Entry) current(dir *os.Root, corpus, expected string) bool {
	f, err := dir.Open(filepath.FromSlash(e.Path))
	if err != nil {
		return false
	}
	defer f.Close()
	content, _, err := readProjection(f, e.Kind, e.Size, e.MaxBytes, false)
	if err != nil {
		return false
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != e.Size || info.ModTime().UnixNano() != e.MtimeNS || changeTime(info) != e.ChangedNS {
		return false
	}
	sum := sha256.Sum256(content)
	return expected == fileRevision(corpus, e.Path, e.Feed, hex.EncodeToString(sum[:]), e.Size, e.MtimeNS, e.ChangedNS, e.readLimit())
}
