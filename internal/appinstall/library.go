package appinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/vrooli/api-core/retention"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/applist"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

// Runtime starts and stops apps. The control plane's lifecycle is the real one.
type Runtime interface {
	// Running reports whether the app runs, whichever copy.
	Running(ctx context.Context, app string) (bool, error)
	// Start runs the app from path and returns when it has answered its health
	// check. An empty path means the copy that is current. When it is sure that
	// the app took no request before it failed, the error is a SilentError.
	Start(ctx context.Context, app, path string) error
	Stop(ctx context.Context, app string) error
	// EnsureCommand puts the current copy's own terminal command in place.
	EnsureCommand(ctx context.Context, app string) error
	// RemoveCommand takes the command of an app that is gone away.
	RemoveCommand(ctx context.Context, command string) error
	// Missing names what an app with this manifest runs and this computer lacks.
	Missing(ctx context.Context, manifest []byte) ([]Need, error)
	// Provide fetches only approved downloads, before the old app stops.
	Provide(ctx context.Context, manifest []byte, downloads []Need) error
	// Refusal is why the app may not be started now, in one sentence, or empty.
	Refusal(ctx context.Context, app string) (string, error)
}

// Need is a program that an app runs, that does not come with it, and that this
// computer lacks.
type Need struct {
	Name string
	// For ends the sentence "Also gets <name>, which ...".
	For string
	// Bytes is the download, or zero when it is not known.
	Bytes uint64
	// Brought: Vrooli fetches it by itself. Otherwise a person installs it.
	Brought bool
	// Required: without it the app does not work at all.
	Required bool
}

// Options say where things are. Root and Home are required. Runtime is needed
// only for changes.
type Options struct {
	// Bundled accepts only a verified catalog pinned to the native binary.
	Bundled bool
	Root    string
	Home    string
	Runtime Runtime
	// The rest have the obvious defaults and are there for tests.
	Key      []byte
	Site     string
	HTTP     *http.Client
	OS, Arch string
	Now      func() time.Time
}

// Apps answers for one installation and does the work.
type Apps struct {
	bundled    bool
	catalog    *applist.DesktopCatalog
	root, home string
	appsRoot   string
	key        []byte
	contract   *repocontract.Contract
	site       *applist.Client
	http       *http.Client
	runtime    Runtime
	os, arch   string
	// free is how much room a disk has.
	free func(path string) (int64, error)
	// step is called around every change to the disk. Tests stop there.
	step func(string)
}

var (
	_ Reader   = (*Apps)(nil)
	_ Operator = (*Apps)(nil)
)

// DesktopPin is the package-layout identity the installed app was built
// against. It is empty in source builds.
func DesktopPin() string { return applist.DesktopLayoutSHA256 }

// DesktopFiles shares verified discovery paths with the package reader.
// A private fixture has no authority to refresh from the public site.
func DesktopFiles(root string) (contract *repocontract.Contract, canRefresh bool, err error) {
	catalog, err := applist.OpenDesktop(root)
	if err != nil {
		return nil, false, err
	}
	return catalog.Contract, !catalog.Private, nil
}

// Open prepares the answers. It changes nothing and asks nobody.
func Open(o Options) (*Apps, error) {
	var contract *repocontract.Contract
	var catalog *applist.DesktopCatalog
	var err error
	if o.Bundled {
		catalog, err = applist.OpenDesktop(o.Root)
		if err != nil {
			return nil, err
		}
		if o.OS != "" && o.OS != catalog.OS || o.Arch != "" && o.Arch != catalog.Arch {
			return nil, errors.New("an installed app cannot be planned for a different system")
		}
		contract = catalog.Contract
	} else if contract, err = repocontract.LoadDefault(o.Root); err != nil {
		return nil, err
	}
	appsRoot, err := contract.AppsRoot(o.Home)
	if err != nil {
		return nil, err
	}
	site, err := applist.Open(applist.Options{Desktop: catalog, Root: o.Root, Home: o.Home, Site: o.Site, Key: o.Key, HTTP: o.HTTP, Now: o.Now})
	if err != nil {
		return nil, err
	}
	a := &Apps{bundled: o.Bundled, catalog: catalog, root: o.Root, home: o.Home, appsRoot: appsRoot, key: site.Key(), contract: contract, site: site,
		http: o.HTTP, runtime: o.Runtime, os: o.OS, arch: o.Arch, free: retention.FreeSpace, step: func(string) {}}
	if a.http == nil {
		a.http = &http.Client{}
	}
	if a.os == "" {
		a.os = runtime.GOOS
	}
	if a.arch == "" {
		a.arch = runtime.GOARCH
	}
	return a, nil
}

// Library implements Reader.
func (a *Apps) Library(ctx context.Context) (Library, error) {
	kept, err := a.site.Kept()
	if err != nil {
		// A damaged or newer catalog cache cannot hide installed apps or block
		// an explicit signed source. Installed packages carry their own signed
		// entries, so keep listing them and report the list as refused.
		kept = applist.Status{RefusedReason: "This version cannot read your saved app list. Check access or update Vrooli. You can still open installed apps."}
	}
	ids, err := a.ids(kept.List)
	if err != nil {
		return Library{}, err
	}
	library := Library{Site: siteStatus(kept), Unreadable: map[string]string{}, Verification: map[string]Verification{}}
	for _, gone := range kept.List.GetWithdrawn() {
		library.Withdrawn = append(library.Withdrawn, gone.GetId())
	}
	for _, id := range ids {
		view, err := a.look(ctx, id, kept.List)
		if ctx.Err() != nil {
			return Library{}, ctx.Err()
		}
		if err != nil {
			library.Unreadable[id] = err.Error()
			// A failed signature alone cannot distinguish damaged files from
			// a different installation. Only the owner survey can do that.
			if a.bundled {
				library.Verification[id] = VerificationUnreadable
			}
			continue
		}
		if view.Origin != "" || view.listed != nil {
			library.Apps = append(library.Apps, view.App)
		}
	}
	err = a.keptData(ctx, &library)
	return library, err
}

// keptData lists separate copies and the current data left by a removal.
// Only survey the latter for removed apps whose storage this desktop owns.
func (a *Apps) keptData(ctx context.Context, library *Library) error {
	entries, err := os.ReadDir(a.appsRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	installed := make(map[string]bool)
	for _, app := range library.Apps {
		installed[app.ID] = app.Installed != nil
	}
	library.KeptData = map[string][]DataCopy{}
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		id := item.Name()
		if !item.IsDir() || !repocontract.IsScenarioSlug(id) {
			continue
		}
		data := a.dataOf(id)
		if a.bundled {
			_, owned, err := data.Ownership()
			if err != nil {
				class := verificationFromOwner(err)
				library.Verification[id] = class
				if _, bad := library.Unreadable[id]; !bad {
					library.Unreadable[id] = class.Reason()
				}
				continue
			}
			if !owned {
				continue
			}
			if !installed[id] {
				if _, bad := library.Unreadable[id]; bad {
					continue
				}
				current, err := data.Look(ctx)
				if err != nil {
					library.Unreadable[id] = "The saved app data cannot be measured. Check access before adding this app again."
				} else if !current.Nothing {
					if library.RetainedBytes == nil {
						library.RetainedBytes = map[string]uint64{}
					}
					library.RetainedBytes[id] = current.Bytes
				}
			}
		}
		copies, err := data.Copies()
		if err != nil {
			if a.bundled {
				library.Unreadable[id] = "Copies of your saved app data cannot be read."
				continue
			}
			return fmt.Errorf("the copies of what you made with %s cannot be read: %w", id, err)
		}
		for _, kept := range copies {
			if kept.Mine() {
				library.KeptData[id] = append(library.KeptData[id], dataCopy(data, kept))
			}
		}
	}
	return ctx.Err()
}

// Refresh implements Operator. It also finishes what an earlier stop left.
func (a *Apps) Refresh(ctx context.Context) (SiteStatus, error) {
	if a.runtime != nil {
		if err := a.Recover(ctx); err != nil {
			return SiteStatus{}, err
		}
	}
	status, err := a.site.Refresh(ctx)
	return siteStatus(status), err
}

func siteStatus(status applist.Status) SiteStatus {
	return SiteStatus{CanRefresh: status.CanRefresh, Fresh: status.Fresh, Included: status.Included,
		TriedAt: status.TriedAt, Sequence: status.List.GetSequence(), Reachable: status.Reachable, ListedAt: status.ListedAt, RefusedReason: status.RefusedReason}
}

func (a *Apps) ids(list *listv1.AppList) ([]string, error) {
	ids := map[string]struct{}{}
	var here []string
	var err error
	if a.bundled {
		// The bundle's own manifests come through the manifest catalog.
		// Added packages must remain discoverable after a list withdrawal.
		here, err = a.contract.AppFolderNames(a.home)
	} else {
		here, err = scenario.Names(a.root, a.home, scenario.SandboxEnv{})
	}
	if err != nil {
		return nil, err
	}
	for _, id := range here {
		ids[id] = struct{}{}
	}
	for _, app := range list.GetApps() {
		ids[app.GetId()] = struct{}{}
	}
	return slices.Sorted(maps.Keys(ids)), nil
}

// view is one app with what the installer needs to act on it.
type view struct {
	App
	folder    folder
	location  repocontract.AppLocation
	installed *placed
	previous  *placed
	listed    *listv1.ListedApp
	offered   *listv1.AppPackage
	// listGood: the last try to get the site's list went well.
	listGood bool
	// signed is the signed description of the release on offer, once it was read.
	signed *component.SignedEntry
	// source is set only when the wish came from a local file or HTTPS link.
	source *resolvedSource
	// downloads holds required tools the person agreed Vrooli could fetch.
	downloads []Need
	// changed is every file of the installed release that was changed here.
	changed []string
}

// look joins one app's files with the site's list. Precedence between copies
// is repocontract's.
func (a *Apps) look(ctx context.Context, id string, list *listv1.AppList) (view, error) {
	v := view{App: App{ID: id}, folder: a.folderOf(id)}
	location, err := a.contract.LocateApp(a.root, a.home, id)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return v, err
	}
	v.location, v.Origin = location, location.Origin
	if v.Origin == repocontract.AppAdded {
		if err := v.readInstalled(ctx); err != nil {
			return v, err
		}
		if a.bundled {
			e := v.installed.entry
			if e.Desktop != nil && e.OS == a.os && e.Arch == a.arch {
				v.DesktopManifest = e.Manifest
				v.Installed.Included = a.catalog.Included(e.SHA256)
				// Previously installed releases carry their signed startup proof across catalog updates.
				v.Installed.Qualified = a.catalog.Qualified(e.SHA256) || (!v.Installed.Included && e.HasDesktopProof())
			}
		}
	}
	var withdrawn bool
	for _, gone := range list.GetWithdrawn() {
		if gone.GetId() == id {
			withdrawn, v.WithdrawnReason = true, gone.GetReason()
		}
	}
	for _, app := range list.GetApps() {
		if app.GetId() == id {
			v.listed = app
		}
	}
	// A person's own app is theirs, whatever the site calls by the same name.
	if v.Origin == repocontract.AppOwn {
		v.listed, v.WithdrawnReason = nil, ""
		return v, nil
	}
	if v.listed != nil {
		v.Name, v.Tagline, v.IconURL, v.Publisher = v.listed.GetName(), v.listed.GetTagline(), v.listed.GetIconUrl(), v.listed.GetPublisher()
		v.Price = priceOf(v.listed.GetPrice())
		for _, item := range v.listed.GetPackages() {
			if item.GetOs() == a.os && item.GetArch() == a.arch {
				v.offered, v.OfferDigest = item, item.GetSha256()
				v.Offered = &Release{Included: a.catalog.Included(item.GetSha256()), Qualified: a.catalog.Qualified(item.GetSha256()), ID: item.GetVersion() + "-" + item.GetSha256()[:12], Version: item.GetVersion(), Publisher: v.listed.GetPublisher(),
					ReleasedAt: item.GetReleasedAt().AsTime().Truncate(time.Second), DownloadBytes: item.GetDownloadBytes()}
				if v.Offered.Included && v.Installed == nil {
					signed, err := a.catalog.Entry(item.GetSha256())
					if err != nil {
						return v, err
					}
					v.DesktopManifest = signed.Entry.Manifest
				}
			}
		}
	}
	v.Update, err = a.updateState(v, withdrawn)
	return v, err
}

func (v *view) readInstalled(ctx context.Context) error {
	pointer, _, err := v.folder.pointer()
	if err != nil {
		return err
	}
	if v.installed, err = v.folder.release(pointer.Current); err != nil {
		return fmt.Errorf("the added app %q cannot be checked: %w", v.ID, err)
	}
	v.Installed = &v.installed.Release
	if record, err := v.folder.provenanceFor(v.installed); err != nil {
		return fmt.Errorf("the added app %q cannot be checked: %w", v.ID, err)
	} else if record.Kind != SourceOfficial {
		v.installed.SourceKind, v.installed.SourceFingerprint = record.Kind, record.Fingerprint
		v.SourceKind, v.SourceFingerprint = record.Kind, record.Fingerprint
	}
	if v.changed, err = v.folder.changedFiles(ctx, v.installed); err != nil {
		return fmt.Errorf("the added app %q cannot be checked: %w", v.ID, err)
	}
	v.ChangedFileCount, v.ChangedFiles = len(v.changed), v.changed[:min(len(v.changed), maxChangedNames)]
	if v.SetAside, err = v.folder.setAside(pointer.Current); err != nil {
		return fmt.Errorf("the copies of %q that you changed cannot be read: %w", v.ID, err)
	}
	if pointer.Previous != "" {
		// An unreadable earlier release only means there is none to return to.
		if previous, err := v.folder.release(pointer.Previous); err == nil && filepath.IsAbs(previous.path) {
			v.previous, v.Previous = previous, &previous.Release
		}
	}
	return nil
}

// updateState decides by release time and fingerprint. Version numbers repeat.
func (a *Apps) updateState(v view, withdrawn bool) (UpdateState, error) {
	if v.Origin == "" {
		return UpdateNone, nil
	}
	here := time.Time{}
	if v.installed != nil {
		here = v.installed.ReleasedAt
	} else {
		built, known, err := a.bundledSince()
		if err != nil || !known {
			return UpdateNone, err
		}
		here = built
	}
	switch {
	case withdrawn:
		return UpdateWithdrawn, nil
	case v.listed == nil:
		return UpdateNone, nil
	case v.listed.GetPublisher() != v.publisherHere():
		return UpdateOtherPublisher, nil
	case v.Offered == nil:
		return UpdateNone, nil
	case v.installed != nil && v.installed.ID == v.Offered.ID, !v.Offered.ReleasedAt.After(here):
		return UpdateCurrent, nil
	case v.ChangedFileCount > 0:
		return UpdateChangedHere, nil
	}
	return UpdateAvailable, nil
}

// bundledSince is when the apps that came with this Vrooli were built. A
// Vrooli that runs from its own source has no such time: its apps are being
// worked on, and nothing is newer than that.
func (a *Apps) bundledSince() (time.Time, bool, error) {
	receipt, found, err := releaseinstall.ReadReceipt(a.home)
	if err != nil || !found || receipt.SourceRoot == "" || filepath.Clean(receipt.SourceRoot) != filepath.Clean(a.root) {
		return time.Time{}, false, err
	}
	built, err := time.Parse(time.RFC3339, receipt.BuiltAt)
	if err != nil {
		return time.Time{}, false, nil
	}
	return built, true, nil
}

func priceOf(price listv1.AppPrice) Price {
	switch price {
	case listv1.AppPrice_APP_PRICE_INCLUDED:
		return PriceIncluded
	case listv1.AppPrice_APP_PRICE_IN_PLAN:
		return PriceInPlan
	case listv1.AppPrice_APP_PRICE_BUY:
		return PriceBuy
	}
	return ""
}

func verificationFromOwner(err error) Verification {
	class, ok := appdata.OwnerClassOf(err)
	if !ok {
		return VerificationUnreadable
	}
	switch class {
	case appdata.OwnerDifferentPublisher:
		return VerificationOtherPublisher
	case appdata.OwnerOtherInstallation:
		return VerificationOtherInstallation
	default:
		return VerificationUnreadable
	}
}

var errNoRuntime = errors.New("this program can look at apps but not change them")
