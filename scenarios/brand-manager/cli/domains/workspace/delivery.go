package workspace

import (
	"errors"
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

func delivery(action string) handler {
	return func(ctx cliapp.RunContext) error {
		body := doc{"scenario": ctx.Flag("scenario"), "brand": ctx.Positional("id")}
		if action == "detach" {
			body["detach"] = true
		} else {
			v, err := version(ctx)
			if err != nil {
				return err
			}
			body["version"], body["preview"] = v, action == "preview"
		}
		var receipt doc
		if err := request(ctx, "POST", "/delivery", body, &receipt); err != nil {
			return err
		}
		if action != "preview" {
			if err := recordDelivery(ctx, action == "detach", receipt); err != nil {
				return fmt.Errorf("app files changed but recording the assignment failed: %w", err)
			}
		}
		return cliapp.PrintJSON(ctx.Stdout(), receipt)
	}
}

// Record only the app named by the delivery receipt. A brand may serve multiple
// apps that upgrade independently. Detaching leaves the working design intact.
func recordDelivery(ctx cliapp.RunContext, detach bool, receipt doc) error {
	scenario := ctx.Flag("scenario")
	id := ctx.Positional("id")
	if receipt["scenario"] != scenario || receipt["brand"] != id {
		return errors.New("unexpected delivery receipt")
	}
	var workspace struct {
		Brands    []doc
		Revisions map[string]string
	}
	if err := request(ctx, "GET", "/workspace", nil, &workspace); err != nil {
		return err
	}
	resolved := detach // Detaching is valid even after a brand has been archived.
	for _, b := range workspace.Brands {
		key, _ := b["id"].(string)
		if !identifier.MatchString(key) {
			return errors.New("invalid workspace identifier")
		}
		current := key == id
		resolved = resolved || current
		if err := updateAssignment(ctx, key, b, workspace.Revisions[key], receipt, current && !detach); err != nil {
			return err
		}
	}
	if !resolved {
		return errors.New("workspace brand missing")
	}
	return nil
}

// Start from all other installations, retaining each app's own pinned version.
func otherApps(b doc, scenario string) ([]string, doc, bool, error) {
	apps, _ := b["apps"].([]any)
	versions, _ := b["applied"].(doc)
	if versions == nil {
		versions = doc{}
	}
	linked := []string{}
	removed := false
	for _, app := range apps {
		slug, ok := app.(string)
		if !ok {
			return nil, nil, false, errors.New("invalid workspace app")
		}
		if slug == scenario {
			removed = true
			delete(versions, scenario)
		} else {
			linked = append(linked, slug)
			if versions[slug] == nil {
				versions[slug] = b["inApp"]
			}
		}
	}
	return linked, versions, removed, nil
}

func updateAssignment(ctx cliapp.RunContext, key string, b doc, rev string, receipt doc, attach bool) error {
	scenario := receipt["scenario"].(string) // Validated against the requested slug.
	linked, versions, removed, err := otherApps(b, scenario)
	if err != nil {
		return err
	}
	if attach {
		linked = append(linked, scenario)
		versions[scenario] = receipt["version"]
		if b["st"] == "approved" {
			b["st"] = "live"
		}
	} else if !removed {
		return nil
	}
	setInstallations(b, linked, versions)
	var saved doc
	if rev != "" {
		b["_revision"] = rev
	}
	if err := saveDocument(ctx, brands+key, b, &saved); err != nil {
		return err
	}
	if saved["saved"] != true {
		return errors.New("server did not confirm assignment")
	}
	return nil
}

func setInstallations(b doc, linked []string, versions doc) {
	b["apps"], b["applied"] = linked, versions
	if len(linked) > 0 {
		oldest, _ := versions[linked[0]].(float64)
		for _, slug := range linked[1:] {
			v, _ := versions[slug].(float64)
			oldest = min(oldest, v)
		}
		b["inApp"] = oldest
	} else {
		delete(b, "inApp")
		if b["st"] == "live" {
			b["st"] = "approved"
		}
	}
}
