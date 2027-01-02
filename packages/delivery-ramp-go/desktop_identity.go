package deliveryramp

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/vrooli/api-core/targetmodel"
)

// DesktopReleaseTarget is the package coordinate shared by the profile owner
// and artifact custodian. Preserve the selected ID exactly. The installer
// architecture uses the packager vocabulary, while runners use GOARCH.
type DesktopReleaseTarget struct {
	ID           string `json:"id"`
	Platform     string `json:"platform"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Format       string `json:"format"`
}

// DesktopRelease resolves only the installer families supported end to end by
// the candidate builder. A cloud bundle has its own artifact contract.
func DesktopRelease(id, format string) (DesktopReleaseTarget, error) {
	if format == "tar.gz" {
		return DesktopReleaseTarget{}, fmt.Errorf("a cloud archive is not a desktop installer")
	}
	return signedTarget(id, format)
}

func signedTarget(id, format string) (DesktopReleaseTarget, error) {
	osName, arch, err := targetmodel.ProjectDesktopPlatform(id)
	if err != nil || arch != targetmodel.DesktopArchAMD64 ||
		!slices.Contains([]string{"win-x64", "windows-x64", "windows-amd64", "linux-x64", "linux-amd64"}, id) ||
		!(osName == "windows" && format == "nsis" || osName == "linux" && (format == "appimage" || format == "tar.gz")) {
		return DesktopReleaseTarget{}, fmt.Errorf("unsupported signed desktop target %q with format %q", id, format)
	}
	return DesktopReleaseTarget{ID: id, Platform: osName, OS: osName, Architecture: "x64", Format: format}, nil
}

// CanonicalInstallationScopes returns a stable, non-aliased policy. Both
// scopes can use one NSIS installer, each with its own required receipt.
func CanonicalInstallationScopes(platform string, scopes []string) ([]string, error) {
	if platform != "windows" {
		if len(scopes) != 0 {
			return nil, fmt.Errorf("installation scopes are unsupported for %s", platform)
		}
		return nil, nil
	}
	if len(scopes) == 0 || len(scopes) > 2 {
		return nil, fmt.Errorf("Windows requires one or both installation scopes")
	}
	result := slices.Clone(scopes)
	slices.Sort(result)
	for i, scope := range result {
		if (scope != "current-user" && scope != "all-users") || i > 0 && result[i-1] == scope {
			return nil, fmt.Errorf("invalid or duplicate Windows installation scope %q", scope)
		}
	}
	return result, nil
}

// The thumbprint selects one certificate in the Windows store. The file and
// timestamp signatures use SHA-256. No key, password, or file path is shared.
func WindowsStoreSigner(source, thumbprint, algorithm, timestamp string, dual bool) (string, error) {
	if source != "store" || dual || algorithm != "sha256" {
		return "", fmt.Errorf("Windows release signing requires a certificate store identity and SHA-256")
	}
	server, err := url.Parse(timestamp)
	if err != nil || (server.Scheme != "https" && server.Scheme != "http") || server.Hostname() == "" || server.User != nil || server.Fragment != "" {
		return "", fmt.Errorf("a Windows timestamp server is required")
	}
	thumbprint = strings.ToUpper(strings.TrimSpace(thumbprint))
	if len(thumbprint) != 40 || strings.Trim(thumbprint, "0123456789ABCDEF") != "" {
		return "", fmt.Errorf("configure the full certificate store thumbprint")
	}
	return "authenticode:" + thumbprint, nil
}

// ValidateSigner checks the policy coordinate. Only a platform verifier can
// establish that retained bytes carry this signature.
func (t DesktopReleaseTarget) ValidateSigner(signer string) error {
	expected, err := DesktopRelease(t.ID, t.Format)
	if err != nil || t != expected {
		return fmt.Errorf("signed desktop target does not match its package coordinate")
	}
	return validatePackageSigner(t, signer)
}

func validatePackageSigner(t DesktopReleaseTarget, signer string) error {
	if t.OS == "windows" {
		if key, ok := strings.CutPrefix(signer, "authenticode:"); ok && len(key) == 40 && strings.Trim(key, "0123456789ABCDEF") == "" {
			return nil
		}
	} else if key, ok := strings.CutPrefix(signer, "gpg:"); ok && (len(key) == 40 || len(key) == 64) && strings.Trim(key, "0123456789abcdefABCDEF") == "" {
		return nil
	}
	return fmt.Errorf("candidate requires an exact %s signer", t.OS)
}

// BuildInputs freezes the selected delivery contract into the final candidate
// identity. A change of scope invalidates previous qualification even if the
// NSIS file itself is byte-for-byte unchanged.
func (t DesktopReleaseTarget) BuildInputs(signer string, scopes []string) map[string]string {
	inputs := map[string]string{"signer_ref": signer, "delivery.target_id": t.ID, "delivery.format": t.Format, "delivery.platform": t.OS, "delivery.architecture": t.Architecture}
	if len(scopes) > 0 {
		inputs["delivery.installation_scopes"] = strings.Join(scopes, ",")
	}
	return inputs
}
