package vault

import (
	"fmt"
	"net/url"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type versionInfo struct {
	Version   int    `json:"version"`
	ChangedBy string `json:"changed_by"`
	ChangedAt string `json:"changed_at"`
}

func runHistory(core *cliapp.ScenarioApp, args []string, restore bool) error {
	name := "vault history"
	if restore {
		name = "vault restore-version"
	}
	fs := support.NewFlagSet(name)
	vault := fs.String("vault", "personal", "Vault identifier")
	id := fs.String("id", "", "Item identifier from vault items")
	var revision, version int
	if restore {
		fs.IntVar(&version, "version", 0, "Historical version to restore")
		fs.IntVar(&revision, "revision", 0, "Current item revision")
	}
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return fmt.Errorf("--id is required")
	}
	path := "/vaults/" + url.PathEscape(*vault) + "/items/" + url.PathEscape(*id) + "/history"
	if restore {
		return restoreVersion(core, path, version, revision, jsonOutput)
	}
	var response struct {
		History []versionInfo `json:"history"`
	}
	if err := support.GetJSON(core, path, nil, &response); err != nil {
		return err
	}
	results := make([]string, 0, len(response.History))
	for _, v := range response.History {
		results = append(results, fmt.Sprintf("%d | %s | %s", v.Version, v.ChangedBy, v.ChangedAt))
	}
	return support.PrintList(jsonOutput, response, cliapp.ListReport{Summary: []string{fmt.Sprintf("Versions: %d", len(results))}, ResultsHeading: "Previous versions", Results: results})
}

func restoreVersion(core *cliapp.ScenarioApp, path string, version, revision int, jsonOutput bool) error {
	if version < 1 || revision < 1 {
		return fmt.Errorf("--version and --revision must be positive")
	}
	var updated item
	if err := support.RequestJSON(core, "POST", fmt.Sprintf("%s/%d/restore", path, version), nil, map[string]int{"revision": revision}, &updated); err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, updated, cliapp.MutationReport{Result: []string{fmt.Sprintf("Restored version %d as revision %d", version, updated.Revision)}})
}
