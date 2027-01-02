package domains

import (
	"encoding/json"
	"net/url"

	"github.com/vrooli/cli-core/cliapp"
)

func (api streetAPI) calendar(ctx cliapp.RunContext) error {
	out, err := api.app.APIClient.Request("GET", shops, url.Values{"app": {ctx.Positional("app")}}, nil)
	if err != nil {
		return err
	}
	var response struct {
		Shops []struct {
			ID      string          `json:"id"`
			Name    string          `json:"name"`
			Opening json.RawMessage `json:"opening"`
			Changes json.RawMessage `json:"changes,omitempty"`
		} `json:"shops"`
	}
	if err = json.Unmarshal(out, &response); err != nil {
		return err
	}
	return json.NewEncoder(ctx.Stdout()).Encode(response.Shops)
}
