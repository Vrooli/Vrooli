package gocache

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	corestorage "github.com/vrooli/api-core/storage"
)

// OpenAlternateStore accepts an exact, initialized Go cache root other than
// the effective default store.
func OpenAlternateStore(path string) (Store, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
		return Store{}, errors.New("a lower target requires an explicit, clean absolute alternate --cache path")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Store{}, fmt.Errorf("resolve alternate cache: %w", err)
	}
	if path != resolved {
		return Store{}, errors.New("alternate cache path must be the actual directory, without symlinks")
	}
	info, err := os.Stat(path)
	if err != nil {
		return Store{}, err
	}
	if err := verifyAlternateBoundaries(path, info); err != nil {
		return Store{}, err
	}
	configured := corestorage.ResolveGoSettings(func(key string) string {
		if key == "GOCACHE" {
			return ""
		}
		return os.Getenv(key)
	}, corestorage.HostGoDirs()).Cache
	for _, defaultPath := range []string{os.Getenv("GOCACHE"), configured} {
		if defaultPath == "" || defaultPath == "off" {
			continue
		}
		defaultInfo, defaultErr := os.Stat(defaultPath)
		if defaultErr != nil && !errors.Is(defaultErr, os.ErrNotExist) {
			return Store{}, fmt.Errorf("verify default cache identity: %w", defaultErr)
		}
		if filepath.Clean(defaultPath) == path || defaultErr == nil && os.SameFile(info, defaultInfo) {
			return Store{}, errors.New("a lower target requires an alternate cache other than the default GOCACHE")
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return Store{}, err
	}
	defer root.Close()

	readme, err := root.Lstat("README")
	if err != nil || !readme.Mode().IsRegular() {
		return Store{}, errors.New("alternate cache is missing its Go build-cache README")
	}
	file, err := root.Open("README")
	if err != nil {
		return Store{}, err
	}
	defer file.Close()
	header, err := bufio.NewReader(io.LimitReader(file, 256)).ReadString('\n')
	if err != nil || header != "This directory holds cached build artifacts from the Go build system.\n" {
		return Store{}, errors.New("alternate cache README does not identify a Go build cache")
	}
	for _, name := range []string{StateDirName, filepath.Join(StateDirName, sessionsDirName)} {
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			return Store{}, fmt.Errorf("alternate cache has invalid protocol directory %s", name)
		}
	}
	return Store{Root: path}, nil
}
