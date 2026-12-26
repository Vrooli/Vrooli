package library

import (
	"errors"
	"testing"
)

func TestNormalizeRelativePath(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "flat file", in: "photo.jpg", want: "photo.jpg"},
		{name: "nested file", in: "2026/trip/photo.jpg", want: "2026/trip/photo.jpg"},
		{name: "windows separators", in: `2026\trip\photo.jpg`, want: "2026/trip/photo.jpg"},
		{name: "unicode nfc", in: "cafe\u0301/photo.jpg", want: "café/photo.jpg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeRelativePath(tt.in)
			if err != nil {
				t.Fatalf("NormalizeRelativePath(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Fatalf("NormalizeRelativePath(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNormalizeRelativePathRejectsUnsafePaths(t *testing.T) {
	for _, raw := range []string{
		"", "/etc/passwd", `C:\photos\photo.jpg`, `\\server\share\photo.jpg`,
		"../photo.jpg", "photos/../photo.jpg", "photos//photo.jpg", "./photo.jpg",
		"photos/./photo.jpg", "photos/photo.jpg\x00", "photos/photo\n.jpg",
	} {
		t.Run(raw, func(t *testing.T) {
			if got, err := NormalizeRelativePath(raw); !errors.Is(err, ErrInvalidRelativePath) || got != "" {
				t.Fatalf("NormalizeRelativePath(%q) = %q, %v; want invalid path", raw, got, err)
			}
		})
	}
}
