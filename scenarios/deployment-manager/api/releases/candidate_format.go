package releases

import "fmt"

// CandidateFormat checks the qualification producer before a build starts.
// The qualification producer determines the artifact it can actually consume.
func CandidateFormat(scenario, profileID string) (string, error) {
	switch scenario {
	case "landing-page-business-suite":
		return "appimage", nil
	case "web-console":
		if profileID == CloudA2ProfileID {
			return "tar.gz", nil
		}
		return "", fmt.Errorf("Web Console signed candidates require the web-console/staging profile")
	case "system-monitor":
		return "", fmt.Errorf("System Monitor needs a pinned cloud profile or signed Electron project. Its private Linux installer is available from Desktop")
	default:
		return "", fmt.Errorf("signed candidate preparation is unavailable for %s", scenario)
	}
}

// DesktopCandidate projects signing capability before requesting a key.
// A signed cloud archive cannot qualify a Linux desktop AppImage.
type DesktopCandidate struct {
	Format  string `json:"format,omitempty"`
	Blocker string `json:"blocker,omitempty"`
}

func DesktopCandidateFor(scenario, profileID string) DesktopCandidate {
	format, err := CandidateFormat(scenario, profileID)
	if err == nil && format == "appimage" {
		return DesktopCandidate{Format: format}
	}
	if scenario == "web-console" {
		return DesktopCandidate{Blocker: "Web Console supports signed cloud staging only. Signed desktop publication is unavailable."}
	}
	if scenario == "system-monitor" {
		return DesktopCandidate{Blocker: "System Monitor needs a signed Electron project before it can publish a desktop release."}
	}
	return DesktopCandidate{Blocker: "This app has no signed desktop release workflow yet."}
}
