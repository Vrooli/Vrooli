package applist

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
	"slices"

	repocontract "github.com/vrooli/repo-contract-go"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/proto"
)

// DesktopLayoutSHA256 is linked into the app and the supervisor by the
// packager. Never take the expected digest or trust key from a user's profile.
var DesktopLayoutSHA256 string

const (
	desktopLayoutFile = "desktop.v1.json"
	desktopListFile   = "app-list.pb"
	maxLayoutBytes    = 256 << 10
	maxAnchorBytes    = 16 << 10
	maxEntryBytes     = 3 << 20
	maxSignedBytes    = offers.MaxListBytes + 64<<10
)

// This small build-time projection is the desktop contract. The complete repo
// contract, a command on PATH and a source root are all unnecessary at runtime.
type DesktopLayout struct {
	Version   int             `json:"version"`
	OS        string          `json:"os"`
	Arch      string          `json:"arch"`
	Scenarios string          `json:"scenario_dir"`
	Resources string          `json:"resource_dir"`
	Runtime   json.RawMessage `json:"runtime"`
	Anchor    string          `json:"release_key_sha256"`
	List      string          `json:"signed_list_sha256,omitempty"`
	// The hash of each package maps to its exact signed description and
	// evidence. Packages without native evidence are for private inspection.
	Packages       map[string]StagedPackage `json:"packages,omitempty"`
	LiveReadScopes map[string]string        `json:"live_read_scopes,omitempty"`
	Private        bool                     `json:"private_test,omitempty"`
}

// StagedPackage pins the signed description and optional startup evidence.
type StagedPackage struct {
	Entry   string `json:"entry_sha256"`
	Started string `json:"started_sha256,omitempty"`
}

// DesktopCatalog is the result of checking a catalog against its build pin.
type DesktopCatalog struct {
	Contract       *repocontract.Contract
	PublicKey      []byte
	OS, Arch       string
	List           *listv1.AppList
	Private        bool
	root           string
	signed         []byte
	packages       map[string]StagedPackage
	liveReadScopes map[string]string
}

// OpenDesktop accepts only the layout and target embedded in this binary.
// It pins the verified runtime-home layout before looking at account state.
// It never searches for a repository or consults an environment override.
func OpenDesktop(root string) (*DesktopCatalog, error) {
	c, err := readDesktop(root, DesktopLayoutSHA256, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	snapshot, err := c.Contract.RuntimeHomeSnapshot()
	if err != nil {
		return nil, err
	}
	if err := repocontract.PinRuntimeHomeSnapshot(snapshot); err != nil {
		return nil, err
	}
	return c, nil
}

func readDesktop(root, pin, system, arch string) (*DesktopCatalog, error) {
	if root == "" || !filepath.IsAbs(root) {
		return nil, errors.New("an absolute desktop catalog location is required")
	}
	raw, err := readPinned(root, desktopLayoutFile, pin, maxLayoutBytes)
	if err != nil {
		return nil, fmt.Errorf("desktop catalog layout: %w", err)
	}
	var layout DesktopLayout
	if err := json.Unmarshal(raw, &layout); err != nil || layout.Version != 1 {
		return nil, errors.New("desktop catalog version or encoding is invalid")
	}
	canonical, err := json.Marshal(layout)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, errors.New("unexpected fields or encoding in desktop catalog")
	}
	if layout.OS != system || layout.Arch != arch || !offers.KnownSystem(system, arch) {
		return nil, errors.New("desktop catalog is for a different operating system or processor")
	}
	contract, err := repocontract.AppCatalogContract(layout.Runtime, layout.Scenarios, layout.Resources)
	if err != nil {
		return nil, fmt.Errorf("desktop catalog paths: %w", err)
	}
	key, err := readPinned(root, trustAnchor, layout.Anchor, maxAnchorBytes)
	if err != nil {
		return nil, fmt.Errorf("desktop release key: %w", err)
	}
	if _, err := resourcedeployment.ParseReleasePublicKey(key); err != nil {
		return nil, err
	}
	if err := validateLiveReadScopes(layout.LiveReadScopes); err != nil {
		return nil, err
	}
	c := &DesktopCatalog{Contract: contract, PublicKey: key, OS: system, Arch: arch, root: root, packages: layout.Packages, liveReadScopes: layout.LiveReadScopes, Private: layout.Private}
	if layout.List != "" {
		c.signed, err = readPinned(root, desktopListFile, layout.List, maxSignedBytes)
		if err != nil {
			return nil, fmt.Errorf("included app list: %w", err)
		}
		c.List, err = decodeSigned(c.signed, key)
		if err != nil {
			return nil, fmt.Errorf("included app list: %w", err)
		}
	}
	// Only a digest from the verified, matching list may be used as a path.
	matched := 0
	for _, app := range c.List.GetApps() {
		for _, p := range app.GetPackages() {
			if p.Os != system || p.Arch != arch || !c.Included(p.Sha256) {
				continue
			}
			signed, err := c.Entry(p.Sha256)
			if err != nil {
				return nil, err
			}
			if err := offers.MatchesEntry(app, p, signed.Entry); err != nil {
				return nil, err
			}
			if !c.Private && !c.Qualified(p.Sha256) {
				return nil, fmt.Errorf("no verified start for %q", app.Id)
			}
			matched++
		}
	}
	if matched != len(c.packages) {
		return nil, errors.New("desktop packages do not match the signed list for this system")
	}
	return c, nil
}

func decodeSigned(raw, key []byte) (*listv1.AppList, error) {
	signed := &listv1.SignedAppList{}
	if err := proto.Unmarshal(raw, signed); err != nil {
		return nil, err
	}
	return offers.Verify(signed, key)
}

// Files lists the verified supplemental catalog inputs using slash paths
// relative to the catalog root. Staging must not copy unlisted siblings.
func (c *DesktopCatalog) Files() []string {
	if c == nil {
		return nil
	}
	files := []string{desktopLayoutFile, filepath.ToSlash(trustAnchor)}
	if len(c.signed) > 0 {
		files = append(files, desktopListFile)
	}
	for digest, entry := range c.packages {
		base := "packages/" + digest
		files = append(files, base+".entry.json", base+".tar.gz")
		if entry.Started != "" {
			files = append(files, base+"/"+component.StartCheckFile)
		}
	}
	slices.Sort(files)
	return files
}

// Included reports whether the installer carries exactly this package.
func (c *DesktopCatalog) Included(digest string) bool {
	if c == nil || len(digest) != 64 {
		return false
	}
	_, ok := c.packages[digest]
	return ok
}

// Qualified distinguishes an inspected archive from a package that started.
func (c *DesktopCatalog) Qualified(digest string) bool {
	return c.Included(digest) && c.packages[digest].Started != ""
}

// LiveReadScope returns the pinned read scope for an app's scenario slug.
func (c *DesktopCatalog) LiveReadScope(app string) (string, bool) {
	if c == nil {
		return "", false
	}
	scope, ok := c.liveReadScopes[app]
	if !ok || scope == "" {
		return "", false
	}
	return scope, true
}

func validateLiveReadScopes(scopes map[string]string) error {
	for slug, scope := range scopes {
		if !repocontract.IsScenarioSlug(slug) || scope != slug+":read" {
			return fmt.Errorf("desktop catalog live read scope for %q is not a canonical non-wildcard slug:read", slug)
		}
	}
	return nil
}

// Entry checks the description, package bounds and evidence. The archive is
// verified in full by Entry.Unpack at assembly and again before installation.
func (c *DesktopCatalog) Entry(digest string) (component.SignedEntry, error) {
	var signed component.SignedEntry
	if !c.Included(digest) {
		return signed, errors.New("that package is not included")
	}
	base := filepath.Join("packages", digest)
	p := c.packages[digest]
	entry, err := readPinned(c.root, base+".entry.json", p.Entry, maxEntryBytes)
	if err != nil {
		return signed, err
	}
	if err := json.Unmarshal(entry, &signed); err != nil {
		return signed, err
	}
	if err := signed.Verify(string(c.PublicKey)); err != nil {
		return component.SignedEntry{}, err
	}
	e := signed.Entry
	if e.Kind != component.KindApp || e.Desktop == nil || e.SHA256 != digest || e.OS != c.OS || e.Arch != c.Arch {
		return component.SignedEntry{}, errors.New("signed package is for a different target or release")
	}
	info, err := os.Lstat(filepath.Join(c.root, base+".tar.gz"))
	if err != nil || !info.Mode().IsRegular() || info.Size() != e.Size {
		return component.SignedEntry{}, fmt.Errorf("the included package of %q is missing or has the wrong size", e.ID)
	}
	if p.Started != "" {
		path := filepath.Join(base, component.StartCheckFile)
		if _, err := readPinned(c.root, path, p.Started, 64<<10); err != nil {
			return component.SignedEntry{}, err
		}
		if err := component.RequireStarted(filepath.Join(c.root, base), e); err != nil {
			return component.SignedEntry{}, err
		}
	}
	return signed, nil
}

func readPinned(root, path, digest string, limit int64) ([]byte, error) {
	if len(digest) != 64 {
		return nil, fmt.Errorf("no build fingerprint for %s", path)
	}
	raw, err := readBounded(filepath.Join(root, filepath.FromSlash(path)), limit)
	if err != nil {
		return nil, err
	}
	if fingerprint(raw) != digest {
		return nil, fmt.Errorf("%s differs from this build", path)
	}
	return raw, nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return nil, fmt.Errorf("%s is not a bounded regular file", filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, fmt.Errorf("cannot read all of %s", filepath.Base(path))
	}
	return raw, nil
}

// CheckDesktop is the cross-target assembly check. Unlike OpenDesktop, it
// unpacks every archive into a fresh temporary directory. It never executes it.
func CheckDesktop(ctx context.Context, root, expected, system, arch string) (*DesktopCatalog, error) {
	c, err := readDesktop(root, expected, system, arch)
	if err != nil {
		return nil, err
	}
	for digest := range c.packages {
		signed, err := c.Entry(digest)
		if err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp("", "desktop-package-")
		if err != nil {
			return nil, err
		}
		err = signed.Entry.Unpack(ctx, filepath.Join(root, "packages", digest+".tar.gz"), filepath.Join(dir, "app"))
		cleanup := os.RemoveAll(dir)
		if err != nil || cleanup != nil {
			return nil, errors.Join(err, cleanup)
		}
	}
	return c, nil
}
