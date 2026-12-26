package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	breachCorpusEnv = "SECRETS_MANAGER_BREACH_CORPUS"
	maxCorpusBytes  = 64 << 20
)

// Only the operator can select this local file. Stream it once per Checkup,
// after releasing the database cursor or memory lock. A corpus lookup never
// runs during create, edit, unlock or sign-in.
type breachLookup struct {
	path       string
	byDigest   map[[sha256.Size]byte][]string
	incomplete bool
}

func localBreachLookup() *breachLookup {
	path := os.Getenv(breachCorpusEnv)
	if path == "" {
		return nil
	}
	return &breachLookup{path: path, byDigest: make(map[[sha256.Size]byte][]string)}
}

func (b *breachLookup) add(id, password string) {
	digest := sha256.Sum256([]byte(password))
	b.byDigest[digest] = append(b.byDigest[digest], id)
}

// Never return a partial result or an error containing a path, line or digest.
func (b *breachLookup) matches(ctx context.Context) ([]string, bool) {
	if b.incomplete {
		return nil, false
	}
	file, info, ok := openCorpus(b.path)
	if !ok {
		return nil, false
	}
	defer file.Close()
	return b.scanCorpus(ctx, file, info)
}

func openCorpus(path string) (*os.File, os.FileInfo, bool) {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return nil, nil, false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxCorpusBytes {
		return nil, nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, false
	}

	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) {
		_ = file.Close()
		return nil, nil, false
	}

	return file, info, true
}

func (b *breachLookup) scanCorpus(ctx context.Context, file *os.File, info os.FileInfo) ([]string, bool) {
	reader := &io.LimitedReader{R: file, N: info.Size() + 1}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 4096)
	ids := []string{}
	for scanner.Scan() {
		row := scanner.Bytes()
		if ctx.Err() != nil || len(row) != 2*sha256.Size {
			return nil, false
		}
		var digest [sha256.Size]byte
		if _, err := hex.Decode(digest[:], row); err != nil {
			return nil, false
		}
		if matches, ok := b.byDigest[digest]; ok {
			ids = append(ids, matches...)
			delete(b.byDigest, digest)
		}
	}
	if scanner.Err() != nil || reader.N != 1 || !unchangedCorpus(file, info) {
		return nil, false
	}
	sort.Strings(ids)
	return ids, true
}

func unchangedCorpus(file *os.File, info os.FileInfo) bool {
	end, err := file.Stat()
	return err == nil && end.Size() == info.Size() && end.ModTime().Equal(info.ModTime())
}
