package apppackage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/applist"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// A private desktop catalog carries signed entries and an immutable signed
// list for inspection only. These helpers reuse that exact trust and package
// validation to qualify the same archived bytes on a native desktop worker.
// They never sign, copy a private key, add a trust anchor or modify the input.
const (
	privateDesktopLayoutFile = "desktop.v1.json"
	privateDesktopListFile   = "app-list.pb"
	privateDesktopTrustFile  = "install/vrooli-release.pub"
	maxPrivateLayoutBytes    = 256 << 10
	maxPrivateListBytes      = 4 << 20
	maxPrivateStartedBytes   = 64 << 10
)

type privateDesktopLayout struct {
	Version   int                             `json:"version"`
	OS        string                          `json:"os"`
	Arch      string                          `json:"arch"`
	Scenarios string                          `json:"scenario_dir"`
	Resources string                          `json:"resource_dir"`
	Runtime   json.RawMessage                 `json:"runtime"`
	Anchor    string                          `json:"release_key_sha256"`
	List      string                          `json:"signed_list_sha256,omitempty"`
	Packages  map[string]privateStagedPackage `json:"packages,omitempty"`
	Private   bool                            `json:"private_test,omitempty"`
}

type privateStagedPackage struct {
	Entry   string `json:"entry_sha256"`
	Started string `json:"started_sha256,omitempty"`
}

type PrivateDesktopStage struct {
	App    string `json:"app"`
	SHA256 string `json:"sha256"`
	Stage  string `json:"stage"`
}

type PrivateDesktopStages struct {
	LayoutSHA256 string                `json:"layout_sha256"`
	OS           string                `json:"os"`
	Arch         string                `json:"arch"`
	Stages       []PrivateDesktopStage `json:"stages"`
}

type PrivateDesktopCatalog struct {
	Catalog            string `json:"catalog"`
	SourceLayoutSHA256 string `json:"source_layout_sha256,omitempty"`
	LayoutSHA256       string `json:"layout_sha256"`
	OS                 string `json:"os"`
	Arch               string `json:"arch"`
	Private            bool   `json:"private_test"`
	Included           int    `json:"included"`
	Started            int    `json:"started"`
}

type privateCatalogPackage struct {
	app       string
	digest    string
	signed    component.SignedEntry
	archive   string
	entryPath string
}

func readPrivateSmallFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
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

func writePrivateNewFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return errors.Join(writeErr, file.Sync(), file.Close())
}

func readPrivateLayout(root, digest string) (privateDesktopLayout, error) {
	var layout privateDesktopLayout
	if !validHash(digest) {
		return layout, errors.New("a trusted layout SHA-256 digest is required")
	}
	if err := plainStage(root); err != nil {
		return layout, err
	}
	raw, err := readPrivateSmallFile(filepath.Join(root, privateDesktopLayoutFile), maxPrivateLayoutBytes)
	if err != nil {
		return layout, fmt.Errorf("private desktop catalog layout: %w", err)
	}
	if opaqueDigest(string(raw)) != digest {
		return layout, errors.New("private desktop catalog layout differs from the trusted digest")
	}
	if err := json.Unmarshal(raw, &layout); err != nil {
		return layout, errors.New("invalid private desktop catalog layout")
	}
	canonical, err := json.Marshal(layout)
	if err != nil || string(canonical) != string(raw) {
		return layout, errors.New("noncanonical private desktop catalog layout")
	}
	if layout.Version != 1 || !layout.Private {
		return layout, errors.New("only a private desktop catalog can be qualified here; public and production catalogs require authorized release signing and an unchanged install/vrooli-release.pub trust anchor")
	}
	if layout.OS == "" || layout.Arch == "" {
		return layout, errors.New("private desktop catalog has no target system")
	}
	return layout, nil
}

func requireNewPrivateOutput(out string) error {
	if !filepath.IsAbs(out) || filepath.Clean(out) != out {
		return errors.New("use an absolute new output directory")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("choose a new output directory")
	}
	return plainStage(filepath.Dir(out))
}

func privatePackages(c *applist.DesktopCatalog, root string, layout privateDesktopLayout) ([]privateCatalogPackage, error) {
	seen := map[string]bool{}
	var packages []privateCatalogPackage
	for _, app := range c.List.GetApps() {
		for _, item := range app.GetPackages() {
			digest := item.GetSha256()
			if item.GetOs() != layout.OS || item.GetArch() != layout.Arch || !c.Included(digest) {
				continue
			}
			if seen[digest] {
				return nil, errors.New("the private desktop catalog lists the same package twice")
			}
			seen[digest] = true
			signed, err := c.Entry(digest)
			if err != nil {
				return nil, err
			}
			if signed.Entry.Startup != nil || c.Qualified(digest) {
				return nil, fmt.Errorf("%s already carries startup evidence; qualify a fresh view-only catalog", app.GetId())
			}
			base := filepath.Join(root, "packages", digest)
			packages = append(packages, privateCatalogPackage{app: app.GetId(), digest: digest, signed: signed,
				archive: base + ".tar.gz", entryPath: base + ".entry.json"})
		}
	}
	if len(packages) != len(layout.Packages) {
		return nil, errors.New("private desktop catalog packages do not match its layout")
	}
	slices.SortFunc(packages, func(a, b privateCatalogPackage) int { return strings.Compare(a.app, b.app) })
	return packages, nil
}

func stagedEntryBytes(entry component.Entry) ([]byte, error) {
	staged := entry
	staged.ArtifactURL = ""
	staged.StandaloneURL = ""
	staged.Startup = nil
	if err := staged.ValidateStagedApp(); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(staged, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func copyVerifiedPrivateFile(ctx context.Context, source, dest, digest string, size int64) error {
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("catalog input is missing or not a regular file")
	}
	if size >= 0 && info.Size() != size {
		return errors.New("catalog input size changed")
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	limit := info.Size()
	n, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	err = errors.Join(copyErr, out.Sync(), out.Close())
	if err != nil {
		return err
	}
	if n != limit {
		return errors.New("catalog input changed during copy")
	}
	if digest != "" {
		got, err := binaryfetch.FileDigestContext(ctx, dest)
		if err != nil {
			return err
		}
		if got != digest {
			return errors.New("copied file differs from the reviewed digest")
		}
	}
	return nil
}

// PreparePrivateDesktopCatalog extracts every package of a trusted, view-only
// private desktop catalog as an unsigned stage. The signed entries and list
// are fully validated; the staged entries clear artifact and standalone URLs
// and the copied archives are byte-identical to the catalog archives.
func PreparePrivateDesktopCatalog(ctx context.Context, catalog, layoutSHA, out string) (PrivateDesktopStages, error) {
	var result PrivateDesktopStages
	layout, err := readPrivateLayout(catalog, layoutSHA)
	if err != nil {
		return result, err
	}
	checked, err := applist.CheckDesktop(ctx, catalog, layoutSHA, layout.OS, layout.Arch)
	if err != nil {
		return result, fmt.Errorf("validate private desktop catalog: %w", err)
	}
	packages, err := privatePackages(checked, catalog, layout)
	if err != nil {
		return result, err
	}
	if err := requireNewPrivateOutput(out); err != nil {
		return result, err
	}
	scratch, err := os.MkdirTemp(filepath.Dir(out), ".private-stages-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(scratch)
	result = PrivateDesktopStages{LayoutSHA256: layoutSHA, OS: layout.OS, Arch: layout.Arch}
	for _, item := range packages {
		dir := filepath.Join(scratch, item.app)
		if err := os.Mkdir(dir, 0700); err != nil {
			return PrivateDesktopStages{}, err
		}
		entry, err := stagedEntryBytes(item.signed.Entry)
		if err != nil {
			return PrivateDesktopStages{}, fmt.Errorf("stage %s entry: %w", item.app, err)
		}
		if err := writePrivateNewFile(filepath.Join(dir, EntryFile), entry); err != nil {
			return PrivateDesktopStages{}, err
		}
		if err := copyVerifiedPrivateFile(ctx, item.archive, filepath.Join(dir, ArchiveFile), item.digest, item.signed.Entry.Size); err != nil {
			return PrivateDesktopStages{}, fmt.Errorf("copy %s archive: %w", item.app, err)
		}
		worker := workerIdentity{SchemaVersion: handoffVersion, OS: layout.OS, Arch: layout.Arch}
		_, id, _, err := stagedPackage(ctx, dir, worker)
		if err != nil {
			return PrivateDesktopStages{}, fmt.Errorf("validate %s stage: %w", item.app, err)
		}
		if id.ArchiveSHA256 != item.digest || id.TreeSHA256 != item.signed.Entry.TreeSHA256 || id.Bytes != item.signed.Entry.Size {
			return PrivateDesktopStages{}, fmt.Errorf("%s stage does not match the reviewed catalog", item.app)
		}
		result.Stages = append(result.Stages, PrivateDesktopStage{App: item.app, SHA256: item.digest, Stage: filepath.Join(out, item.app)})
	}
	if err := config.PublishOwnedDirectory(scratch, out); err != nil {
		return PrivateDesktopStages{}, err
	}
	return result, nil
}

// ReassemblePrivateDesktopCatalog copies a trusted private catalog into a new
// directory, pinning the fresh accepted startup evidence for every included
// package. It refuses public catalogs, unaccepted or changed stages, and
// changed archive or catalog bytes. The original catalog and trust anchor are
// never modified.
func ReassemblePrivateDesktopCatalog(ctx context.Context, catalog, layoutSHA, handoff, requestSHA, resultPath, resultSHA string, stages []string, out string) (PrivateDesktopCatalog, error) {
	var result PrivateDesktopCatalog
	layout, err := readPrivateLayout(catalog, layoutSHA)
	if err != nil {
		return result, err
	}
	checked, err := applist.CheckDesktop(ctx, catalog, layoutSHA, layout.OS, layout.Arch)
	if err != nil {
		return result, fmt.Errorf("validate private desktop catalog: %w", err)
	}
	packages, err := privatePackages(checked, catalog, layout)
	if err != nil {
		return result, err
	}
	if err := requireNewPrivateOutput(out); err != nil {
		return result, err
	}
	_, _, unlock, err := validateDesktopAcceptance(ctx, handoff, requestSHA, resultPath, resultSHA, stages, true)
	if err != nil {
		return result, fmt.Errorf("accepted handoff: %w", err)
	}
	defer unlock()
	if len(stages) != len(packages) {
		return result, errors.New("provide one accepted stage for every included catalog package")
	}
	byDigest := make(map[string]privateCatalogPackage, len(packages))
	for _, item := range packages {
		byDigest[item.digest] = item
	}
	startedByDigest := make(map[string][]byte, len(packages))
	worker := workerIdentity{SchemaVersion: handoffVersion, OS: layout.OS, Arch: layout.Arch}
	for _, stage := range stages {
		entry, id, rawEntry, err := stagedPackage(ctx, stage, worker)
		if err != nil {
			return result, fmt.Errorf("stage %s: %w", filepath.Base(stage), err)
		}
		item, ok := byDigest[id.ArchiveSHA256]
		if !ok {
			return result, fmt.Errorf("stage %s archive is not in the reviewed private catalog", filepath.Base(stage))
		}
		if _, twice := startedByDigest[item.digest]; twice {
			return result, fmt.Errorf("%s was supplied twice", item.app)
		}
		expectedEntry, err := stagedEntryBytes(item.signed.Entry)
		if err != nil {
			return result, err
		}
		if string(rawEntry) != string(expectedEntry) {
			return result, fmt.Errorf("%s stage entry differs from the reviewed catalog entry with cleared URLs", item.app)
		}
		if entry.SHA256 != item.digest || entry.TreeSHA256 != item.signed.Entry.TreeSHA256 || id.Bytes != item.signed.Entry.Size {
			return result, fmt.Errorf("%s stage does not match the reviewed catalog", item.app)
		}
		startedRaw, err := readPrivateSmallFile(filepath.Join(stage, component.StartCheckFile), maxPrivateStartedBytes)
		if err != nil {
			return result, fmt.Errorf("%s accepted startup evidence: %w", item.app, err)
		}
		var check component.StartCheck
		if err := readStageJSON(filepath.Join(stage, component.StartCheckFile), &check); err != nil {
			return result, fmt.Errorf("%s accepted startup evidence: %w", item.app, err)
		}
		canonical, err := serialized(check)
		if err != nil || string(canonical) != string(startedRaw) {
			return result, fmt.Errorf("%s accepted startup evidence is not canonical", item.app)
		}
		if _, err := item.signed.Entry.WithStartProof(stage); err != nil {
			return result, fmt.Errorf("%s accepted startup evidence: %w", item.app, err)
		}
		startedByDigest[item.digest] = startedRaw
	}
	if len(startedByDigest) != len(packages) {
		return result, errors.New("accepted stages do not cover every included catalog package")
	}
	scratch, err := os.MkdirTemp(filepath.Dir(out), ".private-catalog-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(scratch)
	if err := copyVerifiedPrivateFile(ctx, filepath.Join(catalog, filepath.FromSlash(privateDesktopTrustFile)),
		filepath.Join(scratch, filepath.FromSlash(privateDesktopTrustFile)), layout.Anchor, -1); err != nil {
		return result, fmt.Errorf("copy release trust key: %w", err)
	}
	if layout.List != "" {
		if err := copyVerifiedPrivateFile(ctx, filepath.Join(catalog, privateDesktopListFile),
			filepath.Join(scratch, privateDesktopListFile), layout.List, -1); err != nil {
			return result, fmt.Errorf("copy signed app list: %w", err)
		}
	}
	newPackages := make(map[string]privateStagedPackage, len(layout.Packages))
	for digest, part := range layout.Packages {
		newPackages[digest] = part
	}
	for _, item := range packages {
		part := newPackages[item.digest]
		base := filepath.Join("packages", item.digest)
		if err := copyVerifiedPrivateFile(ctx, item.entryPath, filepath.Join(scratch, base+".entry.json"), part.Entry, -1); err != nil {
			return result, fmt.Errorf("copy %s signed entry: %w", item.app, err)
		}
		if err := copyVerifiedPrivateFile(ctx, item.archive, filepath.Join(scratch, base+".tar.gz"), item.digest, item.signed.Entry.Size); err != nil {
			return result, fmt.Errorf("copy %s archive: %w", item.app, err)
		}
		started := startedByDigest[item.digest]
		dir := filepath.Join(scratch, base)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return result, err
		}
		if err := writePrivateNewFile(filepath.Join(dir, component.StartCheckFile), started); err != nil {
			return result, err
		}
		part.Started = opaqueDigest(string(started))
		newPackages[item.digest] = part
	}
	newLayout := layout
	newLayout.Packages = newPackages
	encoded, err := json.Marshal(newLayout)
	if err != nil {
		return result, err
	}
	if err := writePrivateNewFile(filepath.Join(scratch, privateDesktopLayoutFile), encoded); err != nil {
		return result, err
	}
	pin := opaqueDigest(string(encoded))
	verified, err := applist.CheckDesktop(ctx, scratch, pin, layout.OS, layout.Arch)
	if err != nil {
		return result, fmt.Errorf("verify reassembled private desktop catalog: %w", err)
	}
	if !verified.Private {
		return result, errors.New("reassembled private desktop catalog lost its private marker")
	}
	for _, item := range packages {
		if !verified.Qualified(item.digest) {
			return result, fmt.Errorf("reassembled catalog is missing startup evidence for %s", item.app)
		}
		if _, err := verified.Entry(item.digest); err != nil {
			return result, err
		}
	}
	if err := config.PublishOwnedDirectory(scratch, out); err != nil {
		return result, err
	}
	return PrivateDesktopCatalog{Catalog: out, SourceLayoutSHA256: layoutSHA, LayoutSHA256: pin, OS: layout.OS,
		Arch: layout.Arch, Private: verified.Private, Included: len(packages), Started: len(packages)}, nil
}
