package resourcedeployment

import (
	"fmt"
	"strings"
)

const (
	BlenderToolID = "blender"
	FFmpegToolID  = "ffmpeg-video"
)

// ToolProfilePackage binds a finite tool/profile/platform selection to the
// complete staged tree digest.
type ToolProfilePackage struct {
	ToolID       string `json:"tool_id"`
	ProfileID    string `json:"profile_id"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	TreeSHA256   string `json:"tree_sha256"`
}

// ValidateToolProfiles checks the finite, non-path-bearing bundle tool list.
func ValidateToolProfiles(profiles []ToolProfilePackage) error {
	seen := make(map[string]struct{}, len(profiles))
	for _, profile := range profiles {
		if profile.ToolID != BlenderToolID && profile.ToolID != FFmpegToolID {
			return fmt.Errorf("tool_profiles contains unsupported tool %q", profile.ToolID)
		}
		if _, ok := seen[profile.ToolID]; ok {
			return fmt.Errorf("tool_profiles repeats tool %q", profile.ToolID)
		}
		seen[profile.ToolID] = struct{}{}
		if strings.TrimSpace(profile.ProfileID) == "" || strings.TrimSpace(profile.OS) == "" || strings.TrimSpace(profile.Architecture) == "" {
			return fmt.Errorf("tool_profiles[%q] must declare profile_id, os, and architecture", profile.ToolID)
		}
		if len(profile.TreeSHA256) != 64 {
			return fmt.Errorf("tool_profiles[%q] tree_sha256 must be a SHA-256 hex digest", profile.ToolID)
		}
		for _, character := range profile.TreeSHA256 {
			if !strings.ContainsRune("0123456789abcdefABCDEF", character) {
				return fmt.Errorf("tool_profiles[%q] tree_sha256 must be a SHA-256 hex digest", profile.ToolID)
			}
		}
	}
	return nil
}
