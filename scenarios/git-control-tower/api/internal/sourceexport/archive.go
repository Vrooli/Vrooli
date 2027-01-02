package sourceexport

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	MaxCompressedBytes   int64 = 600 << 20
	MaxUncompressedBytes int64 = 512 << 20
)

type ExpectedFile struct {
	Path      string
	SHA256    string
	SizeBytes int64
}

type ExtractedFile struct {
	Path      string
	SHA256    string
	Mode      uint32
	SizeBytes int64
}

type manifestEntry struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Mode       uint32 `json:"mode"`
	SourcePath string `json:"sourcePath"`
	SizeBytes  int64  `json:"sizeBytes"`
}

type sourceManifest struct {
	SchemaVersion int             `json:"schemaVersion"`
	Files         []manifestEntry `json:"files"`
}

// ExtractVerifiedArchive validates the complete archive against the owner's
// file manifest and extracts only regular files into a new private directory.
// On any failure, the partial extraction is removed.
func ExtractVerifiedArchive(archive io.Reader, destination string, expected []ExpectedFile) ([]ExtractedFile, error) {
	if archive == nil || strings.TrimSpace(destination) == "" {
		return nil, fmt.Errorf("archive and private destination are required")
	}
	if err := validateExpectedFiles(expected); err != nil {
		return nil, err
	}
	root := filepath.Clean(destination)
	if err := os.Mkdir(root, 0o700); err != nil {
		return nil, fmt.Errorf("create private extraction directory: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(root)
		}
	}()

	limited := &io.LimitedReader{R: archive, N: MaxCompressedBytes + 1}
	gz, err := gzip.NewReader(limited)
	if err != nil {
		return nil, fmt.Errorf("open source archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	expectedByPath := make(map[string]ExpectedFile, len(expected))
	for _, file := range expected {
		expectedByPath[file.Path] = file
	}
	seen := make(map[string]bool, len(expected)+1)
	caseFolded := make(map[string]string, len(expected)+1)
	manifestBytes := []byte(nil)
	extracted := make([]ExtractedFile, 0, len(expected))
	var total int64
	for {
		header, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("read source archive entry: %w", nextErr)
		}
		if err := validateArchivePath(header.Name); err != nil {
			return nil, err
		}
		if seen[header.Name] {
			return nil, fmt.Errorf("duplicate archive path %q", header.Name)
		}
		seen[header.Name] = true
		folded := strings.ToLower(header.Name)
		if prior, exists := caseFolded[folded]; exists && prior != header.Name {
			return nil, fmt.Errorf("case-colliding archive paths %q and %q", prior, header.Name)
		}
		caseFolded[folded] = header.Name
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("unsupported archive entry type for %q", header.Name)
		}
		if header.Size < 0 || header.Size > MaxUncompressedBytes || total+header.Size > MaxUncompressedBytes {
			return nil, fmt.Errorf("source archive exceeds uncompressed size limit")
		}
		total += header.Size
		if header.Name == "SOURCE-MANIFEST.json" {
			if header.Size > 8<<20 {
				return nil, fmt.Errorf("source manifest exceeds size limit")
			}
			manifestBytes, err = io.ReadAll(io.LimitReader(tr, header.Size+1))
			if err != nil || int64(len(manifestBytes)) != header.Size {
				return nil, fmt.Errorf("read complete source manifest")
			}
			continue
		}
		want, exists := expectedByPath[header.Name]
		if !exists {
			return nil, fmt.Errorf("archive contains unexpected file %q", header.Name)
		}
		mode := uint32(header.Mode)
		if mode&^uint32(0o777) != 0 {
			return nil, fmt.Errorf("archive file %q has unsupported permission bits", header.Name)
		}
		if header.Size != want.SizeBytes {
			return nil, fmt.Errorf("archive size differs from owner manifest for %q", header.Name)
		}
		filePath := filepath.Join(root, filepath.FromSlash(header.Name))
		if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
			return nil, fmt.Errorf("create private path for %q: %w", header.Name, err)
		}
		file, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(mode))
		if err != nil {
			return nil, fmt.Errorf("create private file %q: %w", header.Name, err)
		}
		if err := file.Chmod(os.FileMode(mode)); err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("set private file mode for %q: %w", header.Name, err)
		}
		h := sha256.New()
		written, copyErr := io.CopyN(io.MultiWriter(file, h), tr, header.Size)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil || written != header.Size {
			return nil, fmt.Errorf("extract complete file %q: %w", header.Name, firstError(copyErr, closeErr))
		}
		digest := hex.EncodeToString(h.Sum(nil))
		if digest != want.SHA256 {
			return nil, fmt.Errorf("archive content digest differs from owner manifest for %q", header.Name)
		}
		extracted = append(extracted, ExtractedFile{Path: header.Name, SHA256: digest, Mode: mode, SizeBytes: written})
	}
	if limited.N == 0 {
		return nil, fmt.Errorf("source archive exceeds compressed size limit")
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return nil, fmt.Errorf("finish source archive: %w", err)
	}
	if len(manifestBytes) == 0 {
		return nil, fmt.Errorf("source manifest is missing")
	}
	var manifest sourceManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, fmt.Errorf("decode source manifest: %w", err)
	}
	if manifest.SchemaVersion != 1 || len(manifest.Files) != len(expected) || len(extracted) != len(expected) {
		return nil, fmt.Errorf("source manifest file set differs from owner contents")
	}
	manifestByPath := make(map[string]manifestEntry, len(manifest.Files))
	for _, entry := range manifest.Files {
		if err := validateArchivePath(entry.Path); err != nil {
			return nil, err
		}
		if _, duplicate := manifestByPath[entry.Path]; duplicate {
			return nil, fmt.Errorf("duplicate source manifest path %q", entry.Path)
		}
		manifestByPath[entry.Path] = entry
	}
	for _, file := range extracted {
		entry, ok := manifestByPath[file.Path]
		want := expectedByPath[file.Path]
		if !ok || entry.SHA256 != want.SHA256 || entry.SizeBytes != want.SizeBytes || entry.SHA256 != file.SHA256 || entry.SizeBytes != file.SizeBytes || entry.Mode != file.Mode {
			return nil, fmt.Errorf("source manifest does not match verified file %q", file.Path)
		}
	}
	sort.Slice(extracted, func(i, j int) bool { return extracted[i].Path < extracted[j].Path })
	committed = true
	return extracted, nil
}

func validateExpectedFiles(files []ExpectedFile) error {
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		if err := validateArchivePath(file.Path); err != nil {
			return err
		}
		if file.Path == "SOURCE-MANIFEST.json" || file.SizeBytes < 0 || strings.TrimSpace(file.SHA256) == "" {
			return fmt.Errorf("invalid owner manifest entry %q", file.Path)
		}
		if seen[file.Path] {
			return fmt.Errorf("duplicate owner manifest path %q", file.Path)
		}
		seen[file.Path] = true
	}
	return nil
}

func validateArchivePath(name string) error {
	if name == "" || strings.ContainsRune(name, '\\') || strings.ContainsRune(name, '\x00') || path.IsAbs(name) || path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return fmt.Errorf("unsafe source archive path %q", name)
	}
	if strings.Contains(name, ":") {
		return fmt.Errorf("non-portable source archive path %q", name)
	}
	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return io.ErrUnexpectedEOF
}
