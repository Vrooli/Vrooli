package bundle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/platform-go/managedservice"
	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

// stageCarriedPrograms builds the programs an app installs on other computers,
// for every kind of computer they run on, and not only for the platforms being
// packaged. An installed app has no source to build them from later, so one
// that can't be built here stops the packaging.
func (p *DefaultPackager) stageCarriedPrograms(m *bundlemanifest.Manifest, appAbs, bundleDir, peerSourceRoot string) ([]string, error) {
	app := m.App.Scenario
	if app == "" {
		app = filepath.Base(appAbs)
	}
	var copied []string
	for _, row := range managedservice.All() {
		if row.Carried == "" {
			continue
		}
		prefix, compileRoot := "", appAbs
		if row.Scenario != app {
			if !slices.ContainsFunc(m.Services, func(s bundlemanifest.Service) bool { return strings.HasPrefix(s.ID, row.Scenario+"--") }) {
				continue
			}
			prefix, compileRoot = row.Scenario+"--", peerSourceRoot
		}
		i := slices.IndexFunc(m.Services, func(s bundlemanifest.Service) bool { return s.ID == prefix+row.Component })
		if i < 0 || !rebuildGoService(m.Services[i]) {
			return nil, fmt.Errorf("%s can't be packaged without its %s: there is no Go service %q to build it from", row.Scenario, row.Label, prefix+row.Component)
		}
		service := &m.Services[i]
		var carried []string
		for _, target := range row.Targets {
			at := row.CarriedAt(target)
			built, err := p.serviceCompiler.Compile(bundlemanifest.Service{ID: row.ID, Build: &bundlemanifest.BuildConfig{
				Type: "go", SourceDir: service.Build.SourceDir, EntryPoint: row.Package, OutputPattern: path.Join("bin", at),
				Args: append([]string(nil), service.Build.Args...), Env: service.Build.Env,
			}}, strings.ReplaceAll(target, "/", "-"), compileRoot)
			if err == nil {
				err = isProgram(built)
			}
			if err != nil {
				return nil, fmt.Errorf("%s can't be packaged without its %s for %s: %w", row.Scenario, row.Label, target, err)
			}
			if prefix != "" {
				at = path.Join("peers", row.Scenario, at)
			}
			staged := filepath.Join(bundleDir, filepath.FromSlash(at))
			if err := p.fileOps.CopyFile(built, staged); err != nil {
				return nil, fmt.Errorf("stage %s for %s: %w", row.Label, target, err)
			}
			carried, copied = append(carried, at), append(copied, staged)
		}
		// A manifest that was packaged before already names them. These are new.
		service.Assets = slices.DeleteFunc(service.Assets, func(a bundlemanifest.Asset) bool { return slices.Contains(carried, a.Path) })
		if err := declareCarried(filepath.Join(bundleDir, "bundle.json"), service.ID, carried); err != nil {
			return nil, err
		}
	}
	return copied, nil
}

func isProgram(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("the build made no program")
	}
	return nil
}

// declareCarried names the programs in the staged manifest, so that the
// installed app refuses to start without them and a component taken from this
// bundle takes them along. Everything else in the file stays as it was.
func declareCarried(manifestPath, serviceID string, carried []string) error {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return fmt.Errorf("read staged manifest: %w", err)
	}
	services, _ := doc["services"].([]any)
	for _, entry := range services {
		service, _ := entry.(map[string]any)
		if service["id"] != serviceID {
			continue
		}
		have, _ := service["assets"].([]any)
		have = slices.DeleteFunc(have, func(a any) bool {
			asset, _ := a.(map[string]any)
			at, _ := asset["path"].(string)
			return slices.Contains(carried, at)
		})
		for _, at := range carried {
			// Signing the app afterwards changes these bytes, so only their
			// presence can be promised here.
			have = append(have, map[string]any{"path": at, "sha256": ""})
		}
		service["assets"] = have
		if raw, err = json.MarshalIndent(doc, "", "  "); err != nil {
			return err
		}
		return os.WriteFile(manifestPath, append(raw, '\n'), 0o644)
	}
	return fmt.Errorf("the staged manifest has no service %q", serviceID)
}
