// Package library owns photo-library metadata and folder-relative paths.
package library

import (
	"errors"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var ErrInvalidRelativePath = errors.New("invalid library-relative path")

// NormalizeRelativePath stores paths independently of the browser's host OS.
// It accepts slash or backslash separators, normalizes Unicode to NFC, and
// rejects absolute paths, traversal, empty components, and control characters.
func NormalizeRelativePath(raw string) (string, error) {
	if raw == "" || !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", ErrInvalidRelativePath
	}

	value := norm.NFC.String(strings.ReplaceAll(raw, "\\", "/"))
	if strings.HasPrefix(value, "/") || path.IsAbs(value) {
		return "", ErrInvalidRelativePath
	}
	parts := strings.Split(value, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.Contains(part, ":") {
			return "", ErrInvalidRelativePath
		}
		for _, r := range part {
			if unicode.IsControl(r) {
				return "", ErrInvalidRelativePath
			}
		}
	}
	clean := path.Clean(strings.Join(parts, "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrInvalidRelativePath
	}
	return clean, nil
}
