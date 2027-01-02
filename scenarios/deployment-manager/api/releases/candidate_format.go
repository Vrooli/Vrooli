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
		if profileID == "" {
			return "", fmt.Errorf("Choose a Web Console desktop profile")
		}
		return "appimage", nil
	case "system-monitor":
		return "", fmt.Errorf("System Monitor needs a pinned cloud profile or signed Electron project. Its private Linux installer is available from Desktop")
	default:
		return "", fmt.Errorf("signed candidate preparation is unavailable for %s", scenario)
	}
}

// DesktopCandidate projects signing capability before requesting a key.
// A signed cloud archive cannot qualify a Linux desktop AppImage.
type DesktopCandidate struct {
	Platform string `json:"platform,omitempty"`
	TargetID string `json:"target_id,omitempty"`
	Format   string `json:"format,omitempty"`
	Blocker  string `json:"blocker,omitempty"`
}

func DesktopCandidateFor(scenario, profileID string) DesktopCandidate {
	format, err := CandidateFormat(scenario, profileID)
	if err == nil && format == "appimage" {
		return DesktopCandidate{Format: format}
	}
	if scenario == "web-console" {
		return DesktopCandidate{Blocker: "Choose the Web Console desktop profile. This profile is for cloud staging only."}
	}
	if scenario == "system-monitor" {
		return DesktopCandidate{Blocker: "System Monitor needs a signed Electron project before it can publish a desktop release."}
	}
	return DesktopCandidate{Blocker: "This app has no signed desktop release workflow yet."}
}
