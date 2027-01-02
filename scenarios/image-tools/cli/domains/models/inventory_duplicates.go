package models

import (
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

// A receipt describes a whole installation. Two adapters with different
// receipts can still carry exactly the same multi-gigabyte encoder.
type repeatedFileGroup struct {
	SHA256    string   `json:"sha256"`
	FileBytes int64    `json:"file_bytes"`
	Paths     []string `json:"paths"`
}

func (report *inventoryReport) findRepeatedFiles(seen map[string]inodeInfo, minimum int64) {
	bySize := map[int64][]inodeInfo{}
	for _, file := range seen {
		if file.info.Size() >= minimum && file.info.Mode().IsRegular() {
			bySize[file.info.Size()] = append(bySize[file.info.Size()], file)
		}
	}
	for _, size := range slices.Sorted(maps.Keys(bySize)) {
		candidates := bySize[size]
		if len(candidates) < 2 {
			continue
		}
		byHash := map[string][]string{}
		for _, file := range candidates {
			digest, err := file.inventoryDigest()
			if err != nil {
				report.Findings = append(report.Findings, fmt.Sprintf("duplicate scan skipped %s: %v", file.path, err))
				continue
			}
			byHash[digest] = append(byHash[digest], file.path)
		}
		for _, digest := range slices.Sorted(maps.Keys(byHash)) {
			paths := byHash[digest]
			if len(paths) < 2 {
				continue
			}
			slices.Sort(paths)
			report.RepeatedFiles = append(report.RepeatedFiles, repeatedFileGroup{SHA256: digest, FileBytes: size, Paths: paths})
			report.Findings = append(report.Findings, fmt.Sprintf("identical content (%d bytes per file, sha256 %s) at %s. Each installation may require its own copy. No removal inferred.", size, digest, strings.Join(paths, ", ")))
		}
	}
}

func (file inodeInfo) inventoryDigest() (string, error) {
	// Follow neither a newly substituted file nor an external symlink target.
	stable := func() error {
		info, err := os.Lstat(file.path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || !os.SameFile(info, file.info) || !info.ModTime().Equal(file.info.ModTime()) || info.Size() != file.info.Size() {
			return fmt.Errorf("symlink or changed file")
		}
		return nil
	}
	if err := stable(); err != nil {
		return "", err
	}
	f, err := os.Open(file.path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(file.info, info) {
		return "", fmt.Errorf("file changed during open")
	}
	h := sha256.New()
	if _, err := io.CopyN(h, f, file.info.Size()); err != nil {
		return "", err
	}
	if err := stable(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
