// Package library owns photo-library metadata and folder-relative paths.
package library

import (
	"errors"
	"io/fs"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var ErrInvalidRelativePath = errors.New("invalid library-relative path")

// NormalizeRelativePath stores paths independently of the browser's host OS.
// It accepts slash or backslash separators, normalizes Unicode to NFC, and
// rejects absolute paths, traversal, empty components, and control characters.
func NormalizeRelativePath(raw string) (string, error) {
	value := norm.NFC.String(strings.ReplaceAll(raw, "\\", "/"))
	if value == "." || !fs.ValidPath(value) || strings.Contains(value, ":") || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", ErrInvalidRelativePath
	}
	return value, nil
}
