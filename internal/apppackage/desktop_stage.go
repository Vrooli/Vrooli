package apppackage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// CheckDesktopStage is the worker entry point. Its only inputs are a stage
// containing an unsigned package and, on Windows, a trusted local sandbox CLI.
// It needs no checkout, installation key, host service or catalog.
func CheckDesktopStage(ctx context.Context, stage, sandboxCLI string) (component.StartCheck, error) {
	var r StartRequest
	unlock, err := lockStages(ctx, []string{stage})
	if err != nil {
		return component.StartCheck{}, err
	}
	defer unlock()
	r.Stage, r.sandboxCLI = stage, sandboxCLI
	// Invalidate a previous pass before parsing anything from this attempt.
	if err := r.record(component.StartCheck{SchemaVersion: 2, Reason: "the package description has not been validated"}); err != nil {
		return component.StartCheck{}, err
	}
	if err := readStageJSON(filepath.Join(stage, EntryFile), &r.Entry); err != nil {
		return component.StartCheck{}, fmt.Errorf("read the app package description: %w", err)
	}
	if err := r.Entry.ValidateStagedApp(); err != nil {
		return component.StartCheck{}, err
	}
	if r.Entry.Desktop == nil || r.Entry.Startup != nil {
		return component.StartCheck{}, errors.New("an unsigned desktop stage without embedded startup evidence is required")
	}
	if runtime.GOOS != "windows" && sandboxCLI != "" {
		return component.StartCheck{}, errors.New("the Windows Sandbox CLI is only used on its native host")
	}
	r.App = scenario.Scenario{Slug: r.Entry.ID, Packaged: true}
	if err := json.Unmarshal(r.Entry.Manifest, &r.App.Manifest); err != nil {
		return component.StartCheck{}, errors.New("invalid staged service manifest")
	}
	return checkStart(ctx, r)
}

func readStageJSON(path string, into any) error {
	_, err := readStageDocument(path, into)
	return err
}

func readStageDocument(path string, into any) ([]byte, error) {
	const bound = 3 << 20
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > bound {
		return nil, errors.New("missing or oversized stage file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) {
		return nil, errors.New("stage file changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(file, bound+1))
	if err != nil || len(raw) > bound {
		return nil, errors.New("invalid stage file")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected exactly one supported JSON object")
	}
	return raw, nil
}
