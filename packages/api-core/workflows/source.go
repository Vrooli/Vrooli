package workflows

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// A scan reads only catalog inputs. Media and seed payloads never count as
// workflow JSON. Directory entries and bytes actually read have separate caps.
const (
	maxCatalogEntries = 2048
	maxCatalogFiles   = 500
	maxCatalogBytes   = 32 << 20
	maxCatalogDepth   = 32
)

type catalogSource struct {
	root                      *os.Root
	entries, files, remaining int
}

func (s *catalogSource) stat(name string) (os.FileInfo, error) {
	if name == "." || !fs.ValidPath(name) || strings.Contains(name, "\\") || strings.Count(name, "/") >= maxCatalogDepth {
		return nil, fmt.Errorf("invalid catalog path %q", name)
	}
	// Root confines races and prevents traversal. Checking each component also
	// rejects links *inside* a scenario, where a link can change the family.
	prefix := ""
	var info os.FileInfo
	for _, part := range strings.Split(name, "/") {
		prefix = filepath.Join(prefix, part)
		var err error
		info, err = s.root.Lstat(prefix)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("catalog symlink is unsupported: %s", name)
		}
	}
	return info, nil
}

func (s *catalogSource) read(name string) ([]byte, error) {
	info, err := s.stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("catalog source must be a regular file: %s", name)
	}
	remaining := s.remaining
	if s.files >= maxCatalogFiles || info.Size() > int64(remaining) {
		return nil, fmt.Errorf("workflow catalog exceeds %d files or %d bytes", maxCatalogFiles, maxCatalogBytes)
	}
	file, err := s.root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("catalog source changed during scan: %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(remaining)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > remaining {
		return nil, fmt.Errorf("workflow catalog exceeds %d bytes", maxCatalogBytes)
	}
	s.files++
	s.remaining -= len(data)
	return data, nil
}

// filesIn returns lexical paths below one family. Seeds are inventoried by
// name only, so an untrusted seed link never grants access to its target.
func (s *catalogSource) filesIn(dir string, seeds bool) ([]string, error) {
	info, err := s.stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("catalog family must be a directory: %s", dir)
	}
	f, err := s.root.Open(filepath.FromSlash(dir))
	if err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(maxCatalogEntries - s.entries + 1)
	f.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	s.entries += len(entries)
	if s.entries > maxCatalogEntries {
		return nil, fmt.Errorf("workflow catalog exceeds %d directory entries", maxCatalogEntries)
	}
	var result []string
	for _, entry := range entries {
		name := path.Join(dir, entry.Name())
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), "__") || entry.Name() == ".git" {
				continue
			}
			nested, err := s.filesIn(name, seeds)
			if err != nil {
				return nil, err
			}
			result = append(result, nested...)
			continue
		}
		if !entry.Type().IsRegular() {
			if seeds {
				continue
			}
			return nil, fmt.Errorf("catalog source must be a regular file: %s", name)
		}
		if seeds || path.Ext(name) == ".json" {
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result, nil
}

// ErrSourceChanged requires a new validation pass before a reviewed graph can run.
var ErrSourceChanged = errors.New("workflow changed after validation")

// ReadSource reopens a catalog entry under its scenario and checks the original
// digest. A zero limit uses the scan budget. No caller-supplied path is needed.
func (a WorkflowAsset) ReadSource(scenarioDir string, maxBytes int) ([]byte, error) {
	if maxBytes < 0 || !strings.HasPrefix(a.Path, "bas/") || !strings.HasSuffix(a.Path, ".json") ||
		(a.Type != AssetTypeCase && a.Type != AssetTypeFlow && a.Type != AssetTypeAction) || a.ParseError != "" {
		return nil, fmt.Errorf("not a readable workflow asset")
	}
	src, err := openCatalogSource(scenarioDir)
	if err != nil {
		return nil, err
	}
	defer src.root.Close()
	if maxBytes > 0 && maxBytes < maxCatalogBytes {
		src.remaining = maxBytes
	}
	data, err := src.read(a.Path)
	if err != nil {
		return nil, err
	}
	if !a.MatchesSource(data) {
		return nil, fmt.Errorf("%w: %s", ErrSourceChanged, a.Path)
	}
	return data, nil
}

func openCatalogSource(scenarioDir string) (*catalogSource, error) {
	dir := filepath.Clean(scenarioDir)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("scenario root must be a directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, fmt.Errorf("scenario root changed during scan")
	}
	return &catalogSource{root: root, remaining: maxCatalogBytes}, nil
}

// ReadFlowSource resolves one scenario-owned flow, using the same bounds and
// filesystem checks as a full catalog scan. A name is a stem, never a path.
func ReadFlowSource(scenarioDir, name string) ([]byte, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return nil, errors.New("flow name must be a single file stem")
	}
	src, err := openCatalogSource(scenarioDir)
	if err != nil {
		return nil, err
	}
	defer src.root.Close()
	return src.read("bas/flows/" + name + ".json")
}
