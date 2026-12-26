package storage

import (
	"path/filepath"
	"testing"
)

func TestWithinStorageHome(t *testing.T) {
	home := filepath.Join("root", "profile")
	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{name: "same directory", path: home, want: true},
		{name: "descendant", path: filepath.Join(home, "data", "resource"), want: true},
		{name: "prefix sibling", path: home + "-other", want: false},
		{name: "parent", path: filepath.Dir(home), want: false},
		{name: "traversal", path: filepath.Join(home, "..", "outside"), want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := withinStorageHome(tc.path, home); got != tc.want {
				t.Errorf("withinStorageHome(%q, %q) = %t, want %t", tc.path, home, got, tc.want)
			}
		})
	}
}
