package domains

import (
	"fmt"
	"regexp"

	"github.com/vrooli/cli-core/cliapp"
)

var shopID = regexp.MustCompile("^[a-z0-9][a-z0-9-]*$")

const shops = "/api/v1/shops"

func (api streetAPI) shops() handlers {
	return handlers{
		"installer":          api.read(installerPath, "app", "profile"),
		"download-installer": api.downloadInstaller,
		"plugin":             api.read(shops+"/dir/preparation", "app", "profile"),
		"download-plugin": func(ctx cliapp.RunContext) error {
			return api.downloadBuild(ctx, shops+"/dir/preparation")
		},
		"prepare-plugin": func(ctx cliapp.RunContext) error {
			return api.send(ctx, "POST", shops+"/dir/preparation", query(ctx, "app", "profile"), ctx.Positional("request"))
		},
		"submissions":       api.read(shops+"/submissions", "app", "profile", "shop"),
		"record-submission": api.document("POST", shops+"/submissions", "update"),
		"list":              api.read(shops, "app", "profile"),
		"device-checks":     api.read("/api/v1/shopper/device-checks", "app", "profile", "shop", "id"),
		"repair": func(ctx cliapp.RunContext) error {
			data, err := api.app.APIClient.Request("POST", "/api/v1/shopper/repair", nil, map[string]string{"walk_id": ctx.Positional("walk_id")})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(ctx.Stdout(), string(data))
			return err
		},
		"walk": func(ctx cliapp.RunContext) error {
			q := query(ctx, "shop", "app", "platform", "version", "digest")
			if ctx.BoolFlag("pictures") {
				q.Set("include", "pictures")
			}
			return api.send(ctx, "GET", "/api/v1/shopper/walk", q, "")
		},
		"package-status": func(ctx cliapp.RunContext) error { return api.packages(ctx, "") },
		"packages":       func(ctx cliapp.RunContext) error { return api.packages(ctx, ctx.Positional("receipt")) },
		"trial": func(ctx cliapp.RunContext) error {
			shop := ctx.Positional("shop")
			if !shopID.MatchString(shop) {
				return fmt.Errorf("invalid shop")
			}
			return api.send(ctx, "GET", shops+"/"+shop+"/trial", query(ctx, "app", "profile", "candidate_version"), "")
		},
		"call": func(ctx cliapp.RunContext) error {
			shop, action := ctx.Positional("shop"), ctx.Positional("action")
			if !shopID.MatchString(shop) || !shopID.MatchString(action) {
				return fmt.Errorf("invalid shop or action")
			}
			return api.send(ctx, "POST", shops+"/"+shop+"/"+action, nil, ctx.Positional("request"))
		},
	}
}

func (api streetAPI) packages(ctx cliapp.RunContext, receipt string) error {
	shop := ctx.Positional("shop")
	if shop != "win" && shop != "mac" {
		return fmt.Errorf("expected win or mac")
	}
	path := shops + "/" + shop + "/packages"
	q := query(ctx, "app", "version")
	if receipt != "" {
		return api.send(ctx, "POST", path, q, receipt)
	}
	return api.send(ctx, "GET", path, q, "")
}
