package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"audio-tools/cmd/rank-models/shortlist"
)

func verifyLocalEvidence(directory string, rows []shortlist.ShortlistEvidence) (int, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return 0, fmt.Errorf("open local evidence root: %w", err)
	}
	defer root.Close()

	digests := make(map[string]string)
	verified := 0
	for _, row := range rows {
		if !strings.HasPrefix(strings.ToLower(row.ResultsURL), "file:") {
			continue
		}
		path, err := evidenceRelativePath(absolute, row.ResultsURL)
		if err != nil {
			return 0, fmt.Errorf("model %q local evidence: %w", row.ModelID, err)
		}
		digest, cached := digests[path]
		if !cached {
			digest, err = localEvidenceDigest(root, path)
			if err != nil {
				return 0, fmt.Errorf("model %q local evidence: %w", row.ModelID, err)
			}
			digests[path] = digest
		}
		if row.ResultsRevision != digest {
			return 0, fmt.Errorf("model %q local evidence SHA-256 differs from results_revision", row.ModelID)
		}
		verified++
	}
	return verified, nil
}

func evidenceRelativePath(root, rawURL string) (string, error) {
	ref, err := url.Parse(rawURL)
	if err != nil || ref.Host != "" || ref.Opaque != "" || ref.User != nil ||
		ref.RawQuery != "" || ref.ForceQuery || ref.Fragment != "" {
		return "", fmt.Errorf("expected a local file URL without authority, query, or fragment")
	}
	path := ref.Path
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("file URL path must be absolute")
	}
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == "." || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("file URL is outside the evidence root")
	}
	return relative, nil
}

func localEvidenceDigest(root *os.Root, path string) (string, error) {
	info, err := root.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("source is not a regular file")
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}
