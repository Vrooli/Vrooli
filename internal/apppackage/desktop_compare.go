package apppackage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/applist"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// A desktop catalog comparison is a read-only release gate. It validates two
// caller-pinned catalogs with the same signed-list, entry, archive and startup
// checks used by installation. It never reads account data, transfers
// ownership, signs a package, changes a trust key or authorizes a transfer.
const DesktopCatalogComparisonSchema = 1

type DesktopCatalogRefusalCode string

const (
	DesktopCatalogInvalidInput      DesktopCatalogRefusalCode = "invalid_input"
	DesktopCatalogInvalid           DesktopCatalogRefusalCode = "catalog_invalid"
	DesktopCatalogInputChanged      DesktopCatalogRefusalCode = "input_changed"
	DesktopCatalogWrongTarget       DesktopCatalogRefusalCode = "wrong_target"
	DesktopCatalogAuthorityChanged  DesktopCatalogRefusalCode = "authority_changed"
	DesktopCatalogUnqualified       DesktopCatalogRefusalCode = "unqualified_package"
	DesktopCatalogPublisherChanged  DesktopCatalogRefusalCode = "publisher_changed"
	DesktopCatalogSameReleaseChange DesktopCatalogRefusalCode = "same_release_changed"
	DesktopCatalogDowngrade         DesktopCatalogRefusalCode = "downgrade"
)

// DesktopCatalogRefusal is both the machine-readable result of a refused
// comparison and a Go error. Allocation or authority transfer is never offered
// by this gate; a caller must use a separate authorized operation.
type DesktopCatalogRefusal struct {
	Code   DesktopCatalogRefusalCode `json:"code"`
	Side   string                    `json:"side,omitempty"`
	App    string                    `json:"app,omitempty"`
	Reason string                    `json:"reason"`
}

func (r *DesktopCatalogRefusal) Error() string {
	if r == nil {
		return ""
	}
	prefix := string(r.Code)
	if r.App != "" {
		prefix += " " + r.App
	}
	return prefix + ": " + r.Reason
}

type DesktopCatalogInput struct {
	Catalog      string `json:"catalog"`
	LayoutSHA256 string `json:"layout_sha256"`
}

type CompareDesktopCatalogsRequest struct {
	From DesktopCatalogInput `json:"from"`
	To   DesktopCatalogInput `json:"to"`
}

type DesktopCatalogSummary struct {
	LayoutSHA256    string `json:"layout_sha256"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	Private         bool   `json:"private_test"`
	Packages        int    `json:"packages"`
	AuthoritySHA256 string `json:"authority_sha256"`
}

type DesktopCatalogAppComparison struct {
	App            string `json:"app"`
	Status         string `json:"status"`
	Reason         string `json:"reason"`
	FromVersion    string `json:"from_version,omitempty"`
	ToVersion      string `json:"to_version,omitempty"`
	FromPublisher  string `json:"from_publisher,omitempty"`
	ToPublisher    string `json:"to_publisher,omitempty"`
	FromSHA256     string `json:"from_sha256,omitempty"`
	ToSHA256       string `json:"to_sha256,omitempty"`
	FromReleasedAt string `json:"from_released_at,omitempty"`
	ToReleasedAt   string `json:"to_released_at,omitempty"`
}

type DesktopCatalogComparison struct {
	SchemaVersion      int                           `json:"schema_version"`
	ReadOnly           bool                          `json:"read_only"`
	TransferAuthorized bool                          `json:"transfer_authorized"`
	Allowed            bool                          `json:"allowed"`
	From               DesktopCatalogSummary         `json:"from"`
	To                 DesktopCatalogSummary         `json:"to"`
	Apps               []DesktopCatalogAppComparison `json:"apps"`
	Refusal            *DesktopCatalogRefusal        `json:"refusal,omitempty"`
}

type comparedDesktopApp struct {
	id       string
	digest   string
	entry    component.Entry
	released time.Time
}

func desktopCatalogRefusal(code DesktopCatalogRefusalCode, side, app, reason string) *DesktopCatalogRefusal {
	return &DesktopCatalogRefusal{Code: code, Side: side, App: app, Reason: reason}
}

func readComparisonLayout(root, digest, side string) (applist.DesktopLayout, *DesktopCatalogRefusal) {
	var layout applist.DesktopLayout
	if !validHash(digest) {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalidInput, side, "", "a caller-pinned layout SHA-256 digest is required")
	}
	if err := plainStage(root); err != nil {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", err.Error())
	}
	raw, err := readPrivateSmallFile(filepath.Join(root, privateDesktopLayoutFile), maxPrivateLayoutBytes)
	if err != nil {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", "desktop catalog layout: "+err.Error())
	}
	if opaqueDigest(string(raw)) != digest {
		return layout, desktopCatalogRefusal(DesktopCatalogInputChanged, side, "", "desktop catalog layout differs from its pinned SHA-256")
	}
	if err := json.Unmarshal(raw, &layout); err != nil {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", "invalid desktop catalog layout")
	}
	canonical, err := json.Marshal(layout)
	if err != nil || string(canonical) != string(raw) {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", "noncanonical desktop catalog layout")
	}
	if layout.Version != 1 || layout.OS == "" || layout.Arch == "" {
		return layout, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", "desktop catalog layout has an invalid version or target")
	}
	return layout, nil
}

func desktopCatalogInputDigests(root string, layout applist.DesktopLayout) (map[string]string, error) {
	files := []string{privateDesktopLayoutFile, privateDesktopTrustFile}
	if layout.List != "" {
		files = append(files, privateDesktopListFile)
	}
	for digest, part := range layout.Packages {
		base := "packages/" + digest
		files = append(files, base+".entry.json", base+".tar.gz")
		if part.Started != "" {
			files = append(files, base+"/"+component.StartCheckFile)
		}
	}
	slices.Sort(files)
	result := make(map[string]string, len(files))
	for _, rel := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is not a regular catalog input", rel)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		n, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil || n != info.Size() {
			return nil, fmt.Errorf("%s changed while reading", rel)
		}
		result[rel] = fmt.Sprintf("%d:%s", info.Size(), hex.EncodeToString(hash.Sum(nil)))
	}
	return result, nil
}

func sameCatalogInputs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for path, digest := range a {
		if b[path] != digest {
			return false
		}
	}
	return true
}

func desktopCatalogSummary(input DesktopCatalogInput, layout applist.DesktopLayout, catalog *applist.DesktopCatalog) DesktopCatalogSummary {
	authority := sha256.Sum256(catalog.PublicKey)
	return DesktopCatalogSummary{
		LayoutSHA256:    input.LayoutSHA256,
		OS:              layout.OS,
		Arch:            layout.Arch,
		Private:         catalog.Private,
		Packages:        len(layout.Packages),
		AuthoritySHA256: hex.EncodeToString(authority[:]),
	}
}

func requireQualifiedCatalog(catalog *applist.DesktopCatalog, layout applist.DesktopLayout, side string) *DesktopCatalogRefusal {
	byDigest := map[string]string{}
	for _, app := range catalog.List.GetApps() {
		for _, item := range app.GetPackages() {
			if item.GetOs() == layout.OS && item.GetArch() == layout.Arch {
				byDigest[item.GetSha256()] = app.GetId()
			}
		}
	}
	digests := make([]string, 0, len(layout.Packages))
	for digest := range layout.Packages {
		digests = append(digests, digest)
	}
	slices.Sort(digests)
	for _, digest := range digests {
		if !catalog.Qualified(digest) {
			app := byDigest[digest]
			return desktopCatalogRefusal(DesktopCatalogUnqualified, side, app, "every included package needs accepted startup evidence before it can replace an installed catalog")
		}
	}
	return nil
}

func comparedCatalogApps(catalog *applist.DesktopCatalog, layout applist.DesktopLayout, side string) (map[string]comparedDesktopApp, *DesktopCatalogRefusal) {
	result := make(map[string]comparedDesktopApp, len(layout.Packages))
	for _, app := range catalog.List.GetApps() {
		for _, item := range app.GetPackages() {
			if item.GetOs() != layout.OS || item.GetArch() != layout.Arch || !catalog.Included(item.GetSha256()) {
				continue
			}
			if _, twice := result[app.GetId()]; twice {
				return nil, desktopCatalogRefusal(DesktopCatalogInvalid, side, app.GetId(), "the catalog lists the same app twice for its target")
			}
			signed, err := catalog.Entry(item.GetSha256())
			if err != nil {
				return nil, desktopCatalogRefusal(DesktopCatalogInvalid, side, app.GetId(), err.Error())
			}
			released, err := signed.Entry.Released()
			if err != nil {
				return nil, desktopCatalogRefusal(DesktopCatalogInvalid, side, app.GetId(), err.Error())
			}
			result[app.GetId()] = comparedDesktopApp{id: app.GetId(), digest: item.GetSha256(), entry: signed.Entry, released: released}
		}
	}
	if len(result) != len(layout.Packages) {
		return nil, desktopCatalogRefusal(DesktopCatalogInvalid, side, "", "the signed list does not cover every included package for its target")
	}
	return result, nil
}

func compareDesktopApps(from, to map[string]comparedDesktopApp) ([]DesktopCatalogAppComparison, *DesktopCatalogRefusal) {
	seen := map[string]bool{}
	ids := make([]string, 0, len(from)+len(to))
	for id := range from {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range to {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	apps := make([]DesktopCatalogAppComparison, 0, len(ids))
	var first *DesktopCatalogRefusal
	for _, id := range ids {
		installed, hasFrom := from[id]
		candidate, hasTo := to[id]
		row := DesktopCatalogAppComparison{App: id}
		if hasFrom {
			row.FromVersion = installed.entry.Version
			row.FromPublisher = installed.entry.Publisher
			row.FromSHA256 = installed.digest
			row.FromReleasedAt = installed.entry.ReleasedAt
		}
		if hasTo {
			row.ToVersion = candidate.entry.Version
			row.ToPublisher = candidate.entry.Publisher
			row.ToSHA256 = candidate.digest
			row.ToReleasedAt = candidate.entry.ReleasedAt
		}
		switch {
		case !hasFrom:
			row.Status, row.Reason = "added", "not_in_installed"
		case !hasTo:
			row.Status, row.Reason = "removed", "not_in_candidate"
		default:
			code, reason := desktopAppContinuity(installed, candidate)
			if code == "" {
				row.Status, row.Reason = "unchanged", "same_release"
				if installed.digest != candidate.digest {
					row.Status, row.Reason = "upgraded", "newer_release"
				}
			} else {
				row.Status, row.Reason = "incompatible", string(code)
				if first == nil {
					first = desktopCatalogRefusal(code, "", id, reason)
				}
			}
		}
		apps = append(apps, row)
	}
	return apps, first
}

// releaseMaterial is the immutable signed release description. Startup is a
// separately validated native start proof: the same archive requalified on a
// fresh worker may carry different checked_at or sandbox session evidence.
// Both inputs were already checked by applist.CheckDesktop, including the
// signed entry, signature, stage receipt and proof correspondence.
func releaseMaterial(entry component.Entry) component.Entry {
	entry.Startup = nil
	return entry
}

func desktopAppContinuity(installed, candidate comparedDesktopApp) (DesktopCatalogRefusalCode, string) {
	if installed.entry.Publisher != candidate.entry.Publisher {
		return DesktopCatalogPublisherChanged, "the candidate release has a different publisher"
	}
	if installed.digest == candidate.digest {
		if reflect.DeepEqual(releaseMaterial(installed.entry), releaseMaterial(candidate.entry)) {
			return "", ""
		}
		return DesktopCatalogSameReleaseChange, "the signed description of the same release changed"
	}
	if installed.entry.Release() == candidate.entry.Release() {
		return DesktopCatalogSameReleaseChange, "the candidate changed the package of the same release"
	}
	if candidate.released.Before(installed.released) {
		return DesktopCatalogDowngrade, "the candidate release time is before the installed release"
	}
	if candidate.released.Equal(installed.released) {
		return DesktopCatalogSameReleaseChange, "the candidate changed the package without a newer release time"
	}
	return "", ""
}

// CompareDesktopCatalogs checks whether the candidate catalog may replace the
// installed catalog without changing app or data ownership. Both catalogs must
// be validated by their caller-pinned layout digests. Any change of the exact
// public trust key bytes used by DesktopOwner, a target mismatch, an
// unqualified package, changed input bytes, a publisher change, a downgrade or
// a changed same release is refused with a typed error. A successful result
// still never authorizes a transfer.
func CompareDesktopCatalogs(ctx context.Context, req CompareDesktopCatalogsRequest) (DesktopCatalogComparison, error) {
	result := DesktopCatalogComparison{
		SchemaVersion:      DesktopCatalogComparisonSchema,
		ReadOnly:           true,
		TransferAuthorized: false,
		Apps:               []DesktopCatalogAppComparison{},
	}
	refuse := func(refusal *DesktopCatalogRefusal) (DesktopCatalogComparison, error) {
		result.Allowed = false
		result.Refusal = refusal
		return result, refusal
	}
	fromLayout, refusal := readComparisonLayout(req.From.Catalog, req.From.LayoutSHA256, "from")
	if refusal != nil {
		return refuse(refusal)
	}
	toLayout, refusal := readComparisonLayout(req.To.Catalog, req.To.LayoutSHA256, "to")
	if refusal != nil {
		return refuse(refusal)
	}
	fromBefore, err := desktopCatalogInputDigests(req.From.Catalog, fromLayout)
	if err != nil {
		return refuse(desktopCatalogRefusal(DesktopCatalogInvalid, "from", "", "catalog inputs: "+err.Error()))
	}
	toBefore, err := desktopCatalogInputDigests(req.To.Catalog, toLayout)
	if err != nil {
		return refuse(desktopCatalogRefusal(DesktopCatalogInvalid, "to", "", "catalog inputs: "+err.Error()))
	}
	fromCatalog, err := applist.CheckDesktop(ctx, req.From.Catalog, req.From.LayoutSHA256, fromLayout.OS, fromLayout.Arch)
	if err != nil {
		return refuse(desktopCatalogRefusal(DesktopCatalogInvalid, "from", "", "validate desktop catalog: "+err.Error()))
	}
	toCatalog, err := applist.CheckDesktop(ctx, req.To.Catalog, req.To.LayoutSHA256, toLayout.OS, toLayout.Arch)
	if err != nil {
		return refuse(desktopCatalogRefusal(DesktopCatalogInvalid, "to", "", "validate desktop catalog: "+err.Error()))
	}
	fromAfterCheck, err := desktopCatalogInputDigests(req.From.Catalog, fromLayout)
	if err != nil || !sameCatalogInputs(fromBefore, fromAfterCheck) {
		return refuse(desktopCatalogRefusal(DesktopCatalogInputChanged, "from", "", "desktop catalog inputs changed during comparison"))
	}
	toAfterCheck, err := desktopCatalogInputDigests(req.To.Catalog, toLayout)
	if err != nil || !sameCatalogInputs(toBefore, toAfterCheck) {
		return refuse(desktopCatalogRefusal(DesktopCatalogInputChanged, "to", "", "desktop catalog inputs changed during comparison"))
	}
	result.From = desktopCatalogSummary(req.From, fromLayout, fromCatalog)
	result.To = desktopCatalogSummary(req.To, toLayout, toCatalog)
	if fromLayout.OS != toLayout.OS || fromLayout.Arch != toLayout.Arch {
		return refuse(desktopCatalogRefusal(DesktopCatalogWrongTarget, "", "", "the installed and candidate catalogs have different targets"))
	}
	// DesktopOwner binds an app and its retained data to sha256 of these exact
	// public key bytes. Equal names, publishers and package hashes never make
	// a new authority continuous.
	if !bytes.Equal(fromCatalog.PublicKey, toCatalog.PublicKey) {
		return refuse(desktopCatalogRefusal(DesktopCatalogAuthorityChanged, "", "", "the candidate catalog uses a different public release authority; app and retained data ownership requires a separate authorized transfer"))
	}
	if refusal := requireQualifiedCatalog(fromCatalog, fromLayout, "from"); refusal != nil {
		return refuse(refusal)
	}
	if refusal := requireQualifiedCatalog(toCatalog, toLayout, "to"); refusal != nil {
		return refuse(refusal)
	}
	fromApps, refusal := comparedCatalogApps(fromCatalog, fromLayout, "from")
	if refusal != nil {
		return refuse(refusal)
	}
	toApps, refusal := comparedCatalogApps(toCatalog, toLayout, "to")
	if refusal != nil {
		return refuse(refusal)
	}
	fromAfterRead, err := desktopCatalogInputDigests(req.From.Catalog, fromLayout)
	if err != nil || !sameCatalogInputs(fromBefore, fromAfterRead) {
		return refuse(desktopCatalogRefusal(DesktopCatalogInputChanged, "from", "", "desktop catalog inputs changed during comparison"))
	}
	toAfterRead, err := desktopCatalogInputDigests(req.To.Catalog, toLayout)
	if err != nil || !sameCatalogInputs(toBefore, toAfterRead) {
		return refuse(desktopCatalogRefusal(DesktopCatalogInputChanged, "to", "", "desktop catalog inputs changed during comparison"))
	}
	apps, refusal := compareDesktopApps(fromApps, toApps)
	result.Apps = apps
	if refusal != nil {
		return refuse(refusal)
	}
	result.Allowed = true
	return result, nil
}

var _ error = (*DesktopCatalogRefusal)(nil)
