package repocontract

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// An app on this computer has one of three origins. The origin decides who may
// replace it and what may be said about it.
type AppOrigin string

const (
	// AppBundled came with Vrooli's own files, in the repository's scenario folder.
	AppBundled AppOrigin = "bundled"
	// AppAdded is a signed package placed under the apps folder.
	AppAdded AppOrigin = "added"
	// AppOwn is a folder a person made in the apps folder. Nobody checked it.
	AppOwn AppOrigin = "own"
)

const (
	// AppPointerFile names the current release of an added app. Replacing this
	// one small file is the whole switch from one release to another.
	AppPointerFile = "current.json"
	// AppPackageMarker is inside every packaged tree. It says that the tree
	// carries its builds, so it is started as it is and never built here.
	AppPackageMarker = ".vrooli/app-package.json"

	appServiceFile      = ".vrooli/service.json"
	appPointerMaxBytes  = 64 << 10
	appPointerSchemaNow = 1
)

// AppPointer is the content of AppPointerFile.
type AppPointer struct {
	SchemaVersion int    `json:"schema_version"`
	App           string `json:"app"`
	// Current is the folder name of the release that runs.
	Current string `json:"current"`
	// Previous is kept to go back to. Empty when there is none.
	Previous string `json:"previous,omitempty"`
}

// Validate checks that a pointer belongs to app and stays inside its folder.
func (p AppPointer) Validate(app string) error {
	if p.SchemaVersion != appPointerSchemaNow {
		return fmt.Errorf("app pointer has schema version %d, want %d", p.SchemaVersion, appPointerSchemaNow)
	}
	if p.App != app {
		return fmt.Errorf("app pointer names %q, want %q", p.App, app)
	}
	if !IsAppRelease(p.Current) {
		return fmt.Errorf("app pointer has an invalid current release")
	}
	if p.Previous != "" && (!IsAppRelease(p.Previous) || p.Previous == p.Current) {
		return fmt.Errorf("app pointer has an invalid previous release")
	}
	return nil
}

// NewAppPointer returns a pointer in the current format.
func NewAppPointer(app, current, previous string) AppPointer {
	return AppPointer{SchemaVersion: appPointerSchemaNow, App: app, Current: current, Previous: previous}
}

// IsAppRelease reports whether value can be the folder name of one release.
func IsAppRelease(value string) bool {
	if value == "" || len(value) > 128 || value[0] == '.' || value[0] == '-' {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && !strings.ContainsRune(".-_+", char) {
			return false
		}
	}
	return true
}

// AppLocation is where one app runs from.
type AppLocation struct {
	ID     string
	Path   string
	Origin AppOrigin
	// Release is the release folder's name. Empty unless Origin is AppAdded.
	Release string
	// Shadowed is the bundled copy that an added one stands in front of.
	Shadowed string
}

// ServicePath is the app's own manifest.
func (l AppLocation) ServicePath() string {
	return filepath.Join(l.Path, filepath.FromSlash(appServiceFile))
}

// AppsRoot returns the folder for added and own apps, as the repository's
// contract declares it.
func (c *Contract) AppsRoot(home string) (string, error) {
	entry, err := c.RuntimeHomeEntry(home, HomeKeyApps)
	if err != nil {
		return "", err
	}
	return entry.AbsPath, nil
}

// LocateApp finds the copy of an app that runs on this computer.
//
// This is the only precedence rule: an added package wins, because a person
// asked for it; then the copy that came with Vrooli; then a person's own folder.
// An own folder never stands in front of an app that came with Vrooli, so a
// stray folder cannot take the place of one.
//
// ScenarioRoot answers a different question: where an app's source is in the
// repository. Tools that read or change source use that. Whatever starts, lists
// or calls apps uses this.
func (c *Contract) LocateApp(repoRoot, home, id string) (AppLocation, error) {
	bundled, err := c.ScenarioRoot(repoRoot, id)
	if err != nil {
		return AppLocation{}, err
	}
	id = filepath.Base(bundled)
	hasBundled := hasAppManifest(bundled)
	appDir := ""
	if IsScenarioSlug(id) && strings.TrimSpace(home) != "" {
		if root, rootErr := c.AppsRoot(home); rootErr == nil {
			appDir = filepath.Join(root, id)
		}
	}
	if appDir != "" {
		pointer, pointerErr := ReadAppPointer(appDir, id)
		switch {
		case pointerErr == nil:
			path := filepath.Join(appDir, pointer.Current)
			if hasAppManifest(path) {
				location := AppLocation{ID: id, Path: path, Origin: AppAdded, Release: pointer.Current}
				if hasBundled {
					location.Shadowed = bundled
				}
				return location, nil
			}
			pointerErr = fmt.Errorf("release %q has no %s", pointer.Current, appServiceFile)
			fallthrough
		case !errors.Is(pointerErr, fs.ErrNotExist):
			// A damaged pointer costs this app its added copy, not its place.
			if !hasBundled {
				return AppLocation{}, &Error{Kind: ErrInvalidInput, Message: "added app cannot be read", Details: appDir, Err: pointerErr}
			}
		}
	}
	if hasBundled {
		return AppLocation{ID: id, Path: bundled, Origin: AppBundled}, nil
	}
	if appDir != "" && hasAppManifest(appDir) {
		return AppLocation{ID: id, Path: appDir, Origin: AppOwn}, nil
	}
	return AppLocation{}, &Error{Kind: ErrNotFound, Message: "app not found", Details: id, Err: fs.ErrNotExist}
}

// LocateApp loads the repository's contract and applies Contract.LocateApp.
func LocateApp(repoRoot, home, id string) (AppLocation, error) {
	contract, err := LoadDefault(repoRoot)
	if err != nil {
		return AppLocation{}, err
	}
	return contract.LocateApp(repoRoot, home, id)
}

// AppFolderNames lists the ids that have a folder of their own in the apps
// folder, added or own. A missing apps folder is an empty list.
func (c *Contract) AppFolderNames(home string) ([]string, error) {
	if strings.TrimSpace(home) == "" {
		return nil, nil
	}
	root, err := c.AppsRoot(home)
	if err != nil {
		return nil, nil // This Vrooli has no apps folder.
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		if !entry.IsDir() || !IsScenarioSlug(entry.Name()) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, AppPointerFile)); err == nil || hasAppManifest(dir) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// ReadAppPointer reads and checks the pointer of the app in appDir.
func ReadAppPointer(appDir, app string) (AppPointer, error) {
	path := filepath.Join(appDir, AppPointerFile)
	info, err := os.Lstat(path)
	if err != nil {
		return AppPointer{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > appPointerMaxBytes {
		return AppPointer{}, fmt.Errorf("app pointer %s is not a small regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return AppPointer{}, err
	}
	var pointer AppPointer
	if err := json.Unmarshal(data, &pointer); err != nil {
		return AppPointer{}, fmt.Errorf("read app pointer %s: %w", path, err)
	}
	return pointer, pointer.Validate(app)
}

// IsAppPackage reports whether the tree at path carries its own builds.
func IsAppPackage(path string) bool {
	return isRegularFile(filepath.Join(path, filepath.FromSlash(AppPackageMarker)))
}

func hasAppManifest(path string) bool {
	return isRegularFile(filepath.Join(path, filepath.FromSlash(appServiceFile)))
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
