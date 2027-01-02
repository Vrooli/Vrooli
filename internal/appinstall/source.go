package appinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/apppackage"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// SourceKind says where a verified package came from. It is safe to show.
type SourceKind string

const (
	SourceOfficial  SourceKind = "official"
	SourceLocalFile SourceKind = "local_file"
	SourceHTTPSLink SourceKind = "https_link"
)

// SourceOperator is the narrow extra surface used by the Onboarding source
// service. Plan and Apply accept Wish.Source; Inspect and Provenance never
// change anything and never return a private path or URL.
type SourceOperator interface {
	Operator
	InspectSource(ctx context.Context, app, location string) (SourcePackage, error)
	Provenance(ctx context.Context, app string) (Provenance, error)
}

var _ SourceOperator = (*Apps)(nil)

// SourcePackage is what a verified source offers, without its private locator.
type SourcePackage struct {
	AppID         string     `json:"app_id"`
	Name          string     `json:"name,omitempty"`
	Publisher     string     `json:"publisher"`
	Version       string     `json:"version"`
	Kind          SourceKind `json:"kind"`
	Fingerprint   string     `json:"fingerprint"`
	ReleasedAt    time.Time  `json:"released_at"`
	DownloadBytes uint64     `json:"download_bytes,omitempty"`
	ExpandedBytes uint64     `json:"expanded_bytes,omitempty"`
	Compatible    bool       `json:"compatible"`
	Proof         bool       `json:"proof"`
	Installed     bool       `json:"installed"`
	CanUpdate     bool       `json:"can_update"`
}

// Provenance is the recorded origin of an installed release.
type Provenance struct {
	App         string     `json:"app"`
	Installed   bool       `json:"installed"`
	Kind        SourceKind `json:"kind,omitempty"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	Publisher   string     `json:"publisher,omitempty"`
	Version     string     `json:"version,omitempty"`
	ReleaseID   string     `json:"release_id,omitempty"`
}

const (
	sourceSuffix        = ".source.json"
	sourceRecordVersion = 1
	maxStartCheckBytes  = 64 << 10
	maxSourceURLBytes   = 2048
)

// sourceRecord is stored beside a release. It never holds the private locator;
// the fingerprint can only be matched against a supplied source again.
type sourceRecord struct {
	SchemaVersion int        `json:"schema_version"`
	Kind          SourceKind `json:"kind"`
	Fingerprint   string     `json:"fingerprint,omitempty"`
	Release       string     `json:"release"`
	EntrySHA256   string     `json:"entry_sha256"`
}

type sourceSpec struct {
	kind        SourceKind
	locator     string
	fingerprint string
	entryPath   string
	archivePath string
	stageDir    string
	entryURL    string
}

type resolvedSource struct {
	spec         sourceSpec
	signed       component.SignedEntry
	archivePath  string
	archiveURL   string
	stageDir     string
	kind         SourceKind
	fingerprint  string
	downloadSize uint64
}

// parseSource decides whether location is a local package stage or an HTTPS
// link to a signed package entry. Errors never echo the private locator.
func parseSource(location string) (sourceSpec, error) {
	var spec sourceSpec
	location = strings.TrimSpace(location)
	if location == "" || strings.ContainsAny(location, "\x00\r\n") {
		return spec, appdata.Refusal("Choose a local package or an HTTPS link to a verified package.")
	}
	if len(location) > maxSourceURLBytes {
		return spec, appdata.Refusal("That package source is too long to use.")
	}
	lower := strings.ToLower(location)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.Contains(location, "://") {
		u, err := url.Parse(location)
		if err != nil || u.Scheme == "" {
			return spec, appdata.Refusal("That package source is not a valid HTTPS link.")
		}
		if u.Scheme != "https" {
			return spec, appdata.Refusal("The package source must use HTTPS.")
		}
		if err := checkHTTPSURL(u); err != nil {
			return spec, err
		}
		spec = sourceSpec{kind: SourceHTTPSLink, locator: location, entryURL: u.String()}
		spec.fingerprint = sourceFingerprint(spec.kind, location)
		return spec, nil
	}
	// A local source is a real path, never a symlink to something else.
	abs, err := filepath.Abs(location)
	if err != nil {
		return spec, appdata.Refusal("That local package cannot be read.")
	}
	abs = filepath.Clean(abs)
	info, err := os.Lstat(abs)
	if err != nil {
		return spec, appdata.Refusal("That local package is unavailable or cannot be read.")
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return spec, appdata.Refusal("That local package is redirected and cannot be used.")
	}
	if info.IsDir() {
		spec.entryPath = filepath.Join(abs, apppackage.SignedEntryFile)
		spec.archivePath = filepath.Join(abs, apppackage.ArchiveFile)
		spec.stageDir = abs
	} else if info.Mode().IsRegular() {
		name := strings.ToLower(filepath.Base(abs))
		if strings.HasSuffix(name, ".json") {
			spec.entryPath = abs
			spec.archivePath = filepath.Join(filepath.Dir(abs), apppackage.ArchiveFile)
		} else {
			spec.archivePath = abs
			spec.entryPath = filepath.Join(filepath.Dir(abs), apppackage.SignedEntryFile)
		}
		spec.stageDir = filepath.Dir(spec.entryPath)
	} else {
		return spec, appdata.Refusal("That local package is not a file or folder.")
	}
	spec.kind, spec.locator = SourceLocalFile, abs
	spec.fingerprint = sourceFingerprint(spec.kind, abs)
	return spec, nil
}

func sourceFingerprint(kind SourceKind, locator string) string {
	sum := sha256.Sum256([]byte(string(kind) + "\x00" + locator))
	return hex.EncodeToString(sum[:])
}

func checkHTTPSURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return appdata.Refusal("The package source must be an HTTPS link without credentials or a fragment.")
	}
	if u.Hostname() == "" {
		return appdata.Refusal("The package source must be an HTTPS link.")
	}
	return nil
}

func validSourceFingerprint(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// sourceCompatible reports whether this package targets this system and runtime.
func (a *Apps) sourceCompatible(entry component.Entry) bool {
	if entry.OS != a.os || entry.Arch != a.arch || !entry.Compatible("", a.os, a.arch) {
		return false
	}
	return a.bundled == (entry.Desktop != nil)
}

// sourceProof reports whether a package carries the signed startup proof its
// kind requires. Non-desktop packages in a source checkout need no proof.
func (a *Apps) sourceProof(entry component.Entry) bool {
	return entry.Desktop == nil || entry.HasDesktopProof()
}

func packageDisplayName(entry component.Entry) string {
	var manifest struct {
		Service struct {
			DisplayName string `json:"displayName"`
		} `json:"service"`
	}
	if json.Unmarshal(entry.Manifest, &manifest) == nil {
		if name := strings.TrimSpace(manifest.Service.DisplayName); name != "" {
			return name
		}
	}
	return entry.ID
}

// resolveSource reads and verifies one source for planning and applying. It
// never trusts the URL or path alone: the signed entry is checked with the
// installation release key and must be usable on this system.
func (a *Apps) resolveSource(ctx context.Context, app, location string) (*resolvedSource, error) {
	return a.readSource(ctx, app, location, true)
}

// inspectSource validates one source without requiring it to be usable here,
// so the answer can say why it is not.
func (a *Apps) inspectSource(ctx context.Context, app, location string) (*resolvedSource, error) {
	return a.readSource(ctx, app, location, false)
}

func (a *Apps) readSource(ctx context.Context, app, location string, enforce bool) (*resolvedSource, error) {
	spec, err := parseSource(location)
	if err != nil {
		return nil, err
	}
	var signed component.SignedEntry
	switch spec.kind {
	case SourceLocalFile:
		raw, err := readBoundedRegular(spec.entryPath, maxEntryBytes)
		if err != nil {
			return nil, appdata.Refusal("The local package description is missing, unreadable or too large.")
		}
		if err := json.Unmarshal(raw, &signed); err != nil {
			return nil, appdata.Refusal("The local package description is damaged.")
		}
	case SourceHTTPSLink:
		raw, err := a.fetchSourceEntry(ctx, spec.entryURL)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &signed); err != nil {
			return nil, appdata.Refusal("The package description at that link is damaged.")
		}
	default:
		return nil, appdata.Refusal("That package source is not supported.")
	}
	if err := signed.Verify(string(a.key)); err != nil {
		return nil, &DetailError{Sentence: appdata.Refusal("This package is not signed with the right key, so it was refused."), Detail: errors.New("package signature does not verify")}
	}
	entry := signed.Entry
	if entry.Kind != component.KindApp || !repocontract.IsScenarioSlug(entry.ID) || app != "" && entry.ID != app {
		return nil, appdata.Refusal("That package is not for this app.")
	}
	if enforce {
		if entry.OS != a.os || entry.Arch != a.arch || !entry.Compatible("", a.os, a.arch) {
			return nil, appdata.Refusal("This package requires a different operating system or processor.")
		}
		if a.bundled != (entry.Desktop != nil) {
			return nil, appdata.Refusal("This package requires a different system or runtime.")
		}
		if entry.Desktop != nil && !entry.HasDesktopProof() {
			return nil, appdata.Refusal("This package does not carry a signed startup check for this system.")
		}
	}
	resolved := &resolvedSource{spec: spec, signed: signed, kind: spec.kind, fingerprint: spec.fingerprint, downloadSize: uint64(entry.Size)}
	switch spec.kind {
	case SourceLocalFile:
		info, err := os.Lstat(spec.archivePath)
		if err != nil || !info.Mode().IsRegular() || info.Size() != entry.Size || info.Mode()&os.ModeSymlink != 0 {
			return nil, appdata.Refusal("The local package archive is missing, changed or does not match its signed description.")
		}
		digest, err := binaryfetch.FileDigestContext(ctx, spec.archivePath)
		if err != nil || digest != entry.SHA256 {
			return nil, appdata.Refusal("The local package archive is missing, changed or does not match its signed description.")
		}
		if start, err := os.Lstat(filepath.Join(spec.stageDir, component.StartCheckFile)); err == nil {
			if !start.Mode().IsRegular() || start.Mode()&os.ModeSymlink != 0 {
				return nil, appdata.Refusal("The local package startup proof cannot be checked.")
			}
			if err := component.RequireStarted(spec.stageDir, entry); err != nil {
				return nil, appdata.Refusal("The local package startup proof does not match its signed description.")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, appdata.Refusal("The local package startup proof cannot be checked.")
		}
		resolved.archivePath, resolved.stageDir = spec.archivePath, spec.stageDir
	case SourceHTTPSLink:
		u, err := url.Parse(entry.ArtifactURL)
		if err != nil || checkHTTPSURL(u) != nil {
			return nil, appdata.Refusal("The package's download address is not a safe HTTPS link.")
		}
		resolved.archiveURL = u.String()
	}
	return resolved, nil
}

func readBoundedRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() < 1 || info.Size() > limit {
		return nil, errors.New("not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, errors.New("cannot read the whole file")
	}
	return raw, nil
}

// sourceHTTP enforces HTTPS on redirects too. Errors from the HTTP stack can
// contain the private URL, so callers turn them into fixed sentences.
func (a *Apps) sourceHTTP(timeout time.Duration) *http.Client {
	client := &http.Client{Timeout: timeout}
	if a.http != nil {
		copied := *a.http
		client = &copied
		if client.Timeout == 0 || client.Timeout < timeout {
			client.Timeout = timeout
		}
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return checkHTTPSURL(req.URL)
	}
	return client
}

func (a *Apps) fetchSourceEntry(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || checkHTTPSURL(u) != nil {
		return nil, appdata.Refusal("The package source must be an HTTPS link without credentials or a fragment.")
	}
	ctx, cancel := context.WithTimeout(ctx, entryTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, appdata.Refusal("The package source link cannot be used.")
	}
	response, err := a.sourceHTTP(entryTimeout).Do(request)
	if err != nil {
		return nil, appdata.Refusal("The package source could not be reached. Check the link or connect and try again.")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, appdata.Refusal("The package source does not have this package right now.")
	}
	if response.ContentLength > maxEntryBytes {
		return nil, appdata.Refusal("The package description at that link is too large.")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxEntryBytes+1))
	if err != nil || len(raw) > maxEntryBytes {
		return nil, appdata.Refusal("The package description at that link could not be read whole.")
	}
	return raw, nil
}

func (f folder) provenanceFor(p *placed) (sourceRecord, error) {
	record := sourceRecord{SchemaVersion: sourceRecordVersion, Kind: SourceOfficial, Release: p.ID, EntrySHA256: p.entry.SHA256}
	raw, err := readSmall(f.path(p.ID + sourceSuffix))
	if errors.Is(err, os.ErrNotExist) {
		return record, nil // Releases installed before source records were added are official.
	}
	if err != nil {
		return sourceRecord{}, errors.New("its source record cannot be read")
	}
	var stored sourceRecord
	if json.Unmarshal(raw, &stored) != nil || stored.SchemaVersion != sourceRecordVersion || stored.Release != p.ID || stored.EntrySHA256 != p.entry.SHA256 {
		return sourceRecord{}, errors.New("its source record cannot be verified")
	}
	switch stored.Kind {
	case SourceOfficial:
		if stored.Fingerprint != "" {
			return sourceRecord{}, errors.New("its source record is invalid")
		}
	case SourceLocalFile, SourceHTTPSLink:
		if !validSourceFingerprint(stored.Fingerprint) {
			return sourceRecord{}, errors.New("its source record is invalid")
		}
	default:
		return sourceRecord{}, errors.New("its source record is invalid")
	}
	return stored, nil
}

func (f folder) writeProvenance(id string, rec sourceRecord) error {
	rec.SchemaVersion, rec.Release = sourceRecordVersion, id
	return writeJSON(f.path(id+sourceSuffix), rec)
}

// InspectSource validates one local file or HTTPS link without changing the
// computer or returning the private location. An empty app learns the app from
// the signed package.
func (a *Apps) InspectSource(ctx context.Context, app, location string) (SourcePackage, error) {
	if app != "" && !repocontract.IsScenarioSlug(app) {
		return SourcePackage{}, appdata.Refusal("That is not the id of an app.")
	}
	resolved, err := a.inspectSource(ctx, app, location)
	if err != nil {
		return SourcePackage{}, err
	}
	entry := resolved.signed.Entry
	released, err := entry.Released()
	if err != nil {
		return SourcePackage{}, appdata.Refusal("This package has no valid release time.")
	}
	installed, canUpdate, err := a.sourceInstallState(entry.ID, entry.Publisher, entry.Release(), released)
	if err != nil {
		return SourcePackage{}, err
	}
	return SourcePackage{AppID: entry.ID, Name: packageDisplayName(entry), Publisher: entry.Publisher, Version: entry.Version,
		Kind: resolved.kind, Fingerprint: resolved.fingerprint, ReleasedAt: released,
		DownloadBytes: uint64(entry.Size), ExpandedBytes: uint64(entry.ExpandedBytes),
		Compatible: a.sourceCompatible(entry), Proof: a.sourceProof(entry),
		Installed: installed, CanUpdate: canUpdate}, nil
}

// sourceInstallState says whether this app is here and whether the source may
// update it: third-party packages update only from the same publisher, and
// official or bundled apps update only from the official list.
func (a *Apps) sourceInstallState(app, publisher, releaseID string, released time.Time) (installed, canUpdate bool, err error) {
	location, err := a.contract.LocateApp(a.root, a.home, app)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, false, nil
		}
		return false, false, err
	}
	if location.Origin == "" {
		return false, false, nil
	}
	if location.Origin != repocontract.AppAdded {
		return true, false, nil
	}
	f := a.folderOf(app)
	pointer, found, err := f.pointer()
	if err != nil {
		return false, false, err
	}
	if !found || pointer.Current == "" {
		return true, false, nil
	}
	release, err := f.release(pointer.Current)
	if err != nil {
		return false, false, err
	}
	record, err := f.provenanceFor(release)
	if err != nil {
		return false, false, err
	}
	if record.Kind == "" || record.Kind == SourceOfficial {
		return true, false, nil
	}
	return true, release.Publisher == publisher && release.ID != releaseID && released.After(release.ReleasedAt), nil
}

// Provenance reads the installed release's recorded origin. A missing record
// on an older installation means the official catalog.
func (a *Apps) Provenance(ctx context.Context, app string) (Provenance, error) {
	if !repocontract.IsScenarioSlug(app) {
		return Provenance{}, appdata.Refusal("That is not the id of an app.")
	}
	result := Provenance{App: app}
	f := a.folderOf(app)
	pointer, found, err := f.pointer()
	if err != nil {
		return result, err
	}
	if !found || pointer.Current == "" {
		return result, nil
	}
	release, err := f.release(pointer.Current)
	if err != nil {
		return result, err
	}
	record, err := f.provenanceFor(release)
	if err != nil {
		return result, err
	}
	result.Installed, result.Kind, result.Fingerprint = true, record.Kind, record.Fingerprint
	result.Publisher, result.Version, result.ReleaseID = release.Publisher, release.Version, release.ID
	return result, nil
}

// configureSource replaces the official offer in a view with the verified
// package from wish.Source. It is only for adding or updating an added app.
func (a *Apps) configureSource(ctx context.Context, v *view, wish Wish) error {
	if wish.Action == ActionAdd && v.Origin != "" {
		return nil // planAdd gives the ordinary already-here answer.
	}
	if wish.Action == ActionUpdate {
		if v.Origin == "" {
			return nil // planUpdate gives the ordinary not-on-this-computer answer.
		}
		if v.Origin != repocontract.AppAdded || v.installed == nil || v.installed.SourceKind == "" || v.installed.SourceKind == SourceOfficial {
			return appdata.Refusal("This app came from the official app list. It updates from that list, not from a separate source.")
		}
	}
	resolved, err := a.resolveSource(ctx, wish.App, wish.Source)
	if err != nil {
		return err
	}
	entry := resolved.signed.Entry
	released, err := entry.Released()
	if err != nil {
		return appdata.Refusal("This package has no valid release time.")
	}
	v.source = resolved
	v.signed = &resolved.signed
	v.Offered = &Release{ID: entry.Release(), Version: entry.Version, Publisher: entry.Publisher,
		ReleasedAt: released, DownloadBytes: uint64(entry.Size), ArchiveBytes: uint64(entry.Size),
		ExpandedBytes: uint64(entry.ExpandedBytes), Entries: uint64(entry.Entries),
		Qualified: entry.Desktop == nil || entry.HasDesktopProof(), SourceKind: resolved.kind, SourceFingerprint: resolved.fingerprint}
	v.OfferDigest = entry.SHA256
	v.Publisher = entry.Publisher
	if v.Name == "" {
		v.Name = packageDisplayName(entry)
	}
	if wish.Action == ActionUpdate {
		v.Update = a.sourceUpdateState(*v)
	} else {
		v.Update = UpdateNone
	}
	return nil
}

func (a *Apps) sourceUpdateState(v view) UpdateState {
	if v.installed == nil || v.Origin == "" {
		return UpdateNone
	}
	if v.installed.Publisher != v.Offered.Publisher {
		return UpdateOtherPublisher
	}
	if v.installed.ID == v.Offered.ID || !v.Offered.ReleasedAt.After(v.installed.ReleasedAt) {
		return UpdateCurrent
	}
	if v.ChangedFileCount > 0 {
		return UpdateChangedHere
	}
	return UpdateAvailable
}

func (v view) sourceWords() string {
	switch v.source.kind {
	case SourceLocalFile:
		return "a local file"
	case SourceHTTPSLink:
		return "a secure link"
	}
	return "a separate source"
}

func sourceKindOf(v view) SourceKind {
	if v.source != nil {
		return v.source.kind
	}
	if v.installed != nil {
		return v.installed.SourceKind
	}
	return ""
}

func sourceFingerprintOf(v view) string {
	if v.source != nil {
		return v.source.fingerprint
	}
	if v.installed != nil {
		return v.installed.SourceFingerprint
	}
	return ""
}

func sourceSignedDigestOf(v view) string {
	if v.source == nil {
		return ""
	}
	raw, err := json.Marshal(v.source.signed)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (v view) offeredPublisher() string {
	if v.Offered != nil && v.Offered.Publisher != "" {
		return v.Offered.Publisher
	}
	if v.listed != nil {
		return v.listed.GetPublisher()
	}
	return ""
}

func (c *change) copySourceArchive(ctx context.Context, archive string) error {
	info, err := os.Lstat(c.source.archivePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != int64(c.source.downloadSize) {
		return &DetailError{Sentence: appdata.Refusal("The local package archive changed or is unavailable."), Detail: errors.New("local source archive differs from its signed size")}
	}
	in, err := os.Open(c.source.archivePath)
	if err != nil {
		return &DetailError{Sentence: appdata.Refusal("The local package archive cannot be read."), Detail: errors.New("open local source archive")}
	}
	defer in.Close()
	out, err := os.OpenFile(archive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, copyErr := io.CopyN(out, in, int64(c.source.downloadSize))
	if copyErr == nil {
		var extra [1]byte
		var got int
		got, copyErr = in.Read(extra[:])
		if got != 0 {
			copyErr = errors.New("local source archive grew")
		} else if copyErr == io.EOF {
			copyErr = nil
		}
	}
	err = errors.Join(copyErr, out.Sync(), out.Close())
	if err != nil || uint64(n) != c.source.downloadSize {
		detail := errors.New("local source archive copy failed")
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			detail = errors.Join(detail, pathErr.Err)
		} else if err != nil {
			detail = errors.Join(detail, err)
		}
		return &DetailError{Sentence: appdata.Refusal("The local package archive changed or could not be copied."), Detail: detail}
	}
	return ctx.Err()
}

func (c *change) downloadSourceArchive(ctx context.Context, archive string) error {
	u, err := url.Parse(c.source.archiveURL)
	if err != nil || checkHTTPSURL(u) != nil {
		return appdata.Refusal("The package's download address is not a safe HTTPS link.")
	}
	size := int64(c.source.downloadSize)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return appdata.Refusal("The package's download link cannot be used.")
	}
	response, err := c.sourceHTTP(10 * time.Minute).Do(request)
	if err != nil {
		return &DetailError{Sentence: appdata.Refusal("The package source could not be reached. Check the link or connect and try again."), Detail: errors.New("package download request failed")}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &DetailError{Sentence: appdata.Refusal("The package source does not have this package right now."), Detail: errors.New("package download was not served")}
	}
	if response.ContentLength >= 0 && response.ContentLength != size {
		return appdata.Refusal("The package download size does not match its signed description.")
	}
	out, err := os.OpenFile(archive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, copyErr := io.CopyN(out, response.Body, size)
	if copyErr == nil {
		var extra [1]byte
		var got int
		got, copyErr = response.Body.Read(extra[:])
		if got != 0 {
			copyErr = errors.New("download exceeded signed size")
		} else if copyErr == io.EOF {
			copyErr = nil
		}
	}
	err = errors.Join(copyErr, out.Sync(), out.Close())
	if err != nil || n != size {
		return &DetailError{Sentence: appdata.Refusal("The package did not download whole."), Detail: errors.Join(errors.New("package download failed"), err)}
	}
	return ctx.Err()
}
