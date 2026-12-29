package windowsevidence

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// MaxPackBytes bounds both the zip archive and its expanded members.
	MaxPackBytes = int64(2) << 30
	// MaxPackEntries bounds the number of zip members a pack may name.
	MaxPackEntries = 32
	// MaxManifestEntryBytes bounds evidence.json inside the zip.
	MaxManifestEntryBytes = int64(1) << 20
)

// ExtractPackFile verifies archivePath is an ordinary, bounded zip file whose
// SHA-256 matches expectedDigest when supplied, then extracts only the
// allowlisted evidence.json and recordings/<safe>.mp4 members into destDir.
// It uses one open descriptor for hashing and extraction so the bytes checked
// are the bytes read. The returned string is the archive's actual sha256.
func ExtractPackFile(archivePath, expectedDigest, destDir string) (string, error) {
	if expectedDigest != "" && !sha256Pattern.MatchString(expectedDigest) {
		return "", fmt.Errorf("expected pack digest must be sha256:<64 lowercase hex>")
	}
	before, err := os.Lstat(archivePath)
	if err != nil || !before.Mode().IsRegular() {
		return "", fmt.Errorf("evidence pack must be a regular non-linked file")
	}
	size := before.Size()
	if size <= 0 || size > MaxPackBytes {
		return "", fmt.Errorf("evidence pack size is outside the allowed limit")
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("open evidence pack: %w", err)
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || after.Size() != size {
		return "", fmt.Errorf("evidence pack changed while it was opened")
	}
	hash := sha256.New()
	written, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil || written != size {
		return "", fmt.Errorf("read evidence pack bytes")
	}
	actual := "sha256:" + hex.EncodeToString(hash.Sum(nil))
	if expectedDigest != "" && actual != expectedDigest {
		return "", fmt.Errorf("evidence pack digest does not match the reviewed digest")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind evidence pack: %w", err)
	}
	reader, err := zip.NewReader(file, size)
	if err != nil {
		return "", fmt.Errorf("evidence pack must be a readable zip archive")
	}
	if err := ExtractPackZip(reader, destDir); err != nil {
		return "", err
	}
	return actual, nil
}

// ExtractPackZip is the member-safety owner for an opened zip pack. It reads
// and validates the strict manifest first, then extracts only the manifest
// and recordings it references; unbound or extraneous clip members are
// refused instead of silently copying partial media into a pack.
func ExtractPackZip(reader *zip.Reader, destDir string) error {
	if len(reader.File) == 0 || len(reader.File) > MaxPackEntries {
		return fmt.Errorf("evidence pack has an invalid member count")
	}
	seen := make(map[string]struct{}, len(reader.File))
	cleanNames := make(map[*zip.File]string, len(reader.File))
	var total int64
	hasManifest := false
	var manifestRaw []byte
	for _, member := range reader.File {
		name := strings.ReplaceAll(member.Name, "\\", "/")
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
			return fmt.Errorf("evidence pack contains an invalid member path")
		}
		clean := path.Clean(name)
		if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." || clean != strings.TrimSuffix(name, "/") {
			return fmt.Errorf("evidence pack contains an unsafe member path")
		}
		mode := member.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("evidence pack cannot contain symbolic links")
		}
		if mode.IsDir() {
			if clean != "recordings" {
				return fmt.Errorf("evidence pack contains an unexpected directory")
			}
			continue
		}
		if !mode.IsRegular() {
			return fmt.Errorf("evidence pack contains a non-regular member")
		}
		if clean != "evidence.json" && !ValidRecordingPath(clean) {
			return fmt.Errorf("evidence pack contains an unexpected member")
		}
		if _, duplicate := seen[clean]; duplicate {
			return fmt.Errorf("evidence pack contains a duplicate member")
		}
		seen[clean] = struct{}{}
		cleanNames[member] = clean
		limit := MaxPackBytes
		if clean == "evidence.json" {
			limit = MaxManifestEntryBytes
			hasManifest = true
		}
		if member.UncompressedSize64 > uint64(limit) {
			return fmt.Errorf("evidence pack member exceeds its size limit")
		}
		total += int64(member.UncompressedSize64)
		if total > MaxPackBytes {
			return fmt.Errorf("evidence pack expands beyond the size limit")
		}
		if clean == "evidence.json" {
			raw, err := readZipMember(member, MaxManifestEntryBytes)
			if err != nil {
				return err
			}
			manifestRaw = raw
		}
	}
	if !hasManifest {
		return fmt.Errorf("evidence pack is missing evidence.json")
	}
	pack, err := DecodePack(manifestRaw)
	if err != nil {
		return fmt.Errorf("evidence pack manifest: %w", err)
	}
	referenced := make(map[string]struct{}, len(pack.Recordings))
	for _, recording := range pack.Recordings {
		referenced[recording.Path] = struct{}{}
	}
	for name := range seen {
		if name == "evidence.json" {
			continue
		}
		if _, ok := referenced[name]; !ok {
			return fmt.Errorf("evidence pack contains an unbound or extraneous recording member %q", name)
		}
	}
	for reference := range referenced {
		if _, ok := seen[reference]; !ok {
			return fmt.Errorf("evidence pack is missing manifest recording %q", reference)
		}
	}
	for _, member := range reader.File {
		clean, ok := cleanNames[member]
		if !ok {
			continue
		}
		if err := extractPackMember(member, destDir, clean); err != nil {
			return err
		}
	}
	return nil
}

func readZipMember(member *zip.File, limit int64) ([]byte, error) {
	source, err := member.Open()
	if err != nil {
		return nil, fmt.Errorf("evidence pack member could not be opened")
	}
	defer source.Close()
	raw, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil {
		return nil, fmt.Errorf("evidence pack member could not be read")
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("evidence pack member exceeds its size limit")
	}
	return raw, nil
}

func extractPackMember(member *zip.File, destDir, clean string) error {
	source, err := member.Open()
	if err != nil {
		return fmt.Errorf("evidence pack member could not be opened")
	}
	defer source.Close()
	targetPath := filepath.Join(destDir, filepath.FromSlash(clean))
	if !filepath.IsLocal(filepath.FromSlash(clean)) {
		return fmt.Errorf("evidence pack contains an unsafe member path")
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return fmt.Errorf("could not prepare extraction directory")
	}
	target, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("could not create extracted evidence member")
	}
	limit := int64(member.UncompressedSize64)
	written, copyErr := io.Copy(target, io.LimitReader(source, limit+1))
	closeErr := target.Close()
	if copyErr != nil || closeErr != nil || written != limit {
		return fmt.Errorf("evidence pack member has an invalid expanded size")
	}
	return nil
}
