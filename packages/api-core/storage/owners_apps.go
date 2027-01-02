package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

const appFolderRationale = "One release of an app a person added, or what the installer keeps beside it: the release before, a copy that was changed here, the data from before the last update. Only the app installer removes any of it."

// appFolders finds the apps that live outside the repository. A repository
// whose contract names no apps folder, or cannot be read, has none.
func appFolders(root string, seams PlatformSeams) ([]repocontract.AppLocation, error) {
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return nil, nil
	}
	home, err := hostHome(seams)
	if err != nil {
		return nil, fmt.Errorf("owner inventory: resolve home: %w", err)
	}
	names, err := contract.AppFolderNames(home)
	if err != nil {
		return nil, fmt.Errorf("owner inventory: list added apps: %w", err)
	}
	var found []repocontract.AppLocation
	for _, name := range names {
		location, err := contract.LocateApp(root, home, name)
		if err != nil || location.Origin == repocontract.AppBundled {
			continue
		}
		found = append(found, location)
	}
	return found, nil
}

// appFolderEntries declares the folders of one app outside the repository, so
// that each release and each copy is measured by itself. An app cannot declare
// these: it does not know what the installer keeps.
func appFolderEntries(app repocontract.AppLocation) ([]StorageEntry, error) {
	declare := func(name, path string) StorageEntry {
		return StorageEntry{Name: name, Rung: RungPinned, Path: PortablePath{Value: path}, Kind: "dir", Rationale: appFolderRationale, AgentRemoval: "deny"}
	}
	entries := []StorageEntry{declare("app", app.Path)}
	if app.Origin != repocontract.AppAdded {
		return entries, nil
	}
	folder := filepath.Dir(app.Path)
	items, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("owner inventory: read %s: %w", folder, err)
	}
	for _, item := range items {
		// A name that starts with a dot is being unpacked or thrown away.
		if item.IsDir() && item.Name() != app.Release && !strings.HasPrefix(item.Name(), ".") {
			entries = append(entries, declare("kept."+item.Name(), filepath.Join(folder, item.Name())))
		}
	}
	return entries, nil
}
