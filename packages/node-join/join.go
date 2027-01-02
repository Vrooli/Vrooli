// Package nodejoin owns the canonical copyable machine-side Bridge node join
// contract: OS target spelling, setup-profile resolution, control-plane URL
// normalization, shell escaping, and the exact install/join commands.
//
// Bridge readiness (API, CLI, and UI) renders commands from this package
// instead of each surface carrying its own builder, so adding a profile alias
// or changing an install flag cannot make two surfaces disagree.
package nodejoin

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/vrooli/platform-go/nodestate"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"golang.org/x/mod/semver"
)

// SchemaVersion is the wire schema version of the resolved join-command
// response shared with Bridge readiness clients.
const SchemaVersion = "v1"

// DefaultInstallBaseURL is the canonical install-script base. Bridge overrides
// it for forks/self-hosted control planes through VROOLI_GITHUB_REPOSITORY or
// an explicit readiness install base.
const DefaultInstallBaseURL = "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install"

// DefaultProfile is what a joining computer is set up for when nobody chooses:
// to run apps, so that the first computer can do everything with it. The minimal
// profile only connects it.
const DefaultProfile = setupcontract.ProfileProduction

// Target is the machine-side host family used to pick the bootstrap wrapper.
type Target string

const (
	TargetUnix    Target = "unix"
	TargetWindows Target = "windows"
)

// ParseTarget normalizes operator-facing OS spellings. An empty value means
// the default Unix/POSIX caller.
func ParseTarget(raw string) (Target, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "unix", "linux", "macos", "darwin":
		return TargetUnix, nil
	case "windows", "win":
		return TargetWindows, nil
	default:
		return "", fmt.Errorf("os must be unix or windows (got %q)", strings.TrimSpace(raw))
	}
}

// Request is the input to one copyable machine-side join render. PairingCode
// is optional; when present it is placed only in an environment assignment,
// never in the join argv.
//
// InstallBaseURL is where the joining machine fetches the bootstrap wrapper and
// installer script. ReleaseBaseURL is where the installer fetches the signed
// release media (manifest, signature, binaries). Both default to the public
// repository, but a self-hosted controller serves them from its own origin so a
// private or working-tree control plane can connect a machine without depending
// on a foreign release.
type Request struct {
	ControlPlaneURL string `json:"endpoint,omitempty"`
	NodeName        string `json:"name,omitempty"`
	Profile         string `json:"profile,omitempty"`
	Limit           string `json:"limit,omitempty"`
	ReleaseVersion  string `json:"release_version,omitempty"`
	InstallBaseURL  string `json:"install_base,omitempty"`
	ReleaseBaseURL  string `json:"release_base,omitempty"`
	PairingCode     string `json:"pairing_code,omitempty"`
}

// Commands holds both machine-side wrappers for one resolved request. Callers
// pick the target they are instructing; pairing-code surfaces show both.
type Commands struct {
	Unix    string `json:"unix"`
	Windows string `json:"windows"`
}

// Resolved is the canonical output of resolving a join request against the
// shared setup-profile registry and control-plane URL rules.
type Resolved struct {
	Version         string   `json:"version"`
	ControlPlaneURL string   `json:"control_plane_url"`
	Profile         string   `json:"profile"`
	Limit           string   `json:"limit,omitempty"`
	ReleaseVersion  string   `json:"release_version,omitempty"`
	InstallBaseURL  string   `json:"install_base_url"`
	ReleaseBaseURL  string   `json:"release_base_url,omitempty"`
	Commands        Commands `json:"commands"`
}

// Command returns the resolved wrapper for target.
func (r Resolved) Command(target Target) string {
	if target == TargetWindows {
		return r.Commands.Windows
	}
	return r.Commands.Unix
}

// PrivateLANTLSPort is the Bridge LAN listener port whose private HTTPS
// identity is bound to the approved controller key.
const PrivateLANTLSPort = "18767"

// PrivateLANTLSEndpoint reports whether raw is the direct private-listener
// endpoint shape that requires Bridge LAN TLS: https on port 18767 with a
// literal private or loopback IP, no credentials, path, query or fragment.
// Ordinary links (plain HTTP, hostnames, other ports, public addresses) are
// left on their existing transport and are never upgraded.
func PrivateLANTLSEndpoint(raw string) bool {
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(value)
	if err != nil || strings.ToLower(parsed.Scheme) != "https" || parsed.User != nil ||
		parsed.Port() != PrivateLANTLSPort || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return false
	}
	addr, err := netip.ParseAddr(parsed.Hostname())
	return err == nil && addr.Zone() == "" && (addr.IsPrivate() || addr.IsLoopback())
}

// PrivateInvitationURL upgrades only the scheme of a direct LAN address.
// Callers must confirm that the issuing controller serves private HTTPS.
func PrivateInvitationURL(endpoint string) (string, bool) {
	candidate := strings.TrimSpace(endpoint)
	if rest, http := strings.CutPrefix(candidate, "http://"); http {
		candidate = "https://" + rest
	}
	if !PrivateLANTLSEndpoint(candidate) {
		return "", false
	}
	return candidate, true
}

// NormalizeControlPlaneURL requires an absolute HTTP(S) base URL without
// embedded credentials or query/fragment components. A base path is allowed
// for reverse-proxied control planes. The trailing slash is normalized so the
// persisted intent, health probe, and rendered command agree on one spelling.
func NormalizeControlPlaneURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("control-plane URL is required")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("invalid control-plane URL %q: %v", raw, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid control-plane URL %q (expected http:// or https://)", raw)
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return "", fmt.Errorf("invalid control-plane URL %q (host is required)", raw)
	}
	if parsed.User != nil {
		return "", errors.New("control-plane URL must not embed credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("control-plane URL must not include a query or fragment")
	}
	return strings.TrimRight(value, "/"), nil
}

// NormalizeInstallBaseURL resets blank input to the canonical base and removes
// trailing slashes so asset URLs are not doubled.
func NormalizeInstallBaseURL(raw string) string {
	base := strings.TrimSpace(raw)
	if base == "" {
		base = DefaultInstallBaseURL
	}
	return strings.TrimRight(base, "/")
}

// sameHost reports whether two absolute URLs name the same host, ignoring the
// scheme and any port. It is used to let the control plane serve its own
// release over plain HTTP while refusing a foreign cleartext origin.
func sameHost(a, b string) bool {
	left, leftErr := url.Parse(strings.TrimSpace(a))
	right, rightErr := url.Parse(strings.TrimSpace(b))
	if leftErr != nil || rightErr != nil {
		return false
	}
	leftHost, rightHost := strings.ToLower(left.Hostname()), strings.ToLower(right.Hostname())
	return leftHost != "" && leftHost == rightHost
}

// FixedReleaseTag excludes channels, branch names and shorthand versions.
func FixedReleaseTag(tag string) bool {
	return tag != "" && semver.Canonical(tag) == tag
}

// Resolve validates one request against the shared setup-profile registry and
// renders both copyable machine-side wrappers.
func Resolve(req Request) (Resolved, error) {
	endpoint, err := NormalizeControlPlaneURL(req.ControlPlaneURL)
	if err != nil {
		return Resolved{}, err
	}
	profileName := strings.TrimSpace(req.Profile)
	if profileName == "" {
		profileName = DefaultProfile
	}
	profile, err := setupcontract.Resolve(profileName)
	if err != nil {
		return Resolved{}, fmt.Errorf("setup profile: %w", err)
	}
	limit := strings.TrimSpace(req.Limit)
	if req.Limit != "" && !slices.Contains(nodestate.Levels(), limit) {
		return Resolved{}, fmt.Errorf("limit must be one of %s", strings.Join(nodestate.Levels(), ", "))
	}
	base := NormalizeInstallBaseURL(req.InstallBaseURL)
	if tag := req.ReleaseVersion; tag != "" {
		// Both wrappers and the installer come from the requested tag. Never
		// combine a fixed release with scripts from a moving branch.
		if !FixedReleaseTag(tag) {
			return Resolved{}, errors.New("release_version must be a fixed release tag such as v1.2.3")
		}
		if _, err := NormalizeControlPlaneURL(base); err != nil || !strings.HasPrefix(base, "https://") {
			return Resolved{}, errors.New("a fixed release requires an HTTPS installer address without credentials")
		}
		if prefix, ok := strings.CutSuffix(base, "/main/install"); ok {
			base = prefix + "/" + tag + "/install"
		}
		if !strings.HasSuffix(base, "/"+tag+"/install") {
			return Resolved{}, errors.New("install_base must match the requested release tag")
		}
	}
	nodeName := strings.TrimSpace(req.NodeName)
	code := req.PairingCode
	if strings.TrimSpace(code) == "" {
		code = ""
	}
	releaseBase := strings.TrimSpace(req.ReleaseBaseURL)
	if releaseBase != "" {
		normalized, err := NormalizeControlPlaneURL(releaseBase)
		if err != nil {
			return Resolved{}, fmt.Errorf("release_base: %w", err)
		}
		// A release served by the control plane itself may ride its own HTTP
		// origin on a trusted LAN. Any other origin must be HTTPS: an off-box
		// cleartext release is never accepted.
		if !strings.HasPrefix(normalized, "https://") && !sameHost(normalized, endpoint) {
			return Resolved{}, errors.New("release_base requires HTTPS unless the control plane serves it on its own address")
		}
		releaseBase = normalized
	}
	resolved := Resolved{
		Version:         SchemaVersion,
		ControlPlaneURL: endpoint,
		Profile:         profile.Name,
		Limit:           limit,
		ReleaseVersion:  req.ReleaseVersion,
		InstallBaseURL:  base,
		ReleaseBaseURL:  releaseBase,
	}
	resolved.Commands.Unix = resolved.unixJoinCommand(nodeName, code)
	resolved.Commands.Windows = resolved.windowsJoinCommand(nodeName, code)
	return resolved, nil
}

// Matches verifies a readiness response against the requested setup. Bridge
// supplies its advertised endpoint and script origin when the caller omitted
// them. The complete command must agree, even if an old server ignores a flag.
func (r Resolved) Matches(req Request) bool {
	if req.ControlPlaneURL == "" {
		req.ControlPlaneURL = r.ControlPlaneURL
	}
	if req.InstallBaseURL == "" {
		req.InstallBaseURL = r.InstallBaseURL
	}
	if req.ReleaseBaseURL == "" {
		req.ReleaseBaseURL = r.ReleaseBaseURL
	}
	want, err := Resolve(req)
	return err == nil && r == want
}

func (r Resolved) unixJoinCommand(nodeName, pairingCode string) string {
	base := r.InstallBaseURL
	assignments := []string{"VROOLI_INSTALL_SCRIPT_URL=" + posixQuote(base+"/install.sh")}
	if r.ReleaseVersion != "" {
		assignments = append(assignments, "VROOLI_VERSION="+posixQuote(r.ReleaseVersion))
	}
	if r.ReleaseBaseURL != "" {
		assignments = append(assignments, "VROOLI_RELEASE_BASE_URL="+posixQuote(r.ReleaseBaseURL))
	}
	if pairingCode != "" {
		assignments = append(assignments, "BRIDGE_PAIRING_CODE="+posixQuote(pairingCode))
	} else if r.Limit != "" {
		// A previous code in the shell must not bypass the word comparison.
		assignments = append(assignments, "BRIDGE_PAIRING_CODE=''")
	}
	args := []string{"--control-plane-url", posixQuote(r.ControlPlaneURL), "--profile", posixQuote(r.Profile)}
	if r.Limit != "" {
		args = append(args, "--limit", posixQuote(r.Limit))
	}
	if nodeName != "" {
		args = append(args, "--node-name", posixQuote(nodeName))
	}
	return "curl -fsSL " + shellToken(base+"/bridge-node.sh") + " | " + strings.Join(assignments, " ") + " sh -s -- " + strings.Join(args, " ")
}

func (r Resolved) windowsJoinCommand(nodeName, pairingCode string) string {
	base := r.InstallBaseURL
	assignments := []string{"$env:VROOLI_INSTALL_SCRIPT_URL = " + powershellQuote(base+"/install.ps1")}
	if pairingCode != "" {
		assignments = append(assignments, "$env:BRIDGE_PAIRING_CODE = "+powershellQuote(pairingCode))
	} else if r.Limit != "" {
		assignments = append(assignments, "if ($env:BRIDGE_PAIRING_CODE) { throw 'Open a clean PowerShell window to compare words.' }")
	}
	args := []string{"-ControlPlaneUrl", powershellQuote(r.ControlPlaneURL), "-Profile", powershellQuote(r.Profile)}
	if r.ReleaseVersion != "" {
		args = append(args, "-Version", powershellQuote(r.ReleaseVersion))
	}
	if r.ReleaseBaseURL != "" {
		args = append(args, "-ReleaseBaseUrl", powershellQuote(r.ReleaseBaseURL))
	}
	if r.Limit != "" {
		args = append(args, "-Limit", powershellQuote(r.Limit))
	}
	if nodeName != "" {
		args = append(args, "-NodeName", powershellQuote(nodeName))
	}
	return strings.Join(assignments, "; ") + "; irm " + powershellToken(base+"/bridge-node.ps1") + ` -ErrorAction Stop -OutFile "$env:TEMP\vrooli-bridge-node.ps1"; & "$env:TEMP\vrooli-bridge-node.ps1" ` + strings.Join(args, " ")
}

// CompleteConfirmation checks that a person can compare the request and all
// three words. Bridge remains responsible for verifying the actual words.
func CompleteConfirmation(requestID string, words []string) bool {
	return strings.TrimSpace(requestID) != "" && len(words) == 3 && !slices.ContainsFunc(words, func(word string) bool {
		return strings.TrimSpace(word) == ""
	})
}

// ApprovalCommand withholds the command until the joining computer and
// controller can display all three confirmation words.
func ApprovalCommand(requestID string, words []string) string {
	if !CompleteConfirmation(requestID, words) {
		return ""
	}
	parts := []string{"vrooli-bridge", "pair", "approve", shellToken(strings.TrimSpace(requestID)), "--preset", InventoryPreset}
	for _, word := range words {
		parts = append(parts, "--confirm", shellToken(strings.TrimSpace(word)))
	}
	return strings.Join(parts, " ")
}

func shellToken(value string) string {
	if value != "" && isShellSafeToken(value) {
		return value
	}
	return posixQuote(value)
}

func powershellToken(value string) string {
	if value != "" && isShellSafeToken(value) {
		return value
	}
	return powershellQuote(value)
}

func posixQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func isShellSafeToken(value string) bool {
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case strings.ContainsRune("_@%+=:,./-", r):
		default:
			return false
		}
	}
	return true
}
