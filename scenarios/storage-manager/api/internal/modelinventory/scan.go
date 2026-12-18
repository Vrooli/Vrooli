package modelinventory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxEntries = 100_000
	maxDepth   = 64
	readBatch  = 128
)

var errEntryLimit = errors.New("model inventory entry limit reached")

type fileIdentity struct{ device, inode uint64 }

type scan struct {
	entries   int
	limit     int
	bytes     int64
	metered   bool
	firstRoot map[fileIdentity][]int
}

func measureRoots(ctx context.Context, report *Report, limit int, outsideScope ...string) {
	excluded := make(map[string]bool)
	for _, path := range outsideScope {
		if path != "" {
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				excluded[resolved] = true
			}
		}
	}
	s := scan{limit: limit, firstRoot: make(map[fileIdentity][]int)}
	aliases := make(map[string]int)
	roots := report.Roots
	for i := range roots {
		root := &roots[i]
		if root.Path != "" && root.Status == "" {
			s.measure(ctx, roots, i, aliases, excluded)
		}
		if root.Status == "unknown" || root.Status == "partial" {
			report.Coverage.Status = "partial"
		}
	}
	for i := range roots {
		slices.Sort(roots[i].SharedWith)
	}
	report.Coverage.EntriesScanned = s.entries
	if s.metered {
		report.AllocatedBytes = &s.bytes
	}
}

func (s *scan) measure(ctx context.Context, roots []Root, i int, aliases map[string]int, excluded map[string]bool) {
	result := &roots[i]
	if !filepath.IsAbs(result.Path) {
		setRootEvidence(result, "unknown", "model root path must be absolute")
		return
	}
	canonical, err := filepath.EvalSymlinks(result.Path)
	if errors.Is(err, fs.ErrNotExist) {
		// Lstat distinguishes an absent path from a known broken symlink.
		if _, inspectErr := os.Lstat(result.Path); inspectErr == nil {
			setRootEvidence(result, "unknown", "model root points to a missing symlink target")
		} else if errors.Is(inspectErr, fs.ErrNotExist) {
			setRootEvidence(result, "absent", "")
		} else {
			setRootEvidence(result, "unknown", inspectErr.Error())
		}
		return
	}
	if err != nil {
		setRootEvidence(result, "unknown", err.Error())
		return
	}
	result.CanonicalPath = canonical
	if excluded[canonical] || filepath.Dir(canonical) == canonical {
		setRootEvidence(result, "unknown", "a general home, cache, repository, or filesystem root is outside the model inventory scope")
		return
	}
	if prior, ok := aliases[canonical]; ok {
		original := &roots[prior]
		result.Status, result.AllocatedBytes, result.hasFiles = original.Status, original.AllocatedBytes, original.hasFiles
		setRootEvidence(result, original.Status, original.Evidence)
		for _, otherID := range original.SharedWith {
			for j := range roots[:i] {
				if roots[j].ID == otherID {
					linkRoots(roots, i, j)
					break
				}
			}
		}
		linkRoots(roots, i, prior)
		return
	}
	aliases[canonical] = i
	info, err := os.Lstat(canonical)
	if err != nil {
		setRootEvidence(result, "unknown", err.Error())
		return
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		setRootEvidence(result, "unknown", "model root must be a directory or regular file")
		return
	}
	var dir *os.Root
	if info.IsDir() {
		dir, err = os.OpenRoot(canonical)
		if err != nil {
			setRootEvidence(result, "unknown", err.Error())
			return
		}
		defer dir.Close()
		info, err = dir.Stat(".")
		if err != nil {
			setRootEvidence(result, "unknown", err.Error())
			return
		}
	}
	rootID, _, err := allocated(info)
	if err != nil {
		setRootEvidence(result, "unknown", err.Error())
		return
	}
	var total int64
	var gap string
	local := make(map[fileIdentity]struct{})
	var visit func(string, fs.FileInfo, int) error
	visit = func(path string, info fs.FileInfo, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.entries >= s.limit {
			return errEntryLimit
		}
		s.entries++
		id, size, err := allocated(info)
		if err != nil {
			noteGap(&gap, err.Error())
			return nil
		}
		if id.device != rootID.device {
			noteGap(&gap, "nested mount excluded: "+path)
			return nil
		}
		if _, duplicate := local[id]; duplicate {
			return nil
		}
		if total > math.MaxInt64-size {
			return errors.New("model root allocated byte count overflow")
		}
		local[id] = struct{}{}
		total += size
		if prior, ok := s.firstRoot[id]; ok {
			for _, owner := range prior {
				linkRoots(roots, i, owner)
			}
			s.firstRoot[id] = append(prior, i)
		} else {
			if s.bytes > math.MaxInt64-size {
				return errors.New("model inventory allocated byte count overflow")
			}
			s.bytes += size
			s.firstRoot[id] = []int{i}
		}
		if info.Mode().IsRegular() {
			result.hasFiles = true
		}
		if !info.IsDir() {
			return nil
		}
		if depth >= maxDepth {
			noteGap(&gap, fmt.Sprintf("model inventory directory depth exceeds %d", maxDepth))
			return nil
		}
		return readDirectory(dir, path, func(child string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.entries >= s.limit {
				return errEntryLimit
			}
			info, err := dir.Lstat(child)
			if err != nil {
				// A concurrently moved install can leave missing directory entries.
				s.entries++
				noteGap(&gap, err.Error())
				return nil
			}
			return visit(child, info, depth+1)
		}, &gap)
	}
	if err := visit(".", info, 0); err != nil {
		noteGap(&gap, err.Error())
	}
	if len(local) == 0 {
		setRootEvidence(result, "unknown", gap)
		return
	}
	s.metered = true
	result.AllocatedBytes = &total
	if gap != "" {
		setRootEvidence(result, "partial", gap)
	} else {
		setRootEvidence(result, "measured", "")
	}
}

func readDirectory(root *os.Root, path string, visit func(string) error, gap *string) error {
	dir, err := root.Open(path)
	if err != nil {
		noteGap(gap, err.Error())
		return nil
	}
	defer dir.Close()
	for {
		children, err := dir.ReadDir(readBatch)
		for _, child := range children {
			if err := visit(filepath.Join(path, child.Name())); err != nil {
				return err
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				noteGap(gap, err.Error())
			}
			return nil
		}
	}
}

func noteGap(gap *string, message string) {
	if *gap == "" {
		*gap = message
	}
}

func setRootEvidence(root *Root, status, evidence string) {
	root.Status = status
	if evidence != "" && root.Evidence != evidence {
		root.Evidence = strings.Join(nonempty(root.Evidence, evidence), ". ")
	}
}

func nonempty(values ...string) []string {
	var out []string
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func linkRoots(roots []Root, first, second int) {
	a, b := &roots[first], &roots[second]
	if !slices.Contains(a.SharedWith, b.ID) {
		a.SharedWith = append(a.SharedWith, b.ID)
	}
	if !slices.Contains(b.SharedWith, a.ID) {
		b.SharedWith = append(b.SharedWith, a.ID)
	}
}
