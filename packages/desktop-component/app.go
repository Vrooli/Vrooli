package desktopcomponent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/folders"
	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	appManifestFile  = ".vrooli/service.json"
	maxManifestBytes = 1 << 20
)

// VrooliPublisher publishes the apps that come with Vrooli's own files. A
// package that replaces one of them has to come from the same publisher.
const VrooliPublisher = "Vrooli"

// AppMarker is the content of repocontract.AppPackageMarker, inside every
// packaged app. It repeats the signed facts, so a tree says what it is without
// its entry, and it holds the fingerprint of every other file.
type AppMarker struct {
	SchemaVersion int           `json:"schema_version"`
	ID            string        `json:"id"`
	Version       string        `json:"version"`
	Publisher     string        `json:"publisher"`
	ReleasedAt    string        `json:"released_at"`
	OS            string        `json:"os"`
	Arch          string        `json:"arch"`
	ContentSHA256 string        `json:"content_sha256"`
	Desktop       DesktopLaunch `json:"desktop,omitzero"`
}

// Released returns the app's release time.
func (e Entry) Released() (time.Time, error) {
	released, err := time.Parse(time.RFC3339, e.ReleasedAt)
	if err != nil || released.IsZero() || released.Location() != time.UTC {
		return time.Time{}, fmt.Errorf("app release time must be RFC 3339 in UTC")
	}
	return released, nil
}

// Release names the folder of this release. Version numbers repeat between
// releases, so the name also carries the start of the package's fingerprint.
func (e Entry) Release() string {
	return e.Version + "-" + e.SHA256[:12]
}

func (e Entry) validateApp() error {
	if e.Startup != nil && !e.HasDesktopProof() {
		return fmt.Errorf("invalid isolated startup evidence")
	}
	if (e.ExpandedBytes == 0) != (e.Entries == 0) || e.ExpandedBytes < 0 || e.ExpandedBytes > MaxPackageBytes || e.Entries < 0 || e.Entries > MaxPackageEntries {
		return fmt.Errorf("invalid package footprint")
	}
	if int64(len(e.EmptyDirectories)) > e.Entries {
		return fmt.Errorf("invalid package directory count")
	}
	for i, name := range e.EmptyDirectories {
		if folders.CheckPath(e.OS, name) != nil || i > 0 && e.EmptyDirectories[i-1] >= name {
			return fmt.Errorf("invalid package directory list")
		}
	}
	if e.Desktop != nil {
		if e.ExpandedBytes == 0 {
			return fmt.Errorf("a desktop app needs a measured footprint")
		}
		if err := e.Desktop.Validate(e.OS); err != nil {
			return err
		}
	}
	if !repocontract.IsScenarioSlug(e.ID) || e.Owner != e.ID || e.Slice != "" || len(e.Provides) != 0 {
		return fmt.Errorf("invalid app identity")
	}
	if strings.TrimSpace(e.Publisher) == "" || strings.TrimSpace(e.Publisher) != e.Publisher || len(e.Publisher) > 100 {
		return fmt.Errorf("app requires a publisher")
	}
	if !repocontract.IsAppRelease(e.Release()) {
		return fmt.Errorf("invalid app version %q", e.Version)
	}
	if _, err := e.Released(); err != nil {
		return err
	}
	if e.StateClass != StateOwnStorage {
		return fmt.Errorf("an app keeps its data in its own storage, not in its package")
	}
	if len(e.Manifest) > maxManifestBytes {
		return fmt.Errorf("app manifest is too large")
	}
	var manifest struct {
		Service struct {
			Name string `json:"name"`
		} `json:"service"`
		Components map[string]json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(e.Manifest, &manifest); err != nil {
		return fmt.Errorf("invalid app manifest: %w", err)
	}
	if manifest.Service.Name != e.ID || len(manifest.Components) == 0 {
		return fmt.Errorf("app manifest does not describe %q", e.ID)
	}
	return nil
}

// Marker returns the marker that belongs in the app's tree.
func (e Entry) Marker(contentSHA256 string) AppMarker {
	m := AppMarker{SchemaVersion: 1, ID: e.ID, Version: e.Version, Publisher: e.Publisher, ReleasedAt: e.ReleasedAt, OS: e.OS, Arch: e.Arch, ContentSHA256: contentSHA256}
	if e.Desktop != nil {
		m.Desktop = *e.Desktop
	}
	return m
}

// VerifyAppTree checks that an unpacked tree is the app its entry describes.
// The tree's fingerprint has been checked by Unpack.
func (e Entry) VerifyAppTree(tree string) error {
	if e.Desktop != nil || len(e.EmptyDirectories) > 0 {
		if err := e.verifyDirectories(tree); err != nil {
			return err
		}
	}
	raw, err := readSmallFile(filepath.Join(tree, filepath.FromSlash(appManifestFile)))
	if err != nil {
		return fmt.Errorf("read packaged app manifest: %w", err)
	}
	if same, err := sameJSON(raw, e.Manifest); err != nil || !same {
		return fmt.Errorf("packaged app manifest differs from the signed entry")
	}
	raw, err = readSmallFile(filepath.Join(tree, filepath.FromSlash(repocontract.AppPackageMarker)))
	if err != nil {
		return fmt.Errorf("read app package marker: %w", err)
	}
	var marker AppMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return fmt.Errorf("read app package marker: %w", err)
	}
	if !digest.MatchString(marker.ContentSHA256) || marker != e.Marker(marker.ContentSHA256) {
		return fmt.Errorf("app package marker differs from the signed entry")
	}
	if e.Desktop != nil {
		return e.Desktop.checkFiles(tree, e.OS)
	}
	return nil
}

func readSmallFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxManifestBytes {
		return nil, fmt.Errorf("%s is not a small regular file", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func sameJSON(a, b []byte) (bool, error) {
	left, err := canonicalJSON(a)
	if err != nil {
		return false, err
	}
	right, err := canonicalJSON(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(left, right), nil
}

func canonicalJSON(raw []byte) ([]byte, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
