package food

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

const GroupName = "food"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"CaptureService.SearchFoods": cliapp.ProtoList(h.searchCall, h.searchReport),
		"CaptureService.ReviewFood":  cliapp.ProtoCustom(h.reviewCall, h.reviewReport),
		"CaptureService.SaveFood":    cliapp.ProtoMutation(h.saveCall, h.saveReport),
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("food: load from manifest: %w", err)
	}
	return group, nil
}
