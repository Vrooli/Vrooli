package browserclosure

import (
	"errors"
	"regexp"
)

// Evidence is the path-free portion of the verified desktop launch. Brokers
// attach it to closed managed sessions, never to external or personal tabs.
type Evidence struct {
	BundleVersion  string `json:"bundle_version"`
	BrowserVersion string `json:"browser_version"`
	ClosureSHA256  string `json:"closure_sha256"`
	Driver         string `json:"driver"`
	DriverVersion  string `json:"driver_version"`
	DriverSHA256   string `json:"driver_sha256,omitempty"`
	Source         string `json:"source"`
	Channel        string `json:"channel"`
}

const (
	desktopSource  = "verified-release"
	desktopChannel = "desktop"
)

func (launch Launch) Evidence() Evidence {
	id := launch.Identity
	return Evidence{
		BundleVersion: id.BundleVersion, BrowserVersion: id.BrowserVersion, ClosureSHA256: id.SHA256,
		Driver: id.Driver, DriverVersion: id.DriverVersion, DriverSHA256: launch.DriverSHA256,
		Source: desktopSource, Channel: desktopChannel,
	}
}

var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(\.[0-9]+)?$`)

// Validate checks the proof shape. Its authenticity comes from the
// authenticated, one-use session proof, never from event submission.
func (e Evidence) Validate() error {
	if e.Source != desktopSource || e.Channel != desktopChannel || e.Driver != "playwright-core" ||
		!releaseVersion.MatchString(e.BrowserVersion) || !releaseVersion.MatchString(e.DriverVersion) || !validDigest(e.DriverSHA256) {
		return errors.New("incomplete packaged browser evidence")
	}
	identity := NewRuntimeIdentity("chrome", e.BrowserVersion, e.Driver, e.DriverVersion, e.ClosureSHA256)
	if e.BundleVersion != identity.BundleVersion {
		return errors.New("browser identity disagrees with release")
	}
	return identity.Validate()
}
