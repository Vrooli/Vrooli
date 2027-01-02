// Package windowsinstaller reads NSIS installers without executing them.
// It is shared by the native signing custodian and the portable verifier.
package windowsinstaller

import (
	"crypto/sha256"
	"crypto/sha512"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
)

// Payload uses entry names relative to win-unpacked, with slash
// separators. It covers all regular files, independently of OS signing.
type Payload map[string]PayloadFile

type PayloadFile struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"` // lowercase hex, as in the installed file list
}

func ValidName(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\"<>|?*") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
			return false
		}
		device, _, _ := strings.Cut(strings.ToUpper(component), ".")
		switch device {
		case "AUX", "CON", "NUL", "PRN":
			return false
		}
		if len(device) == 4 && (device[:3] == "COM" || device[:3] == "LPT") && device[3] >= '1' && device[3] <= '9' {
			return false
		}
	}
	return true
}

// Receipt is shared with desktop recovery. Sort the UTF-8 names by raw bytes.
// Hash one line per file, raw lowercase SHA-256, tab, decimal length, tab,
// exact name and LF. JSON encoding and host paths are deliberately irrelevant.
func (p Payload) Receipt() (string, int64, error) {
	const maxBytes int64 = 8 << 30
	var total int64
	h := sha256.New()
	seen := make(map[string]bool, len(p))
	for _, name := range slices.Sorted(maps.Keys(p)) {
		file := p[name]
		key := strings.ToLower(name)
		if !ValidName(name) || seen[key] || file.Bytes < 0 || file.Bytes > maxBytes-total || len(file.SHA256) != 64 || strings.Trim(file.SHA256, "0123456789abcdef") != "" {
			return "", 0, errors.New("invalid, duplicate or oversized Windows payload")
		}
		seen[key] = true
		fmt.Fprintf(h, "%s\t%d\t%s\n", file.SHA256, file.Bytes, name)
		total += file.Bytes
	}
	if total == 0 {
		return "", 0, errors.New("empty Windows payload")
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), total, nil
}

// RequiresSignature identifies the executable extensions whose
// platform receipts are mandatory even without an MZ prefix.
func RequiresSignature(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".exe", ".dll", ".node", ".sys", ".ocx":
		return true
	}
	return false
}

// CertificateTableDigest identifies the embedded signature bytes. This is an
// identity check only. Trust, publisher and timestamp require OS verification.
func CertificateTableDigest(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("a regular Windows executable is required")
	}
	executable, err := pe.NewFile(f)
	if err != nil {
		return "", fmt.Errorf("read executable header: %w", err)
	}
	defer executable.Close()
	var dir pe.DataDirectory
	switch header := executable.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		dir = header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	case *pe.OptionalHeader64:
		dir = header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	}
	// Unlike data sections this directory is addressed by file offset.
	offset, size := int64(dir.VirtualAddress), int64(dir.Size)
	if offset <= 0 || offset%8 != 0 || size <= 8 || size > 8<<20 || size%8 != 0 || offset+size != info.Size() {
		return "", errors.New("missing or invalid embedded Windows signature")
	}
	var header [8]byte
	if _, err := f.ReadAt(header[:], offset); err != nil {
		return "", err
	}
	length := int64(binary.LittleEndian.Uint32(header[:]))
	if length <= 8 || (length+7)&^7 != size || binary.LittleEndian.Uint16(header[4:]) != 0x0200 || binary.LittleEndian.Uint16(header[6:]) != 2 {
		return "", errors.New("expected one embedded Authenticode signature")
	}
	h := sha512.New()
	if n, err := io.Copy(h, io.NewSectionReader(f, offset, size)); err != nil || n != size {
		return "", errors.New("incomplete Windows signature table")
	}
	return fmt.Sprintf("sha512:%x", h.Sum(nil)), nil
}
