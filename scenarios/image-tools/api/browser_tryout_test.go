//go:build image_tools_browser

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	sharedpolicy "github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/pyenv-go"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/catalogstate"
	"image-tools/internal/models"
	"image-tools/internal/pydeps"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
)

// seedTryout copies the installed LaMa export and its mandatory reviewers.
// The installer validates their contents and runs the ONNX load probe. It
// has no downloader, disk acquisition broker, or access to a live catalog.
func seedTryout(t *testing.T, ctx context.Context, root, namespace, weights string) error {
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 || !filepath.IsAbs(root) || !filepath.IsAbs(weights) {
		return errors.New("trial requires an empty test root and an absolute model source")
	}
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	paths, err := storage.ResolvePaths(namespace)
	if err != nil {
		return err
	}
	for _, dir := range []string{paths.CacheDir, paths.DataDir} {
		rel, err := filepath.Rel(root, dir)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return errors.New("trial storage escaped the test root")
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return err
	}
	runtime := pyenv.InterpreterPath(filepath.Join(paths.CacheDir, "pyenv"))
	if err := os.MkdirAll(filepath.Dir(runtime), 0o700); err != nil {
		return err
	}
	if err := os.Symlink(python, runtime); err != nil {
		return err
	}
	sidecar, err := filepath.Abs("internal/sidecar/py")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(paths.DataDir, "image-tools.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, models.Schema()); err != nil {
		return err
	}
	registry, err := models.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	broker, err := sharedcapacity.NewBroker(ctx, filepath.Join(root, "capacity.db"))
	if err != nil {
		return err
	}
	defer broker.Close()
	acquire := func(ctx context.Context, work sharedcapacity.Work) (*sharedcapacity.Scope, error) {
		lease, verdict, err := broker.Admit(ctx, work)
		if err != nil {
			return nil, err
		}
		if lease == nil {
			return nil, &sharedcapacity.UnavailableError{Verdict: verdict}
		}
		return sharedcapacity.Maintain(ctx, lease), nil
	}
	installer := models.Installer{
		Reg: registry, Root: paths.DataDir, State: models.NewInstallStore(db), Custom: models.NewCustomStore(db),
		Rights: models.AdaptRightsEvaluator(sharedpolicy.NewDefaultRightsEvaluator(os.Getenv)),
		Smoke:  &models.SmokeConfig{Python: runtime, PythonPath: sidecar, LockHash: pydeps.LockHash(), Acquire: acquire},
	}
	profiles, err := safety.EmbeddedReviewProfiles()
	if err != nil {
		return err
	}
	for _, check := range profiles[safety.ProfileLocal].ClassifierIDs() {
		model, ok := registry.ByID(check)
		if !ok {
			return fmt.Errorf("unknown review model %q", check)
		}
		for _, asset := range model.Source.Assets {
			if err := copyWeight(weights, installer.ModelDir(check), check, asset.Filename); err != nil {
				return err
			}
		}
		if _, err := installer.AdoptExisting(ctx, check); err != nil {
			return err
		}
	}
	const id = "big-lama-1024-export"
	m, ok := registry.ByID(id)
	if !ok || m.BuildProfile == nil {
		return errors.New("missing LaMa build profile")
	}
	profile := m.BuildProfile
	for _, name := range []string{profile.SourceAsset, profile.CheckpointAsset, profile.OutputFilename, "build-provenance.json"} {
		if err := copyWeight(weights, installer.ModelDir(id), id, name); err != nil {
			return err
		}
	}
	if _, err := installer.AdoptExisting(ctx, id); err != nil {
		return err
	}
	if ready, why := installer.RuntimeReadiness(ctx, id); ready || why != "smoke_pending" {
		return fmt.Errorf("expected verified export needing only a load check, got %s", why)
	}
	installer.Build = &models.BuildConfig{
		Python: runtime, PythonPath: sidecar,
		ReferenceONNX: filepath.Join(paths.DataDir, "models", "big-lama", "lama_fp32.onnx"),
		Operations:    models.NewPlatformBuildOperationOwner(),
		Capacity: func(context.Context) (models.BuildCapacityBroker, error) {
			return nil, errors.New("trial may only use a prebuilt export")
		},
	}
	if _, err := installer.Install(ctx, id, nil); err != nil {
		return err
	}
	if ready, why := installer.RuntimeReadiness(ctx, id); !ready {
		return fmt.Errorf("trial model %s unavailable: %s", id, why)
	}
	return models.NewStore(db).SetOverride(ctx, catalogstate.Override{ID: id, Enabled: true, SetBy: "browser-test", Reason: "isolated CPU trial"}, m.Enabled, time.Now())
}

func copyWeight(src, dest, id, name string) error {
	f, err := os.Open(filepath.Join(src, id, name))
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(dest, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	return errors.Join(err, out.Close())
}
