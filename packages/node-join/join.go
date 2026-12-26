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
	"net/url"
	"strings"

	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// SchemaVersion is the wire schema version of the resolved join-command
// response shared with Bridge readiness clients.
const SchemaVersion = "v1"

// DefaultInstallBaseURL is the canonical install-script base. Bridge overrides
// it for forks/self-hosted control planes through VROOLI_GITHUB_REPOSITORY or
// an explicit readiness install base.
const DefaultInstallBaseURL = "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install"

// DefaultProfile is the low-resource posture used when no profile is named.
const DefaultProfile = setupcontract.ProfileMinimal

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
type Request struct {
	ControlPlaneURL string
	NodeName        string
	Profile         string
	InstallBaseURL  string
	PairingCode     string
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
	InstallBaseURL  string   `json:"install_base_url"`
	Commands        Commands `json:"commands"`
}

// Command returns the resolved wrapper for target.
func (r Resolved) Command(target Target) string {
	if target == TargetWindows {
		return r.Commands.Windows
	}
	return r.Commands.Unix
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
	nodeName := strings.TrimSpace(req.NodeName)
	base := NormalizeInstallBaseURL(req.InstallBaseURL)
	code := req.PairingCode
	if strings.TrimSpace(code) == "" {
		code = ""
	}
	return Resolved{
		Version:         SchemaVersion,
		ControlPlaneURL: endpoint,
		Profile:         profile.Name,
		InstallBaseURL:  base,
		Commands: Commands{
			Unix:    unixJoinCommand(endpoint, profile.Name, nodeName, base, code),
			Windows: windowsJoinCommand(endpoint, profile.Name, nodeName, base, code),
		},
	}, nil
}

func unixJoinCommand(endpoint, profile, nodeName, base, pairingCode string) string {
	assignments := []string{"VROOLI_INSTALL_SCRIPT_URL=" + posixQuote(base+"/install.sh")}
	if pairingCode != "" {
		assignments = append(assignments, "BRIDGE_PAIRING_CODE="+posixQuote(pairingCode))
	}
	args := []string{"--control-plane-url", posixQuote(endpoint), "--profile", posixQuote(profile)}
	if nodeName != "" {
		args = append(args, "--node-name", posixQuote(nodeName))
	}
	return "curl -fsSL " + shellToken(base+"/bridge-node.sh") + " | " + strings.Join(assignments, " ") + " sh -s -- " + strings.Join(args, " ")
}

func windowsJoinCommand(endpoint, profile, nodeName, base, pairingCode string) string {
	assignments := []string{"$env:VROOLI_INSTALL_SCRIPT_URL = " + powershellQuote(base+"/install.ps1")}
	if pairingCode != "" {
		assignments = append(assignments, "$env:BRIDGE_PAIRING_CODE = "+powershellQuote(pairingCode))
	}
	args := []string{"-ControlPlaneUrl", powershellQuote(endpoint), "-Profile", powershellQuote(profile)}
	if nodeName != "" {
		args = append(args, "-NodeName", powershellQuote(nodeName))
	}
	return strings.Join(assignments, "; ") + "; irm " + powershellToken(base+"/bridge-node.ps1") + ` -OutFile "$env:TEMP\vrooli-bridge-node.ps1"; & "$env:TEMP\vrooli-bridge-node.ps1" ` + strings.Join(args, " ")
}

// ApprovalCommand renders the exact owner-side command for a pending pairing
// request. The three confirmation words come from the joining machine; the
// preset resolves to catalog scopes server-side.
func ApprovalCommand(requestID string, words []string, preset string) string {
	parts := []string{"vrooli-bridge", "pair", "approve", shellToken(strings.TrimSpace(requestID))}
	if selected := strings.TrimSpace(preset); selected != "" {
		parts = append(parts, "--preset", shellToken(selected))
	}
	for _, word := range words {
		if trimmed := strings.TrimSpace(word); trimmed != "" {
			parts = append(parts, "--confirm", shellToken(trimmed))
		}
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
