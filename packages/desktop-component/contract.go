// Package desktopcomponent owns the one signed package format for code that is
// added after Vrooli itself: an optional component of a desktop app, and a full
// app. Release production, LPBS delivery and every installer verify a package
// against this one definition.
package desktopcomponent

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/platform-go/versionrange"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// Source is the release catalog a bundle trusts. The key is the public half of
// the release authority that signs component entries; a publisher such as LPBS
// only stores and serves signed entries and never holds signing material.
type Source struct {
	CatalogURL   string `json:"catalog_url"`
	PublicKeyPEM string `json:"public_key_pem"`
}

// Validate is the single producer/consumer check for a bundle's catalog source.
// Production catalogs must be HTTPS. Loopback HTTP is accepted so a staged
// catalog or signed fixture can be exercised without weakening the trust root.
func (s Source) Validate() error {
	if strings.TrimSpace(s.CatalogURL) == "" || strings.TrimSpace(s.PublicKeyPEM) == "" {
		return fmt.Errorf("component source requires catalog_url and public_key_pem")
	}
	u, err := url.Parse(s.CatalogURL)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("invalid component catalog URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopbackHostname(u.Hostname())) {
		return fmt.Errorf("component catalog URL must use https")
	}
	block, _ := pem.Decode([]byte(s.PublicKeyPEM))
	if block == nil || block.Type != "PUBLIC KEY" {
		return fmt.Errorf("component catalog public key must be a PEM PUBLIC KEY")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse component catalog public key: %w", err)
	}
	if _, ok := parsed.(*rsa.PublicKey); !ok {
		return fmt.Errorf("component catalog public key must be RSA")
	}
	return nil
}

func loopbackHostname(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Entry kinds. An empty kind is a component, which is what every entry signed
// before full apps existed says.
const (
	KindComponent = ""
	KindApp       = "app"
)

// State classes say where a package keeps what a person made with it.
const (
	StateStateless  = "stateless"   // It keeps nothing.
	StateOwnStorage = "own-storage" // In its own Vrooli storage, never in the package.
)

// MaxPackageBytes bounds a package file and, separately, what it unpacks to.
const MaxPackageBytes = 2 << 30

type Entry struct {
	SchemaVersion int             `json:"schema_version"`
	Kind          string          `json:"kind,omitempty"`
	ID            string          `json:"id"`
	Owner         string          `json:"owner"`
	Slice         string          `json:"slice,omitempty"`
	Version       string          `json:"version"`
	OS            string          `json:"os"`
	Arch          string          `json:"arch"`
	HostRange     string          `json:"host_range"`
	Provides      []Feature       `json:"provides"`
	StateClass    string          `json:"state_class"`
	StandaloneURL string          `json:"standalone_url,omitempty"`
	License       string          `json:"license"`
	ArtifactURL   string          `json:"artifact_url"`
	SHA256        string          `json:"sha256"`
	TreeSHA256    string          `json:"tree_sha256"`
	Size          int64           `json:"size"`
	Manifest      json.RawMessage `json:"manifest"`
	// Publisher and ReleasedAt are facts of an app. Two apps with the same id
	// from different publishers never replace each other, and the release time
	// decides which of two releases is newer. Version numbers cannot.
	Publisher  string `json:"publisher,omitempty"`
	ReleasedAt string `json:"released_at,omitempty"`
	// App packages carry the measured logical footprint. Omission preserves
	// the signatures of older packages, whose expanded size is unknown.
	ExpandedBytes int64 `json:"expanded_bytes,omitempty"`
	Entries       int64 `json:"entries,omitempty"`
	// File names imply their parents. An empty leaf has no file to carry
	// its name, so sign those names explicitly for installed recovery.
	EmptyDirectories []string       `json:"empty_directories,omitempty"`
	Desktop          *DesktopLaunch `json:"desktop,omitempty"`
	// Startup is covered by the release signature, so an installed package
	// still has its exact startup evidence after the catalog is upgraded.
	Startup *StartCheck `json:"startup,omitempty"`
}

type Feature struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	Port    string `json:"port"`
}

type SignedEntry struct {
	Entry     Entry                               `json:"entry"`
	Signature resourcedeployment.ReleaseSignature `json:"signature"`
}

var (
	identifier = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)
	digest     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func ValidID(value string) bool {
	return identifier.MatchString(value) && filepath.IsLocal(value) && !strings.Contains(value, "..")
}

// CanonicalBytes is the producer/consumer signing contract. Object member order
// and whitespace in the nested service manifest are not release facts: LPBS's
// JSONB catalog may normalize both. Sort those objects recursively, preserving
// array order and JSON numbers, before encoding the fixed entry fields.
func (e Entry) CanonicalBytes() ([]byte, error) {
	return e.validatedBytes(true)
}

// ValidateStagedApp validates an unsigned package before a release address
// has been chosen. The public signing path still requires an artifact URL.
func (e Entry) ValidateStagedApp() error {
	if e.Kind != KindApp {
		return fmt.Errorf("expected a complete app package")
	}
	_, err := e.validatedBytes(false)
	return err
}

func (e Entry) validatedBytes(requireURL bool) ([]byte, error) {
	if e.SchemaVersion != 1 || !ValidID(e.ID) || !ValidID(e.Owner) || (e.Slice != "" && !ValidID(e.Slice)) {
		return nil, fmt.Errorf("invalid component identity")
	}
	if e.Version == "" || (!digest.MatchString(e.SHA256) || !digest.MatchString(e.TreeSHA256)) || e.Size <= 0 || e.Size > MaxPackageBytes {
		return nil, fmt.Errorf("invalid component release bounds")
	}
	if e.OS != "linux" && e.OS != "darwin" && e.OS != "windows" {
		return nil, fmt.Errorf("unsupported component OS")
	}
	if e.Arch != "amd64" && e.Arch != "arm64" {
		return nil, fmt.Errorf("unsupported component architecture")
	}
	if err := e.validateKind(); err != nil {
		return nil, err
	}
	for _, raw := range []string{e.ArtifactURL, e.StandaloneURL} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"))) {
			return nil, fmt.Errorf("invalid component URL")
		}
	}
	if requireURL && e.ArtifactURL == "" || e.License == "" || !json.Valid(e.Manifest) {
		return nil, fmt.Errorf("incomplete component metadata")
	}
	var serviceManifest any
	decoder := json.NewDecoder(bytes.NewReader(e.Manifest))
	decoder.UseNumber()
	if err := decoder.Decode(&serviceManifest); err != nil {
		return nil, fmt.Errorf("invalid component service manifest: %w", err)
	}
	var err error
	e.Manifest, err = json.Marshal(serviceManifest)
	if err != nil {
		return nil, err
	}
	return json.Marshal(e)
}

func (e Entry) validateKind() error {
	switch e.Kind {
	case KindComponent:
		if e.Desktop != nil || e.Startup != nil || e.ExpandedBytes != 0 || e.Entries != 0 || len(e.EmptyDirectories) > 0 {
			return fmt.Errorf("a component cannot claim an app launch or footprint")
		}
		if e.StateClass != StateStateless {
			return fmt.Errorf("stateful standalone components require their own governed data contract")
		}
		if strings.TrimSpace(e.HostRange) == "" || e.Publisher != "" || e.ReleasedAt != "" {
			return fmt.Errorf("invalid component release bounds")
		}
		if len(e.Provides) == 0 || !json.Valid(e.Manifest) {
			return fmt.Errorf("incomplete component metadata")
		}
		return e.ValidateFeatures()
	case KindApp:
		return e.validateApp()
	default:
		return fmt.Errorf("unknown package kind %q", e.Kind)
	}
}

// ValidateFeatures binds each exported feature to this release's own projected
// service and declared port. Producers, signature admission, and stored-install
// admission share this check; it must run before fetching or merging a component.
// Decode only the fields used here so unknown manifest fields remain signed facts.
func (e Entry) ValidateFeatures() error {
	var manifest struct {
		App struct {
			Scenario string `json:"scenario"`
			Version  string `json:"version"`
		} `json:"app"`
		Services []struct {
			ID    string `json:"id"`
			Ports struct {
				Requested []struct {
					Name string `json:"name"`
				} `json:"requested"`
			} `json:"ports"`
			Health struct {
				Type     string   `json:"type"`
				PortName string   `json:"port_name"`
				Path     string   `json:"path"`
				Command  []string `json:"command"`
			} `json:"health"`
			Readiness struct {
				Type     string `json:"type"`
				PortName string `json:"port_name"`
				Pattern  string `json:"pattern"`
			} `json:"readiness"`
			LogDir string `json:"log_dir"`
		} `json:"services"`
	}
	if err := json.Unmarshal(e.Manifest, &manifest); err != nil {
		return fmt.Errorf("invalid component service manifest: %w", err)
	}
	if !ValidID(e.Owner) || manifest.App.Scenario != e.Owner || manifest.App.Version != e.Version {
		return fmt.Errorf("component owner/version does not match its service manifest")
	}
	services := map[string]int{}
	for i, service := range manifest.Services {
		if !ValidID(service.ID) || !strings.HasPrefix(service.ID, e.Owner+"--") {
			return fmt.Errorf("component service %q is outside its owner's projected graph", service.ID)
		}
		if _, found := services[service.ID]; found {
			return fmt.Errorf("ambiguous component service %q", service.ID)
		}
		services[service.ID] = i
	}
	seen := map[string]bool{}
	if len(e.Provides) == 0 {
		return fmt.Errorf("component requires exported features")
	}
	for _, feature := range e.Provides {
		if !ValidID(feature.ID) || !ValidID(feature.Service) || !ValidID(feature.Port) || seen[feature.ID] {
			return fmt.Errorf("invalid or ambiguous component feature")
		}
		seen[feature.ID] = true
		i, found := services[feature.Service]
		if !found {
			return fmt.Errorf("component feature %q selects a service outside its projected graph", feature.ID)
		}
		service := manifest.Services[i]
		ports := map[string]bool{}
		for _, port := range service.Ports.Requested {
			if !ValidID(port.Name) || ports[port.Name] {
				return fmt.Errorf("invalid or ambiguous component service port")
			}
			ports[port.Name] = true
		}
		if !ports[feature.Port] {
			return fmt.Errorf("component feature %q selects an undeclared service port", feature.ID)
		}
		usablePattern := func(pattern string) bool {
			_, err := regexp.Compile(pattern)
			return pattern != "" && service.LogDir != "" && err == nil
		}
		healthOK := false
		switch service.Health.Type {
		case "http", "tcp":
			healthOK = ports[service.Health.PortName]
		case "command":
			healthOK = len(service.Health.Command) > 0 && strings.TrimSpace(service.Health.Command[0]) != ""
		case "log_match":
			healthOK = usablePattern(service.Health.Path)
		}
		readinessOK := false
		switch service.Readiness.Type {
		case "health_success", "dependencies_ready":
			readinessOK = true
		case "port_open":
			readinessOK = ports[service.Readiness.PortName]
		case "log_match":
			readinessOK = usablePattern(service.Readiness.Pattern)
		}
		if !healthOK || !readinessOK {
			return fmt.Errorf("component feature %q requires usable service health and readiness", feature.ID)
		}
	}
	return nil
}

func (e SignedEntry) Verify(publicKeyPEM string) error {
	canonical, err := e.Entry.CanonicalBytes()
	if err != nil {
		return err
	}
	return resourcedeployment.VerifyReleaseSignature(canonical, e.Signature, []byte(publicKeyPEM))
}

// Compatible reports whether the package runs on this system and host version.
// An app without a host range runs on every Vrooli version.
func (e Entry) Compatible(version, osName, arch string) bool {
	if e.OS != osName || e.Arch != arch {
		return false
	}
	return e.Kind == KindApp && e.HostRange == "" || versionrange.Satisfies(version, e.HostRange)
}
