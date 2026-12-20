package workspaceipc

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PersonalOwner returns the configured owner of the Web Console workspace
// shared by the local API peers. An empty owner disables sharing. Neither
// this name nor its digest is proof that a caller is the local operator.
func PersonalOwner() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	var policy struct {
		RequireSignIn bool   `json:"requireSignIn"`
		Owner         string `json:"owner"`
	}
	policy.Owner = "local-workspace"
	data, err := os.ReadFile(filepath.Join(dir, "vrooli", "web-console", "browser-access.json"))
	if err == nil {
		err = json.Unmarshal(data, &policy)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if policy.RequireSignIn || strings.TrimSpace(policy.Owner) == "" {
		return "", nil
	}
	return policy.Owner, nil
}
