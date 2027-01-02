package apppackage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/nodejsruntime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// startLimit is generous: a package is often made on a busy computer.
var startLimit = 5 * time.Minute

const stopLimit = time.Minute

// StartRequest is what to try. All fields are required.
type StartRequest struct {
	// Root is the Vrooli folder whose shared files the app may use.
	Root string
	// Binary is the vrooli command that starts and stops the app.
	Binary string
	App    scenario.Scenario
	Stage  string
	Entry  component.Entry
	// The isolated Windows runner is an explicit dedicated worker. Normal
	// development builds never open an OS sandbox session automatically.
	sandboxCLI string
	evidence   *component.WindowsIsolation
}

// CheckStart starts the app from its package, in an empty home and beside a
// Vrooli that has no apps, and writes down in the stage whether it answered. An
// app that did not start is a result, not an error.
func CheckStart(ctx context.Context, r StartRequest) (component.StartCheck, error) {
	if r.Entry.Desktop != nil {
		unlock, err := lockStages(ctx, []string{r.Stage})
		if err != nil {
			return component.StartCheck{}, err
		}
		defer unlock()
	}
	return checkStart(ctx, r)
}

func checkStart(ctx context.Context, r StartRequest) (component.StartCheck, error) {
	result := component.StartCheck{SchemaVersion: 1, SHA256: r.Entry.SHA256}
	if r.Entry.Desktop != nil {
		result.SchemaVersion = 2
		result.OS, result.Arch, result.TreeSHA256 = r.Entry.OS, r.Entry.Arch, r.Entry.TreeSHA256
		if runtime.GOOS == result.OS && runtime.GOARCH == result.Arch {
			result.Isolation = component.DesktopIsolation(result.OS)
			if result.OS == "windows" {
				r.evidence = &result.Windows
			}
		}
	}
	result.Reason = "the startup check is incomplete"
	if err := r.record(result); err != nil {
		return result, err
	}
	result.Reason = ""
	err := r.tryStart(ctx)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if result.Started, result.CheckedAt = err == nil, time.Now().UTC().Truncate(time.Second); err != nil {
		result.Reason = err.Error()
	}
	return result, r.record(result)
}

func (r StartRequest) record(result component.StartCheck) error {
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(r.Stage, component.StartCheckFile)
	encoded = append(encoded, '\n')
	if result.SchemaVersion == 2 {
		// Serialized by lockStages. A release worker has no Vrooli home.
		_, err := storage.WriteReaderAtomic(path, bytes.NewReader(encoded), 0600)
		return err
	}
	return config.WriteOwnedFileDurable(path, encoded, 0600)
}

func (r StartRequest) tryStart(ctx context.Context) error {
	if needs := r.needs(); len(needs) > 0 {
		return fmt.Errorf("it needs %s beside it, which this check cannot give it yet", strings.Join(needs, " and "))
	}
	if r.Entry.OS != runtime.GOOS || r.Entry.Arch != runtime.GOARCH {
		return fmt.Errorf("this package needs a native startup check on %s/%s", r.Entry.OS, r.Entry.Arch)
	}
	home, err := os.MkdirTemp("", "vrooli-start-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	root, tree := filepath.Join(home, "vrooli"), filepath.Join(home, "app")
	if r.Entry.Desktop != nil {
		if runtime.GOOS == "windows" {
			home = filepath.Join(home, "input")
			if err := config.EnsurePrivateDirectory(home, config.PrivatePathPolicy{}); err != nil {
				return err
			}
			tree = filepath.Join(home, "app")
		}
		if r.Entry.Kind != component.KindApp || r.App.Slug != r.Entry.ID {
			return errors.New("the desktop package does not match the requested app")
		}
		if err := r.Entry.Unpack(ctx, filepath.Join(r.Stage, ArchiveFile), tree); err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			return r.tryWindowsDesktop(ctx, home)
		}
		return r.tryDesktop(ctx, home, tree)
	}
	if err := EmptyVrooli(r.Root, root); err != nil {
		return fmt.Errorf("make an empty Vrooli: %w", err)
	}
	if err := r.Entry.Unpack(ctx, filepath.Join(r.Stage, ArchiveFile), tree); err != nil {
		return err
	}
	node, err := r.lendNode(ctx, home)
	if err != nil {
		return fmt.Errorf("get the Node that it runs with: %w", err)
	}
	return r.closedOff(ctx, trial{home: home, root: root, tree: tree, node: node})
}

// lendNode puts the Node that a package gets on a person's computer in the empty
// home, and returns where it really is. Fetching it anew for every check would
// take too long.
func (r StartRequest) lendNode(ctx context.Context, home string) (string, error) {
	app := r.App
	app.Packaged = true
	version, err := lifecycle.NodeVersion(app)
	if err != nil || version == "" {
		return "", err
	}
	own, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return nodejsruntime.RuntimeManager{Home: own}.Lend(ctx, version, home)
}

// needs names the parts without which the app does not start.
func (r StartRequest) needs() []string {
	return r.App.Manifest.Dependencies.RequiredCompanions()
}

// running asks the empty home itself whether the app runs there. A command that
// ended well is not proof enough to offer an app to people.
func (r StartRequest) running(ctx context.Context, home, said string) error {
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		return err
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Scenario: r.App.Slug, Variant: scenarioruntime.DefaultVariant, Statuses: []string{scenarioruntime.StatusRunning}})
	if err != nil {
		return err
	}
	if len(instances) == 0 {
		return fmt.Errorf("start: %s", said)
	}
	return nil
}

// PrivateEnv is for a command that may not reach what this computer's own Vrooli
// runs or keeps, only what is in home and root.
func PrivateEnv(home, root string) ([]string, error) {
	return privateEnv(home, root, root)
}

// A trial sees its own home and root. Read the contract from the corresponding
// folder on the builder, before the trial's mount namespace exists.
func privateEnv(home, root, source string) ([]string, error) {
	contract, err := repocontract.LoadDefault(source)
	if err != nil {
		return nil, err
	}
	vrooli, err := contract.RuntimeHome(home)
	if err != nil {
		return nil, err
	}
	artifacts, err := contract.RuntimeHomeEntry(home, repocontract.HomeKeyArtifacts)
	if err != nil {
		return nil, err
	}
	return []string{
		"HOME=" + home, "USERPROFILE=" + home, "VROOLI_HOME=" + vrooli, "VROOLI_ROOT=" + root,
		"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "LANG=C.UTF-8",
		// These two are found without the home where nothing names them: the
		// databases of the engines, and the keys of the desktop session.
		"VROOLI_RESOURCE_STORAGE_ROOT=" + filepath.Join(home, "resources"), "VROOLI_RESOURCE_ARTIFACT_DIR=" + artifacts.AbsPath,
		"VROOLI_CREDENTIAL_BACKEND=encrypted-file",
		// Nobody answers there. Without a port, the usual one counts.
		"VROOLI_RUNTIME_SUPERVISOR=off", "VROOLI_API_BASE_URL=http://127.0.0.1:9", "VROOLI_API_PORT=9", "VROOLI_AUTH_SOCKET=" + filepath.Join(home, "auth.sock"),
		// Should Go run, then by this computer's cache rules, leaving files that
		// can be cleaned up, and without a look at the folders above this home.
		"GOENV=" + goEnvFile(), "GOFLAGS=-modcacherw -buildvcs=false",
	}, nil
}

func goEnvFile() string {
	if file := os.Getenv("GOENV"); file != "" {
		return file
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "off"
	}
	return filepath.Join(dir, "go", "env")
}

// EmptyVrooli makes a Vrooli folder at target with the shared files of root and
// without any app or resource, so that nothing started from it can reach what
// already runs on this computer.
func EmptyVrooli(root, target string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, dir := range []string{"scenarios", "resources", "install", ".vrooli"} {
		if err := os.MkdirAll(filepath.Join(target, dir), 0o755); err != nil {
			return err
		}
	}
	for _, entry := range entries {
		switch name := entry.Name(); name {
		case "scenarios", "resources", "install", ".vrooli", ".git":
		default:
			if err := os.Symlink(filepath.Join(root, name), filepath.Join(target, name)); err != nil {
				return err
			}
		}
	}
	key := filepath.Join("install", "vrooli-release.pub")
	if err := copyFile(filepath.Join(root, key), filepath.Join(target, key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	files, err := filepath.Glob(filepath.Join(root, ".vrooli", "*.json"))
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := copyFile(file, filepath.Join(target, ".vrooli", filepath.Base(file))); err != nil {
			return err
		}
	}
	return os.Symlink(filepath.Join(root, ".vrooli", "schemas"), filepath.Join(target, ".vrooli", "schemas"))
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}
