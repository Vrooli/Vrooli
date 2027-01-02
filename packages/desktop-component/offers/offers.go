// Package offers owns the rules of the public list of apps: what a valid list
// is, which bytes its signature covers, and how a signature is checked. The
// website, the release key's owner and every computer that reads the list use
// this one definition.
package offers

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	repocontract "github.com/vrooli/repo-contract-go"
	desktopcomponent "github.com/vrooli/vrooli/packages/desktop-component"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/proto"
)

const (
	// MaxListBytes bounds an encoded list before it is read.
	MaxListBytes = 4 << 20
	maxApps      = 5000

	// signingDomain keeps a signed list from being taken for any other release
	// document signed with the same key, and the other way round.
	signingDomain = "vrooli.app-list.v1\n"
)

// ErrSignature means that the list was not signed with the expected key, or was
// changed after it was signed.
var ErrSignature = errors.New("app list signature is not valid")

var fingerprint = regexp.MustCompile(`^[a-f0-9]{64}$`)

// SigningBytes returns what the release key signs for an encoded list.
func SigningBytes(list []byte) []byte { return append([]byte(signingDomain), list...) }

// Decode reads and checks an encoded list. It does not check a signature.
func Decode(encoded []byte) (*listv1.AppList, error) {
	if len(encoded) == 0 || len(encoded) > MaxListBytes {
		return nil, fmt.Errorf("app list is empty or too large")
	}
	list := &listv1.AppList{}
	if err := proto.Unmarshal(encoded, list); err != nil {
		return nil, fmt.Errorf("read app list: %w", err)
	}
	return list, Validate(list)
}

// Verify checks the signature first and the content second, and returns the
// list only when both are good.
func Verify(signed *listv1.SignedAppList, publicKeyPEM []byte) (*listv1.AppList, error) {
	signature := signed.GetSignature()
	if signature == nil || len(signed.GetList()) == 0 || len(signed.GetList()) > MaxListBytes {
		return nil, ErrSignature
	}
	envelope := resourcedeployment.ReleaseSignature{SchemaVersion: signature.GetSchemaVersion(), KeyID: signature.GetKeyId(), Algorithm: signature.GetAlgorithm(), Signature: signature.GetSignature()}
	if err := resourcedeployment.VerifyReleaseSignature(SigningBytes(signed.GetList()), envelope, publicKeyPEM); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	return Decode(signed.GetList())
}

// Validate checks a list's own rules.
func Validate(list *listv1.AppList) error {
	if list.GetSequence() == 0 || !list.GetPublishedAt().IsValid() {
		return fmt.Errorf("app list has no sequence or publication time")
	}
	if len(list.GetApps()) > maxApps || len(list.GetWithdrawn()) > maxApps {
		return fmt.Errorf("app list is too long")
	}
	offered := make(map[string]struct{}, len(list.GetApps()))
	previous := ""
	for _, app := range list.GetApps() {
		if app.GetId() <= previous {
			return fmt.Errorf("app list is not sorted by id, or repeats %q", app.GetId())
		}
		previous = app.GetId()
		offered[previous] = struct{}{}
		if err := validateApp(app); err != nil {
			return fmt.Errorf("listed app %q: %w", app.GetId(), err)
		}
	}
	previous = ""
	for _, gone := range list.GetWithdrawn() {
		if !repocontract.IsScenarioSlug(gone.GetId()) || gone.GetId() <= previous || !gone.GetWithdrawnAt().IsValid() || !line(gone.GetReason(), 200, false) {
			return fmt.Errorf("withdrawn app %q is not valid", gone.GetId())
		}
		previous = gone.GetId()
		if _, both := offered[previous]; both {
			return fmt.Errorf("app %q is both offered and withdrawn", previous)
		}
	}
	return nil
}

func validateApp(app *listv1.ListedApp) error {
	if !repocontract.IsScenarioSlug(app.GetId()) {
		return fmt.Errorf("invalid id")
	}
	if !line(app.GetName(), 100, true) || !line(app.GetTagline(), 300, false) || !line(app.GetPublisher(), 100, true) {
		return fmt.Errorf("name, tagline or publisher is missing, too long or has control characters")
	}
	if app.GetIconUrl() != "" && !webAddress(app.GetIconUrl()) {
		return fmt.Errorf("invalid icon address")
	}
	if _, known := listv1.AppPrice_name[int32(app.GetPrice())]; !known || app.GetPrice() == listv1.AppPrice_APP_PRICE_UNSPECIFIED {
		return fmt.Errorf("no price word")
	}
	systems := map[string]struct{}{}
	for _, item := range app.GetPackages() {
		system := item.GetOs() + "/" + item.GetArch()
		if _, twice := systems[system]; twice || !KnownSystem(item.GetOs(), item.GetArch()) {
			return fmt.Errorf("unknown or repeated system %q", system)
		}
		systems[system] = struct{}{}
		if item.GetVersion() == "" || !item.GetReleasedAt().IsValid() || !fingerprint.MatchString(item.GetSha256()) ||
			item.GetDownloadBytes() == 0 || item.GetDownloadBytes() > desktopcomponent.MaxPackageBytes || !webAddress(item.GetEntryUrl()) {
			return fmt.Errorf("incomplete package for %s", system)
		}
	}
	return nil
}

// EntryURL is where a site serves the signed description of one release. The
// fingerprint names the release, so the answer never changes.
func EntryURL(site, app, sha256 string) string {
	return strings.TrimRight(site, "/") + "/api/v1/apps/" + app + "/releases/" + sha256
}

// FileURL is where a site serves the package file of one release.
func FileURL(site, app, sha256 string) string { return EntryURL(site, app, sha256) + "/file" }

// SiteOf returns the site that a signed entry says it is served from.
func SiteOf(entry desktopcomponent.Entry) (string, error) {
	site, ok := strings.CutSuffix(entry.ArtifactURL, FileURL("", entry.ID, entry.SHA256))
	parsed, err := url.Parse(site)
	if !ok || err != nil || parsed.Path != "" || !webAddress(site) {
		return "", fmt.Errorf("the package of %q has an address that no site serves", entry.ID)
	}
	return site, nil
}

// MatchesEntry checks that a package's signed description is the one the list
// speaks of. Both are signed, so a difference means they belong to different
// releases.
func MatchesEntry(app *listv1.ListedApp, item *listv1.AppPackage, entry desktopcomponent.Entry) error {
	released, err := entry.Released()
	if err != nil {
		return err
	}
	if entry.Kind != desktopcomponent.KindApp || entry.ID != app.GetId() || entry.Publisher != app.GetPublisher() ||
		entry.OS != item.GetOs() || entry.Arch != item.GetArch() || entry.Version != item.GetVersion() ||
		entry.SHA256 != item.GetSha256() || uint64(entry.Size) != item.GetDownloadBytes() || !released.Equal(item.GetReleasedAt().AsTime().Truncate(time.Second)) {
		return fmt.Errorf("the package for %q is not the one on the list", app.GetId())
	}
	return nil
}

func line(value string, limit int, required bool) bool {
	if required && strings.TrimSpace(value) == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > limit {
		return false
	}
	return !strings.ContainsFunc(value, func(char rune) bool { return char < 0x20 || char == 0x7f })
}

// webAddress accepts https, and http only for this computer, which tests use.
func webAddress(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || len(value) > 2000 {
		return false
	}
	host := parsed.Hostname()
	return parsed.Scheme == "https" || parsed.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")
}

// KnownSystem reports whether a desktop target is accepted by signed app lists.
func KnownSystem(osName, arch string) bool {
	return (osName == "linux" || osName == "darwin" || osName == "windows") && (arch == "amd64" || arch == "arm64")
}
