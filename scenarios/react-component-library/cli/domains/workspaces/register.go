// Package workspaces is the CLI's durable composition surface. Mirrors the
// API's Connect-RPC WorkspaceService. Command surface loads from
// cli/manifest.json via cliapp.LoadFromManifestPrimitives.
package workspaces

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	"react-component-library/cli/internal/runtimeenv"
)

const GroupName = "workspaces"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return registerWithRuntime(core, manifest, runtimeenv.System())
}

func registerWithRuntime(core *cliapp.ScenarioApp, manifest []byte, deps runtimeenv.Dependencies) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core, deps)
	bindings := map[string]cliapp.PrimitiveHandler{
		"WorkspaceService.ListWorkspaces":          cliapp.ProtoList(h.listCall, h.listReport),
		"WorkspaceService.GetWorkspace":            cliapp.ProtoList(h.getCall, h.getReport),
		"WorkspaceService.CreateWorkspace":         cliapp.ProtoMutation(h.createCall, h.createReport),
		"WorkspaceService.SaveWorkspace":           cliapp.ProtoMutation(h.saveCall, h.saveReport),
		"WorkspaceService.DeleteWorkspace":         cliapp.ProtoMutation(h.deleteCall, h.deleteReport),
		"WorkspaceService.ForkWorkspace":           cliapp.ProtoMutation(h.forkCall, h.forkReport),
		"WorkspaceService.ValidateWorkspace":       cliapp.ProtoList(h.validateCall, h.validateReport),
		"WorkspaceService.ListWorkspaceRevisions":  cliapp.ProtoList(h.revisionsCall, h.revisionsReport),
		"WorkspaceService.AssistWorkspace":         cliapp.ProtoMutation(h.assistCall, h.assistReport),
		"WorkspaceService.ListWorkspaceAssets":     cliapp.ProtoList(h.assetsListCall, h.assetsListReport),
		"WorkspaceService.SetWorkspaceAssetRights": cliapp.ProtoMutation(h.setAssetRightsCall, h.setAssetRightsReport),
		// Local binding: promote a built workspace into the reviewed shelf.
		"export-seed":             cliapp.ContentAction(h.exportSeedCall),
		"export-bundle":           cliapp.ContentAction(h.exportBundleCall),
		"verify-bundle":           cliapp.ContentAction(h.verifyBundleCall),
		"import-bundle":           cliapp.ContentAction(h.importBundleCall),
		"import-interchange":      cliapp.ContentAction(h.importInterchangeCall),
		"update-device-reference": cliapp.ContentAction(h.updateDeviceStudioReferenceCall),
		"update-lpbs-source":      cliapp.ContentAction(h.updateLPBSSourceCall),
		"import-device-archive":   cliapp.ContentAction(h.importDeviceStudioArchiveCall),
		"get-device-archive":      cliapp.ContentAction(h.getDeviceStudioArchiveCall),
		"export-device-archive":   cliapp.ContentAction(h.exportDeviceStudioArchiveCall),
		"export-region-source":    cliapp.ContentAction(h.exportRegionSourceCall),
		"preview-region-update":   cliapp.ContentAction(h.previewRegionUpdateCall),
		"install-region-source":   cliapp.ContentAction(h.installRegionSourceCall),
		"update-region-source":    cliapp.ContentAction(h.updateRegionSourceCall),
		"undo-region-source":      cliapp.ContentAction(h.undoRegionSourceCall),
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("workspaces: load from manifest: %w", err)
	}
	return group, nil
}
