package channelmanager

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/vrooli/api-core/browserdeclaration"
)

// LoadBrowserProfileDeclarations validates the public contract before applying
// Channel Manager's operator policy. The runtime profile and workflow UUIDs
// are separate, protected assignments and cannot be supplied by this file.
func LoadBrowserProfileDeclarations(path string) (map[string]browserdeclaration.Profile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open browser declaration: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("browser declaration must be a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, browserdeclaration.MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read browser declaration: %w", err)
	}
	decl, result := browserdeclaration.Validate(raw)
	if !result.Valid() {
		return nil, fmt.Errorf("invalid browser declaration: %s", strings.Join(result.Issues, ", "))
	}
	profiles := make(map[string]browserdeclaration.Profile, len(decl.Profiles))
	for _, profile := range decl.Profiles {
		if !fs.ValidPath(profile.WorkflowRef) || !strings.HasPrefix(profile.WorkflowRef, "bas/") || !strings.HasSuffix(profile.WorkflowRef, ".json") || strings.ContainsAny(profile.WorkflowRef, "\\:") {
			return nil, errors.New("browser workflow reference must be a scenario-owned bas/ JSON path")
		}
		if len(profile.Preferences) != 1 || profile.Preferences["executionMode"] != "operator-gated" || !slices.Equal(profile.AllowedVariables, []string{"ACTION_ID"}) {
			return nil, errors.New("Channel Manager requires operator-gated profiles exposing only ACTION_ID")
		}
		profiles[profile.Key] = profile
	}
	return profiles, nil
}
