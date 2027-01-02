// Package flowbundle is the bounded wire container a dispatched remote flow
// returns to its control plane: the JSON run result plus the retained evidence
// bytes the result references. It is deliberately independent of the API and
// CLI modules so both ends share one format without importing each other.
package flowbundle

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

const (
	// Version is the only bundle format this build writes or accepts.
	Version = 1
	// MaxFlowJSONBytes bounds the encoded flow a dispatch may carry.
	MaxFlowJSONBytes = 1 << 20
	// MaxTotalBytes bounds the uncompressed bundle: one result plus evidence.
	MaxTotalBytes = 128 << 20
	// MaxEntries bounds member count independently of payload size.
	MaxEntries = 256
)

const (
	manifestEntry = "bundle.json"
	resultEntry   = "result.json"
)

var evidenceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ValidEvidenceID reports whether id is a safe evidence member name.
func ValidEvidenceID(id string) bool { return evidenceID.MatchString(id) }

// EvidenceFile names one local evidence payload to place in a bundle.
type EvidenceFile struct {
	ID   string
	Path string
}

// Bundle is the decoded bounded contents of one flow bundle.
type Bundle struct {
	Result   []byte
	Evidence map[string][]byte
}

type manifest struct {
	Version int `json:"version"`
}

// WriteFiles writes a gzip-compressed tar bundle from result JSON and local
// files. File sizes are checked before any bytes are written so a bounded
// caller cannot publish a truncated or oversized container.
func WriteFiles(w io.Writer, result []byte, files []EvidenceFile) error {
	if w == nil {
		return errors.New("flow bundle writer is required")
	}
	if len(result) == 0 || !json.Valid(result) {
		return errors.New("flow bundle result must be valid JSON")
	}
	if len(result) > MaxTotalBytes {
		return fmt.Errorf("flow bundle result exceeds %d bytes", MaxTotalBytes)
	}
	if len(files)+2 > MaxEntries {
		return fmt.Errorf("flow bundle exceeds %d entries", MaxEntries)
	}
	sorted := append([]EvidenceFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	seen := make(map[string]bool, len(sorted))
	total := int64(len(result))
	type prepared struct {
		id   string
		path string
		size int64
	}
	entries := make([]prepared, 0, len(sorted))
	for _, file := range sorted {
		if !evidenceID.MatchString(file.ID) {
			return fmt.Errorf("invalid flow bundle evidence id %q", file.ID)
		}
		if seen[file.ID] {
			return fmt.Errorf("duplicate flow bundle evidence id %q", file.ID)
		}
		seen[file.ID] = true
		info, err := os.Stat(file.Path)
		if err != nil || !info.Mode().IsRegular() {
			if err != nil {
				return fmt.Errorf("stat flow bundle evidence %q: %w", file.ID, err)
			}
			return fmt.Errorf("flow bundle evidence %q is not a regular file", file.ID)
		}
		if info.Size() < 0 || total+info.Size() > MaxTotalBytes {
			return fmt.Errorf("flow bundle exceeds %d bytes", MaxTotalBytes)
		}
		total += info.Size()
		entries = append(entries, prepared{id: file.ID, path: file.Path, size: info.Size()})
	}
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	write := func(name string, data []byte) error {
		header := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	meta, err := json.Marshal(manifest{Version: Version})
	if err != nil {
		return err
	}
	if err := write(manifestEntry, meta); err != nil {
		return err
	}
	if err := write(resultEntry, result); err != nil {
		return err
	}
	for _, entry := range entries {
		header := &tar.Header{Name: "evidence/" + entry.id + ".bin", Mode: 0o600, Size: entry.size, Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		src, err := os.Open(entry.path)
		if err != nil {
			return fmt.Errorf("open flow bundle evidence %q: %w", entry.id, err)
		}
		written, copyErr := io.Copy(tw, io.LimitReader(src, entry.size))
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written != entry.size {
			return fmt.Errorf("flow bundle evidence %q changed while reading", entry.id)
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// Read decodes and bounds a gzip-compressed tar bundle. Only the exact
// manifest, result and evidence members are accepted; links, physical
// directories and path traversal are refused before data is retained.
func Read(r io.Reader) (Bundle, error) {
	if r == nil {
		return Bundle{}, errors.New("flow bundle reader is required")
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return Bundle{}, fmt.Errorf("open flow bundle: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var bundle Bundle
	bundle.Evidence = make(map[string][]byte)
	var sawManifest, sawResult bool
	var total int64
	for count := 0; ; count++ {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Bundle{}, fmt.Errorf("read flow bundle: %w", err)
		}
		if count >= MaxEntries {
			return Bundle{}, fmt.Errorf("flow bundle exceeds %d entries", MaxEntries)
		}
		if header == nil || header.Typeflag != tar.TypeReg || header.Linkname != "" {
			return Bundle{}, errors.New("flow bundle contains a non-regular entry")
		}
		name := strings.TrimPrefix(header.Name, "./")
		if name == "" || strings.HasPrefix(name, "/") || path.Clean(name) != name || strings.Contains(name, "\\") {
			return Bundle{}, errors.New("flow bundle contains an invalid member name")
		}
		if header.Size < 0 || total+header.Size > MaxTotalBytes {
			return Bundle{}, fmt.Errorf("flow bundle exceeds %d bytes", MaxTotalBytes)
		}
		total += header.Size
		read := func(limit int64) ([]byte, error) {
			data, err := io.ReadAll(io.LimitReader(tr, limit+1))
			if err != nil {
				return nil, err
			}
			if int64(len(data)) > limit {
				return nil, fmt.Errorf("flow bundle member %q exceeds its bound", name)
			}
			return data, nil
		}
		switch {
		case name == manifestEntry:
			if sawManifest {
				return Bundle{}, errors.New("flow bundle contains duplicate manifest")
			}
			sawManifest = true
			data, err := read(1024)
			if err != nil {
				return Bundle{}, err
			}
			var meta manifest
			if err := json.Unmarshal(data, &meta); err != nil || meta.Version != Version {
				return Bundle{}, errors.New("flow bundle manifest version is unsupported")
			}
		case name == resultEntry:
			if sawResult {
				return Bundle{}, errors.New("flow bundle contains duplicate result")
			}
			sawResult = true
			data, err := read(MaxTotalBytes)
			if err != nil {
				return Bundle{}, err
			}
			if !json.Valid(data) {
				return Bundle{}, errors.New("flow bundle result is not valid JSON")
			}
			bundle.Result = data
		case strings.HasPrefix(name, "evidence/") && strings.HasSuffix(name, ".bin"):
			id := strings.TrimSuffix(strings.TrimPrefix(name, "evidence/"), ".bin")
			if !evidenceID.MatchString(id) {
				return Bundle{}, fmt.Errorf("flow bundle evidence id %q is invalid", id)
			}
			if _, exists := bundle.Evidence[id]; exists {
				return Bundle{}, fmt.Errorf("flow bundle contains duplicate evidence %q", id)
			}
			data, err := read(MaxTotalBytes)
			if err != nil {
				return Bundle{}, err
			}
			bundle.Evidence[id] = data
		default:
			return Bundle{}, fmt.Errorf("flow bundle contains unknown member %q", name)
		}
	}
	if !sawManifest || !sawResult {
		return Bundle{}, errors.New("flow bundle is incomplete")
	}
	return bundle, nil
}
