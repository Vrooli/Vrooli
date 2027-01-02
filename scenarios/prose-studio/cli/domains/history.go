package domains

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/cli-core/cliapp"
	"net/url"
	"os"
	"strings"
)

func historySummary(core *cliapp.ScenarioApp, machine bool) error {
	raw, err := core.Request("GET", studioPath+"/runs", url.Values{"view": {"summary"}}, nil)
	if err != nil {
		return err
	}
	var rows []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Created string `json:"createdAt"`
		Summary bool   `json:"summary"`
		Request struct {
			Message      string `json:"message"`
			MaterialFrom string `json:"materialFrom,omitempty"`
			RevisionOf   string `json:"revisionOf,omitempty"`
			Version      int    `json:"version,omitempty"`
		} `json:"request"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	for _, r := range rows {
		if !r.Summary {
			return errors.New("server did not return compact history. Update Prose Studio before retrying")
		}
	}
	if machine {
		return cliapp.PrintJSON(os.Stdout, rows)
	}
	for _, r := range rows {
		label := strings.Join(strings.Fields(r.Request.Message), " ")
		if label == "" {
			label = "Manual draft"
		}
		fmt.Printf("%s · %s · %s · %q\n", r.ID, r.Status, r.Created, label)
	}
	return nil
}
