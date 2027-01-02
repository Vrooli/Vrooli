// Package artifact pins bounded source text and owns conditional, receipted installation.
package artifact

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxFile = 2 << 20
const MaxScope = 64 << 20
const MaxEntries = 200

var pathPart = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)
var secret = regexp.MustCompile(`(?im)-----BEGIN (?:[A-Z0-9 ]* )?PRIVATE KEY-----|(?:^|[\s"'])(?:(?:api[_-]?key|password|secret|access[_-]?token)\b["']?\s*[:=]\s*["']?[a-z0-9._/+~-]{8,}|bearer\s+[a-z0-9._/+~-]{12,})|(?:ghp_|github_pat_|sk-(?:proj-)?)[a-z0-9_-]{20,}|AKIA[A-Z0-9]{16}`)

func Repository() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for ; ; dir = filepath.Dir(dir) {
		if st, err := os.Stat(filepath.Join(dir, "packages/proto/schemas")); err == nil && st.IsDir() {
			if _, err := os.Stat(filepath.Join(dir, "scenarios/tech-tree-designer")); err == nil {
				return dir
			}
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

func SafePath(name string) bool {
	if !fs.ValidPath(name) || len(name) > 320 || strings.Contains(name, "..") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !pathPart.MatchString(part) || strings.HasSuffix(part, ".") || !filepath.IsLocal(part) {
			return false
		}
	}
	return true
}

// ProgramDefinition admits only a scenario's canonical, inert program JSON
// for inspection. Installation and compiler paths still prohibit hidden roots.
func ProgramDefinition(name string) bool {
	parts := strings.Split(name, "/")
	return len(parts) == 5 && len(name) <= 320 && parts[0] == "scenarios" &&
		parts[2] == ".vrooli" && parts[3] == "program-runtime" && strings.HasSuffix(parts[4], ".json") &&
		SafePath(parts[1]) && SafePath(parts[4])
}

func CheckText(text string) error {
	if len(text) > MaxFile {
		return errors.New("text exceeds 2 MiB")
	}
	if strings.ContainsRune(text, 0) || !utf8.ValidString(text) {
		return errors.New("expected UTF-8 text")
	}
	// Each branch of the credential rule has a required literal. Bound
	// regexp work on large, ordinary documents without omitting a branch.
	// Long s (ſ) is also equivalent to s under regexp's Unicode case fold.
	lower := strings.ToLower(text)
	for _, prefix := range []string{"-----begin", "api", "password", "secret", "access", "bearer", "ghp_", "github_pat_", "sk-", "akia", "ſ"} {
		if !strings.Contains(lower, prefix) {
			continue
		}
		if secret.MatchString(text) {
			return errors.New("possible credential detected, remove private values before reviewing")
		}
		break
	}
	return nil
}

// Read refuses links even within the root. OpenRoot also prevents escaping a
// root by swapping ancestors between inspection and open.
func Read(root, name string) (string, string, error) {
	if !SafePath(name) && !ProgramDefinition(name) {
		return "", "", errors.New("unsafe relative path")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", "", errors.New("repository source is unavailable")
	}
	defer dir.Close()
	var info fs.FileInfo
	for i := range name + "/" {
		if i < len(name) && name[i] != '/' {
			continue
		}
		info, err = dir.Lstat(name[:i])
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", fs.ErrNotExist
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", "", errors.New("inaccessible or symbolic path")
		}
	}
	if !info.Mode().IsRegular() {
		return "", "", errors.New("expected a regular file")
	}
	if info.Size() > MaxFile {
		return "", "", errors.New("file exceeds 2 MiB")
	}
	f, err := dir.Open(name)
	if err != nil {
		return "", "", errors.New("cannot open repository source")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return "", "", errors.New("cannot read repository source")
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(info, after) || info.Mode() != after.Mode() || info.ModTime() != after.ModTime() || int64(len(data)) != info.Size() {
		return "", "", errors.New("file changed during read")
	}
	text := string(data)
	if err := CheckText(text); err != nil {
		return "", "", err
	}
	return text, fmt.Sprintf("%04o", info.Mode().Perm()), nil
}
