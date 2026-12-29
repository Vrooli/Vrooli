// Package folders links approved directories as read-only metadata sources.
// No source file is opened, parsed, copied or registered as executable.
package folders

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"prompt-manager/handlers/profile"
)

type root struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"`
}
type match struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}
type result struct {
	Root       root    `json:"root"`
	Status     string  `json:"status"`
	Matches    []match `json:"matches"`
	Duplicates int     `json:"duplicates"`
	ReadOnly   bool    `json:"readOnly"`
}
type handler struct {
	data  string
	paths []string
}

func Mount(v1 *mux.Router, data, config string) {
	h := handler{data: data}
	seen := map[string]bool{}
	for _, path := range filepath.SplitList(config) {
		path = filepath.Clean(path)
		if !filepath.IsAbs(path) || filepath.Dir(path) == path || seen[path] {
			continue
		}
		seen[path] = true
		h.paths = append(h.paths, path)
	}
	v1.HandleFunc("/agent-folders", h.serve).Methods(http.MethodGet)
	v1.HandleFunc("/agent-folders/{action:preview|link|unlink}", h.serve).Methods(http.MethodPost)
}

func key(scope, path string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(scope+"\x00"+path)))
}

func (h handler) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	out := json.NewEncoder(w)
	fail := func(code int, msg string) { w.WriteHeader(code); _ = out.Encode(map[string]string{"error": msg}) }
	action := mux.Vars(r)["action"]
	if len(h.paths) == 0 && action == "" {
		_ = out.Encode(catalog([]root{}))
		return
	}
	ctx := r.Context()
	p, err := authn.RequireIndependentHuman(ctx)
	mapped := p.Source == identity.SourceCloudflareAccess && p.CanonicalSubject != "" && p.CanonicalSubject == p.OwnerSubject()
	if err != nil || (!mapped && p.Source != identity.SourcePersonalLocal && p.Source != identity.SourceScenarioAuthenticator) {
		fail(401, "local operator required")
		return
	}
	if _, err = authn.RequireCapability(ctx, "prompt-manager:read"); err != nil {
		fail(403, "read permission required")
		return
	}
	if action == "link" || action == "unlink" {
		if _, err = authn.RequireCapability(ctx, "prompt-manager:write"); err != nil {
			fail(403, "write permission required")
			return
		}
	}
	unavailable := func() { fail(503, "folder link storage unavailable") }
	scope, err := profile.OperatorScope(ctx, h.data)
	if err != nil {
		unavailable()
		return
	}
	var input struct {
		ID string `json:"id"`
	}
	if action != "" {
		typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if typ != "application/json" || dec.Decode(&input) != nil || input.ID == "" || dec.Decode(new(any)) != io.EOF {
			fail(400, "expected a folder ID")
			return
		}
	}
	roots := make([]root, 0, len(h.paths))
	dir := filepath.Join(h.data, "agent-folder-links")
	for _, path := range h.paths {
		id := key(scope, path)
		if action != "" && id != input.ID {
			continue
		}
		marker := filepath.Join(dir, id)
		_, err = os.Lstat(marker)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			unavailable()
			return
		}
		item := root{id, filepath.Base(path), err == nil}
		if action == "" {
			roots = append(roots, item)
			continue
		}
		res := result{Root: item, ReadOnly: true, Matches: []match{}, Status: "unlinked"}
		if action == "unlink" {
			if err = os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
				unavailable()
				return
			}
			res.Root.Linked = false
		} else {
			res.scan(ctx, path, key(scope, "agent-directory"))
			if action == "link" {
				if res.Status != "available" || len(res.Matches) == 0 {
					fail(409, "a complete scan with at least one match is required")
					return
				}
				if err = os.MkdirAll(dir, 0700); err != nil {
					unavailable()
					return
				}
				// Create an empty marker atomically. Never truncate an existing file.
				f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err == nil {
					err = f.Close()
				}
				if err != nil && !errors.Is(err, os.ErrExist) {
					unavailable()
					return
				}
				res.Root.Linked = true
			}
		}
		_ = out.Encode(res)
		return
	}
	if action != "" {
		fail(404, "folder unavailable for this profile")
		return
	}
	_ = out.Encode(catalog(roots))
}

func catalog(roots []root) map[string]any {
	return map[string]any{"enabled": len(roots) > 0, "roots": roots, "adapter": "folder/v1", "readOnly": true}
}

// Open each component relative to its pinned parent. A symlink or a
// replacement between inspection and opening invalidates the selection.
func approvedRoot(path string) (*os.Root, error) {
	volume := filepath.VolumeName(path) + string(filepath.Separator)
	current, err := os.OpenRoot(volume)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, volume), string(filepath.Separator)) {
		before, err := current.Lstat(part)
		if err != nil || !before.IsDir() {
			current.Close()
			return nil, os.ErrInvalid
		}
		next, err := current.OpenRoot(part)
		current.Close()
		if err != nil {
			return nil, err
		}
		after, err := next.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			next.Close()
			return nil, os.ErrInvalid
		}
		current = next
	}
	return current, nil
}

// Pin each child to the directory that was enumerated. Opening a relative
// path from the original root could follow a directory swapped for a symlink
// after enumeration, silently attributing another directory's markers to it.
func openUnchangedDirectory(parent *os.Root, name string, before os.FileInfo) (*os.Root, error) {
	if !before.IsDir() {
		return nil, os.ErrInvalid
	}
	next, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := next.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		next.Close()
		return nil, os.ErrInvalid
	}
	return next, nil
}

func (res *result) scan(ctx context.Context, path, candidateScope string) {
	res.Status = "missing"
	fs, err := approvedRoot(path)
	if err != nil {
		return
	}
	defer fs.Close()
	res.Status = "available"
	remaining := 10000
	var walk func(*os.Root, string, int)
	walk = func(sub *os.Root, rel string, depth int) {
		if depth > 16 || ctx.Err() != nil {
			res.Status = "partial"
			return
		}
		dir, err := sub.Open(".")
		if err != nil {
			res.Status = "partial"
			return
		}
		entries, err := dir.ReadDir(remaining + 1)
		dir.Close()
		if err != nil && err != io.EOF || len(entries) > remaining {
			remaining = 0
			res.Status = "partial"
			return
		}
		remaining -= len(entries)
		marker := ""
		for _, entry := range entries {
			name := entry.Name()
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			child := filepath.Join(rel, name)
			if entry.IsDir() {
				if name == ".git" || name == "node_modules" {
					continue
				}
				before, err := entry.Info()
				if err != nil {
					res.Status = "partial"
					continue
				}
				next, err := openUnchangedDirectory(sub, name, before)
				if err != nil {
					res.Status = "partial"
					continue
				}
				walk(next, child, depth+1)
				next.Close()
				if remaining == 0 && res.Status == "partial" {
					return
				}
			} else if (name == "agent.json" || name == "AGENT.md") && entry.Type().IsRegular() {
				if marker == "" || name == "agent.json" {
					marker = child
				}
			}
		}
		if marker != "" {
			name := filepath.Base(rel)
			if rel == "." {
				name = res.Root.Name
			}
			res.Matches = append(res.Matches, match{key(candidateScope, filepath.Join(path, rel)), name, filepath.ToSlash(marker)})
		}
	}
	walk(fs, ".", 0)
	sort.Slice(res.Matches, func(i, j int) bool { return res.Matches[i].Path < res.Matches[j].Path })
	seen := map[string]bool{}
	for _, m := range res.Matches {
		name := strings.ToLower(m.Name)
		if seen[name] {
			res.Duplicates++
		}
		seen[name] = true
	}
}
