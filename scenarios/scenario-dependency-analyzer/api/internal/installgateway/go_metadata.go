package installgateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"go/version"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/gomodreconcile"
	"golang.org/x/mod/modfile"
)

const metadataGoFileLimit = 1 << 20

// GoMetadataStage publishes one bounded manifest. It never starts a Go tool
// process, rewrites a lockfile, or uses the shared Go caches.
type GoMetadataStage struct {
	before, after, sum []byte
	source             [32]byte
	owner              string
}

// ErrGoMetadataCleanup identifies an unpublished temporary file whose cleanup
// could not be verified. The reservation must stay with the capacity owner.
var ErrGoMetadataCleanup = errors.New("Go metadata temporary file cleanup unverified")

func stageGoMetadata(ctx context.Context, r Resolution) (*GoMetadataStage, error) {
	if r.ExternalWorkspace || r.ManifestPath != filepath.Join(r.SurfaceRoot, "go.mod") || requestedSpec(r) != "v0.0.0" {
		return nil, fmt.Errorf("Go lock-only requires a repository surface and explicit local version v0.0.0")
	}
	proof, ok := ProveFirstParty(r.RepositoryRoot, r.SurfaceRoot, "go", r.PackageName, "v0.0.0")
	if !ok {
		return nil, fmt.Errorf("Go lock-only requires a proved repository package")
	}
	owner := filepath.Join(r.RepositoryRoot, proof.Path)
	source, language, err := goMetadataSource(owner, r.PackageName)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(r.SurfaceRoot, "vendor")); !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("Go lock-only requires a surface without vendor contents")
	}
	before, err := readRegularBounded(r.ManifestPath, metadataGoFileLimit)
	if err != nil {
		return nil, err
	}
	sum, err := readOptionalBounded(filepath.Join(r.SurfaceRoot, "go.sum"), metadataGoFileLimit)
	if err != nil {
		return nil, err
	}
	parsed, err := modfile.Parse(r.ManifestPath, before, nil)
	if err != nil {
		return nil, err
	}
	if parsed.Go == nil || version.Compare("go"+parsed.Go.Version, language) < 0 {
		return nil, fmt.Errorf("Go lock-only cannot change the consumer language version")
	}
	for _, item := range parsed.Exclude {
		if item.Mod.Path == r.PackageName {
			return nil, fmt.Errorf("Go lock-only cannot change an excluded requirement")
		}
	}
	for _, item := range parsed.Replace {
		if item.Old.Path == r.PackageName {
			return nil, fmt.Errorf("Go lock-only cannot overwrite an existing replacement")
		}
	}
	topo, err := gomodreconcile.LoadTopology(r.RepositoryRoot)
	if err != nil {
		return nil, err
	}
	plan, err := gomodreconcile.Plan(ctx, r.ManifestPath, topo)
	if err != nil {
		return nil, err
	}
	if len(plan) != 1 || plan[0].Module != r.PackageName || !plan[0].AddRequire {
		return nil, fmt.Errorf("Go lock-only requires exactly the requested missing direct import and local replacement")
	}
	if err := parsed.AddRequire(r.PackageName, "v0.0.0"); err != nil {
		return nil, err
	}
	if err := parsed.AddReplace(r.PackageName, "", plan[0].RelPath, ""); err != nil {
		return nil, err
	}
	parsed.SortBlocks()
	after, err := parsed.Format()
	if err != nil {
		return nil, err
	}
	if len(after) > metadataGoFileLimit {
		return nil, fmt.Errorf("Go lock-only output exceeds manifest limit")
	}
	return &GoMetadataStage{before: before, after: after, sum: sum, source: source, owner: owner}, nil
}

// The zero-fetch lane accepts a complete module-root leaf, including imports
// from platform-tagged and test files. Independently resolving modules with
// their own dependency graph remains the Go package manager's job.
func goMetadataSource(dir, name string) ([32]byte, string, error) {
	digest := sha256.New()
	manifest, err := readRegularBounded(filepath.Join(dir, "go.mod"), metadataGoFileLimit)
	if err != nil {
		return [32]byte{}, "", err
	}
	parsed, err := modfile.Parse("go.mod", manifest, nil)
	if err != nil {
		return [32]byte{}, "", err
	}
	if parsed.Module == nil || parsed.Module.Mod.Path != name || parsed.Go == nil || len(parsed.Require)+len(parsed.Replace)+len(parsed.Tool)+len(parsed.Exclude) != 0 {
		return [32]byte{}, "", fmt.Errorf("Go lock-only requires an exact, dependency-free module root")
	}
	digest.Write(manifest)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return [32]byte{}, "", err
	}
	if len(entries) > 128 {
		return [32]byte{}, "", fmt.Errorf("Go lock-only source exceeds entry limit")
	}
	found := false
	for _, entry := range entries {
		base := entry.Name()
		if !strings.HasSuffix(base, ".go") {
			continue
		}
		data, err := readRegularBounded(filepath.Join(dir, base), metadataGoFileLimit)
		if err != nil {
			return [32]byte{}, "", err
		}
		file, err := parser.ParseFile(token.NewFileSet(), base, data, parser.ImportsOnly)
		if err != nil {
			return [32]byte{}, "", err
		}
		if file.Name.Name == "main" {
			return [32]byte{}, "", fmt.Errorf("Go lock-only requires an importable package")
		}
		if !strings.HasSuffix(base, "_test.go") {
			found = true
		}
		for _, imported := range file.Imports {
			name, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				return [32]byte{}, "", err
			}
			first, _, _ := strings.Cut(name, "/")
			if strings.Contains(first, ".") || !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name || strings.HasPrefix(name, "vendor/") {
				return [32]byte{}, "", fmt.Errorf("Go lock-only cannot prove standard import %q", name)
			}
			if info, err := os.Stat(filepath.Join(runtime.GOROOT(), "src", name)); err != nil || !info.IsDir() {
				return [32]byte{}, "", fmt.Errorf("Go lock-only cannot prove standard import %q", name)
			}
		}
		fmt.Fprintf(digest, "\x00%s\x00", base)
		digest.Write(data)
	}
	if !found {
		return [32]byte{}, "", fmt.Errorf("Go lock-only found no importable module-root source")
	}
	return [32]byte(digest.Sum(nil)), "go" + parsed.Go.Version, nil
}

func (s *GoMetadataStage) publish(ctx context.Context, r Resolution, rename func(string, string) error) (output string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	current, err := stageGoMetadata(ctx, r)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(s.before, current.before) || !bytes.Equal(s.sum, current.sum) || !bytes.Equal(s.after, current.after) || s.owner != current.owner || s.source != current.source {
		return "", gomodreconcile.ErrConcurrentEdit
	}
	info, err := os.Stat(r.ManifestPath)
	if err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(r.SurfaceRoot, ".sda-go-mod-")
	if err != nil {
		return "", err
	}
	defer func() {
		if removeErr := os.Remove(temp.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, ErrGoMetadataCleanup, removeErr)
		}
	}()
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		return "", errors.Join(err, temp.Close())
	}
	_, err = temp.Write(s.after)
	if err := errors.Join(err, temp.Close()); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	check, err := readRegularBounded(r.ManifestPath, metadataGoFileLimit)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(check, s.before) {
		return "", gomodreconcile.ErrConcurrentEdit
	}
	if err := rename(temp.Name(), r.ManifestPath); err != nil {
		return "", err
	}
	return "Published one locally replaced Go requirement; go.sum unchanged", nil
}
