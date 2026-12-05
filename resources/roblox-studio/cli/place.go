package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (s studio) openPlace(path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".rbxl", ".rbxlx":
	default:
		return fmt.Errorf("expected a local .rbxl or .rbxlx place: %q", path)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return fmt.Errorf("read local place: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("place is not a regular file: %q", path)
	}
	exe, err := s.launchableStudio()
	if err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return fmt.Errorf("resolve local place directory: %w", err)
	}
	windowsPath, err := s.windowsPlacePath(filepath.Join(dir, filepath.Base(absolute)))
	if err != nil {
		return err
	}
	if len(s.studioPIDs()) != 0 {
		return fmt.Errorf("Roblox Studio is already open. Use File > Open in the existing window, or save and close Studio before running this command again")
	}
	if err := s.launch(exe, os.O_APPEND, windowsPath); err != nil {
		return fmt.Errorf("launch Roblox Studio with local place: %w", err)
	}
	fmt.Printf("Roblox Studio launch requested for %s\n", absolute)
	return nil
}

func (s studio) windowsPlacePath(path string) (string, error) {
	// Kombucha does not bundle winepath. Use the managed prefix's drive
	// mappings and prefer the most specific match.
	mappings := filepath.Join(s.prefix, "dosdevices")
	drives, err := os.ReadDir(mappings)
	if err != nil {
		return "", fmt.Errorf("read managed Wine drive mappings: %w", err)
	}
	var windowsPath string
	var bestRootLength int
	for _, drive := range drives {
		name := drive.Name()
		if len(name) != 2 || name[0] < 'a' || name[0] > 'z' || name[1] != ':' {
			continue
		}
		root, err := filepath.EvalSymlinks(filepath.Join(mappings, name))
		if err != nil || len(root) <= bestRootLength {
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") ||
			strings.ContainsAny(rel, "\\:*?\"<>|") {
			continue
		}
		windowsPath = strings.ToUpper(name) + `\` + strings.ReplaceAll(rel, "/", `\`)
		bestRootLength = len(root)
	}
	if windowsPath == "" {
		return "", fmt.Errorf("no managed Wine drive can address local place %q", path)
	}
	return windowsPath, nil
}
