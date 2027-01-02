package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/platform-go/managedservice"
)

// Builder makes the watcher for another kind of computer. An installed app
// carries ready-made ones in Ready. A source checkout builds its own.
type Builder struct {
	// App is the folder an installed app runs in. The watchers it came with are
	// there, or under peers/ when it is part of another app.
	App string
	// Source is this module's folder, Cache is where builds are kept.
	Source, Cache string

	mu    sync.Mutex
	built map[string]Program
}

// Program builds once for each kind of computer in the life of this process.
func (b *Builder) Program(ctx context.Context, goos, goarch string) (Program, error) {
	target := goos + "/" + goarch
	if !b.Has(goos, goarch) {
		return Program{}, ErrNoProgram
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if done, ok := b.built[target]; ok {
		if _, err := os.Stat(done.Path); err == nil {
			return done, nil
		}
	}
	path := b.ready(target)
	if path == "" {
		path = filepath.Join(b.Cache, filepath.FromSlash(program().CarriedAt(target)))
		if err := b.build(ctx, goos, goarch, path); err != nil {
			return Program{}, err
		}
	}
	digest, err := fileSum(path)
	if err != nil {
		return Program{}, err
	}
	if b.built == nil {
		b.built = map[string]Program{}
	}
	b.built[target] = Program{Path: path, SHA256: digest}
	return b.built[target], nil
}

// Has is true when a ready one is here, or everything needed to build one.
func (b *Builder) Has(goos, goarch string) bool {
	target := goos + "/" + goarch
	if !slices.Contains(program().Targets, target) {
		return false
	}
	if b.ready(target) != "" {
		return true
	}
	if b.Source == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(b.Source, filepath.FromSlash(program().Package), "main.go")); err != nil {
		return false
	}
	_, err := exec.LookPath("go")
	return err == nil
}

func (b *Builder) ready(target string) string {
	if b.App == "" {
		return ""
	}
	row := program()
	at := filepath.FromSlash(row.CarriedAt(target))
	for _, path := range []string{filepath.Join(b.App, at), filepath.Join(b.App, "peers", row.Scenario, at)} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func program() managedservice.Service {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	return row
}

// build leaves out paths, version control and symbols, so the same source
// always gives the same bytes and a watcher is replaced only when it changed.
func (b *Builder) build(ctx context.Context, goos, goarch, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	next := path + ".new"
	defer os.Remove(next)
	command := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", next, program().Package) // #nosec G204 -- fixed arguments; the target is one the catalogue lists.
	command.Dir = b.Source
	command.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	if out, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Rename(next, path)
}

func fileSum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
