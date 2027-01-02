// Package measurement resolves read-only storage observations. Expanded paths
// must never be used as authorization to prune or reclaim.
package measurement

import (
	"context"
	storage "github.com/vrooli/api-core/storage"
	"os"
	"path/filepath"
	"strings"
)

// Pattern checks the declaration, so a literal bracket in a resolved home
// or repository name does not turn an ordinary path into a pattern.
func Pattern(path storage.PortablePath, platform storage.Platform) bool {
	value := path.Value
	if path.ByOS != nil {
		selected := path.ByOS[storage.NormalizePlatform(string(platform))]
		if selected == nil {
			return false
		}
		value = *selected
	}
	return strings.ContainsAny(value, "*?[")
}

// Roots expands one segment at a time so an intermediate symlink
// inside a shared temporary directory cannot redirect a scan to another tree.
func Roots(ctx context.Context, pattern, kind string) ([]string, error) {
	i := strings.IndexAny(pattern, "*?[")
	if i < 0 {
		return nil, nil
	}
	base := filepath.Dir(pattern[:i])
	suffix, err := filepath.Rel(base, pattern)
	if err != nil {
		return nil, err
	}
	roots := []string{base}
	parts := strings.Split(suffix, string(filepath.Separator))
	for n, part := range parts {
		if _, err := filepath.Match(part, ""); err != nil {
			return nil, err
		}
		var next []string
		for _, dir := range roots {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			names := []string{part}
			if strings.ContainsAny(part, "*?[") {
				names = nil
				entries, err := os.ReadDir(dir)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				for _, entry := range entries {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					match, err := filepath.Match(part, entry.Name())
					if err != nil {
						return nil, err
					}
					if match {
						names = append(names, entry.Name())
					}
				}
			}
			for _, name := range names {
				path := filepath.Join(dir, name)
				info, err := os.Lstat(path)
				if err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				if err != nil || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
				wantDir := n < len(parts)-1 || kind == "dir"
				if (wantDir && info.IsDir()) || (!wantDir && kind == "file" && info.Mode().IsRegular()) {
					next = append(next, path)
				}
			}
		}
		roots = next
	}
	return roots, nil
}
