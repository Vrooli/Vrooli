package releasedesk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	fieldSep  = "\x1f"
	recordSep = "\x1e"
)

func (b Builder) commits(ctx context.Context, dir, from, to string, resolver *Resolver) ([]Commit, error) {
	meta, err := b.Git.Read(ctx, dir, nil, maxLogBytes, "log", "--no-color", "--format="+recordSep+"%H"+fieldSep+"%P"+fieldSep+"%an"+fieldSep+"%aI"+fieldSep+"%s"+fieldSep+"%b", from+".."+to)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	index := map[string]int{}
	for _, record := range strings.Split(string(meta), recordSep) {
		if strings.TrimSpace(record) == "" {
			continue
		}
		fields := strings.SplitN(record, fieldSep, 6)
		if len(fields) < 6 {
			continue
		}
		c := Commit{SHA: strings.TrimSpace(fields[0]), Author: fields[2], AuthoredAt: fields[3], Title: strings.TrimSpace(fields[4])}
		c.Merge = len(strings.Fields(fields[1])) > 1
		c.HasBody = strings.TrimSpace(fields[5]) != ""
		index[c.SHA] = len(commits)
		commits = append(commits, c)
	}
	names, err := b.Git.Read(ctx, dir, nil, maxLogBytes, "log", "--no-color", "--no-merges", "--no-renames", "--format="+recordSep+"%H", "--name-only", "-z", from+".."+to)
	if err != nil {
		return nil, err
	}
	assignCommitAreas(commits, index, names, resolver)
	return commits, nil
}

// parseRawDiff reads `git diff --raw -z --no-abbrev` output.
func parseRawDiff(raw []byte) []FileChange {
	var out []FileChange
	tokens := bytes.Split(raw, []byte{0})
	for i := 0; i < len(tokens); i++ {
		header := string(tokens[i])
		if !strings.HasPrefix(header, ":") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(header, ":"))
		if len(fields) < 5 || i+1 >= len(tokens) {
			continue
		}
		status := fields[4]
		change := FileChange{Status: status[:1], OldBlob: nonZero(fields[2]), NewBlob: nonZero(fields[3])}
		if (status[0] == 'R' || status[0] == 'C') && i+2 < len(tokens) {
			change.OldPath = string(tokens[i+1])
			change.Path = string(tokens[i+2])
			i += 2
		} else {
			change.Path = string(tokens[i+1])
			i++
		}
		out = append(out, change)
	}
	return out
}

func nonZero(sha string) string {
	if strings.Trim(sha, "0") == "" {
		return ""
	}
	return sha
}

// applyNumstat merges `git diff --numstat -z` counts into changes by path.
func applyNumstat(changes []FileChange, raw []byte) {
	byPath := make(map[string]*FileChange, len(changes))
	for i := range changes {
		byPath[changes[i].Path] = &changes[i]
	}
	tokens := bytes.Split(raw, []byte{0})
	for i := 0; i < len(tokens); i++ {
		line := string(tokens[i])
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		target := parts[2]
		if target == "" && i+2 < len(tokens) {
			// Rename: the next two tokens are the old and new paths.
			target = string(tokens[i+2])
			i += 2
		}
		change := byPath[target]
		if change == nil {
			continue
		}
		if parts[0] == "-" || parts[1] == "-" {
			change.Binary = true
			continue
		}
		change.Added, _ = strconv.ParseInt(parts[0], 10, 64)
		change.Removed, _ = strconv.ParseInt(parts[1], 10, 64)
	}
}

// fingerprint identifies an area's net change content. Equal fingerprints at
// two pins mean the area's summary inputs from files are unchanged.
func fingerprint(files []FileChange) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\n", f.Status, f.OldPath, f.Path, f.OldBlob, f.NewBlob)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

type treeIndex struct {
	cliManifest string
	blobs       map[string]string
	sizes       map[string]int
	paths       []string // sorted
}

func (t *treeIndex) has(p string) bool { _, ok := t.blobs[p]; return ok }

func (t *treeIndex) hasPrefix(prefix string) bool {
	i := sort.SearchStrings(t.paths, prefix)
	return i < len(t.paths) && strings.HasPrefix(t.paths[i], prefix)
}

// under returns paths under prefix in sorted order.
func (t *treeIndex) under(prefix string) []string {
	i := sort.SearchStrings(t.paths, prefix)
	var out []string
	for ; i < len(t.paths) && strings.HasPrefix(t.paths[i], prefix); i++ {
		out = append(out, t.paths[i])
	}
	return out
}

func readTree(ctx context.Context, git GitReader, dir, commit string) (*treeIndex, error) {
	out, err := git.Read(ctx, dir, nil, maxTreeBytes, "ls-tree", "-r", "-z", "-l", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	t := &treeIndex{blobs: map[string]string{}, sizes: map[string]int{}}
	for _, entry := range bytes.Split(out, []byte{0}) {
		meta, p, ok := strings.Cut(string(entry), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 4 || fields[1] != "blob" {
			continue
		}
		t.blobs[p] = fields[2]
		t.sizes[p], _ = strconv.Atoi(fields[3])
		t.paths = append(t.paths, p)
	}
	sort.Strings(t.paths)
	return t, nil
}

// readBlobs reads blob contents through one `cat-file --batch` process.
// Blobs larger than maxBlobBytes are skipped by the caller's choice of IDs.
func readBlobs(ctx context.Context, git GitReader, dir string, ids []string) (map[string][]byte, error) {
	if len(ids) == 0 {
		return map[string][]byte{}, nil
	}
	var input bytes.Buffer
	seen := map[string]bool{}
	var unique []string
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
		input.WriteString(id)
		input.WriteByte('\n')
	}
	out, err := git.Read(ctx, dir, input.Bytes(), len(unique)*(maxBlobBytes+128)+4096, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	return parseBatchBlobs(out, len(unique))
}

func assignCommitAreas(commits []Commit, index map[string]int, names []byte, resolver *Resolver) {
	for _, record := range strings.Split(string(names), recordSep) {
		record = strings.Trim(record, "\x00\n")
		if record == "" {
			continue
		}
		parts := strings.FieldsFunc(record, func(r rune) bool { return r == 0 || r == '\n' })
		if len(parts) == 0 {
			continue
		}
		i, ok := index[strings.TrimSpace(parts[0])]
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, p := range parts[1:] {
			key := resolver.Resolve(p).Key
			if !seen[key] {
				seen[key] = true
				commits[i].Areas = append(commits[i].Areas, key)
			}
		}
		sort.Strings(commits[i].Areas)
	}
}

func parseBatchBlobs(out []byte, count int) (map[string][]byte, error) {
	result := make(map[string][]byte, count)
	for len(out) > 0 {
		nl := bytes.IndexByte(out, '\n')
		if nl < 0 {
			break
		}
		header := strings.Fields(string(out[:nl]))
		out = out[nl+1:]
		if len(header) == 2 && header[1] == "missing" {
			continue
		}
		if len(header) < 3 {
			return result, errors.New("unexpected cat-file header")
		}
		size, convErr := strconv.Atoi(header[2])
		if convErr != nil || size < 0 || size > len(out) {
			return result, errors.New("truncated cat-file output")
		}
		result[header[0]] = append([]byte(nil), out[:size]...)
		out = out[size:]
		out = bytes.TrimPrefix(out, []byte("\n"))
	}

	return result, nil
}
