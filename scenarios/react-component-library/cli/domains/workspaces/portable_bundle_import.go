package workspaces

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) importBundleCall(ctx cliapp.RunContext) error {
	packagePath := strings.TrimSpace(ctx.Positional("path"))
	if packagePath == "" {
		return errors.New("workspace package path is required")
	}
	actor := strings.TrimSpace(ctx.Flag("actor"))
	if actor == "" {
		return errors.New("--actor is required to preserve an auditable rights declaration")
	}
	verified, err := readWorkspaceBundleFile(packagePath)
	if err != nil {
		return err
	}
	workspace, err := freshImportedWorkspace(
		verified.Workspace,
		ctx.Flag("name"),
		ctx.Flag("binding-scenario"),
		ctx.Flag("binding-page"),
	)
	if err != nil {
		return err
	}
	createdResponse, err := h.client.CreateWorkspace(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: workspace.GetName(), Summary: workspace.GetSummary(),
		Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED,
		Tags:       workspace.GetTags(), BindingScenario: workspace.GetBindingScenario(), BindingPage: workspace.GetBindingPage(),
		ThemeJson: workspace.GetThemeJson(), OptionsJson: workspace.GetOptionsJson(), Pages: workspace.GetPages(),
	}))
	if err != nil {
		return cliapp.WrapAPIError("create imported workspace", err, nil)
	}
	if createdResponse == nil || createdResponse.Msg == nil || createdResponse.Msg.GetWorkspace() == nil {
		return errors.New("server returned no imported workspace")
	}
	created := createdResponse.Msg.GetWorkspace()
	cleanup := func(cause error) error {
		_, cleanupErr := h.client.DeleteWorkspace(context.Background(), connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{Id: created.GetId()}))
		if cleanupErr != nil {
			return fmt.Errorf("%w; partial workspace %s could not be removed: %v", cause, created.GetId(), cleanupErr)
		}
		return cause
	}
	mediaURLs := make(map[string]string, len(verified.Manifest.Assets))
	for _, declared := range verified.Manifest.Assets {
		data, ok := verified.Media[declared.Path]
		if !ok {
			return cleanup(fmt.Errorf("verified package media %q is unavailable", declared.Path))
		}
		assetResponse, createErr := h.client.CreateWorkspaceAsset(context.Background(), connect.NewRequest(&workspacev1.CreateWorkspaceAssetRequest{
			WorkspaceId: created.GetId(), Name: declared.Name, Mime: declared.MIME,
			Data: data, Fidelity: declared.Fidelity,
		}))
		if createErr != nil {
			return cleanup(cliapp.WrapAPIError(fmt.Sprintf("upload imported media %q", declared.Name), createErr, nil))
		}
		if assetResponse == nil || assetResponse.Msg == nil || assetResponse.Msg.GetAsset() == nil {
			return cleanup(fmt.Errorf("server returned no imported asset for %q", declared.Name))
		}
		asset := assetResponse.Msg.GetAsset()
		var rights workspacev1.WorkspaceAssetRights
		if err := protojson.Unmarshal(declared.Rights, &rights); err != nil {
			return cleanup(fmt.Errorf("decode imported asset %q rights: %w", declared.Name, err))
		}
		if _, rightsErr := h.client.SetWorkspaceAssetRights(context.Background(), connect.NewRequest(&workspacev1.SetWorkspaceAssetRightsRequest{
			WorkspaceId: created.GetId(), AssetId: asset.GetId(), BaseRevision: asset.GetRightsRevision(), Actor: actor, Rights: &rights,
		})); rightsErr != nil {
			return cleanup(cliapp.WrapAPIError(fmt.Sprintf("restore rights for imported asset %q", declared.Name), rightsErr, nil))
		}
		mediaURLs[declared.Path] = asset.GetUrl()
	}
	if err := rewriteImportedMedia(created, mediaURLs); err != nil {
		return cleanup(err)
	}
	if len(verified.Manifest.Assets) > 0 {
		saved, saveErr := h.client.SaveWorkspace(context.Background(), connect.NewRequest(&workspacev1.SaveWorkspaceRequest{
			Workspace: created, BaseRevision: created.GetRevision(), Actor: actor,
		}))
		if saveErr != nil {
			return cleanup(cliapp.WrapAPIError("save imported workspace media references", saveErr, nil))
		}
		if saved == nil || saved.Msg == nil || saved.Msg.GetWorkspace() == nil {
			return cleanup(errors.New("server returned no saved imported workspace"))
		}
		created = saved.Msg.GetWorkspace()
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Imported %s revision %d as workspace %s (%s) at revision %d.",
			verified.Manifest.WorkspaceID, verified.Manifest.WorkspaceRevision, created.GetName(), created.GetId(), created.GetRevision())},
		Changes: []string{
			fmt.Sprintf("created %d editable page(s) and restored %d rights-cleared media asset(s)", len(created.GetPages()), len(verified.Manifest.Assets)),
			"assigned new receiver page, display, state, workspace, and asset identities",
		},
		NextCommand: []string{
			fmt.Sprintf("`workspaces get %s` — inspect and edit the imported workspace", created.GetId()),
			"this import creates a fresh workspace; it does not establish update lineage or merge receiver edits",
		},
	})
}
