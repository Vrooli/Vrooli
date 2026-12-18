package resourcehandlers

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/resources"
	bahmniresource "github.com/vrooli/vrooli/internal/resources/bahmnilite"
)

func buildResourceBahmniLiteHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	items := map[resourcecli.BahmniLiteCommandID]rootcli.ResourceHandler[C]{}
	for _, spec := range resourcecli.BahmniLiteCommandSpecs() {
		action := spec.Handler
		items[action] = resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
			req, err := resourcecli.ParseBahmniLiteRequest(action, args)
			if err != nil {
				return err
			}
			owner, err := newBahmniLiteResourceOwner(controller)
			if err != nil {
				return err
			}
			opCtx := rootcli.ResolveOperationContext(deps, ctx)
			var response any
			switch action {
			case resourcecli.BahmniLiteInstall:
				response, err = owner.Acquire(opCtx)
			case resourcecli.BahmniLiteStart:
				response, err = owner.Start(opCtx, req.InstanceID)
			case resourcecli.BahmniLiteStop:
				response, err = owner.Stop(opCtx, req.InstanceID)
			case resourcecli.BahmniLiteStatus, resourcecli.BahmniLiteHealth:
				response, err = owner.Status(opCtx, req.InstanceID)
			case resourcecli.BahmniLiteLogs:
				var logs string
				logs, err = owner.Logs(opCtx, req.InstanceID, req.Service, req.Tail)
				response = map[string]any{"instanceId": req.InstanceID, "service": req.Service, "logs": logs}
			case resourcecli.BahmniLiteRemove:
				response, err = owner.Remove(opCtx, req.InstanceID)
			case resourcecli.BahmniLiteCredentials:
				response, err = owner.Credentials(req.InstanceID)
			default:
				return fmt.Errorf("unsupported Bahmni Lite operation %q", action)
			}
			if err != nil {
				return err
			}
			return writeN8NRuntimeResponse(deps.Stdout(ctx), response, req.JSON || format == cliout.FormatJSON)
		})
	}
	return commandtree.BuildHandlerMap(commandtree.BindSpecs(resourcecli.BahmniLiteCommandSpecs(), items))
}

func newBahmniLiteResourceOwner(controller *resources.Controller) (*bahmniresource.Owner, error) {
	manifestPath := filepath.Join(controller.Root, "resources", "bahmni-lite", "resource.json")
	manifest, err := controller.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	if manifest.Name != "bahmni-lite" || manifest.ManagedService == nil || !manifest.ManagedService.TaskScopedContainer {
		return nil, fmt.Errorf("Bahmni Lite manifest does not match the isolated owner contract")
	}
	imagesPath := filepath.Join(controller.Root, "resources", "bahmni-lite", "images.json")
	b, err := os.ReadFile(imagesPath)
	if err != nil {
		return nil, err
	}
	var images bahmniresource.Images
	if err = json.Unmarshal(b, &images); err != nil {
		return nil, fmt.Errorf("decode Bahmni Lite pinned images: %w", err)
	}
	if images.SourceCommit != "8f900af235eaad4a0f7309f32767db8837b44265" || images.SourceTag != "1.0.0-lite" || images.Profile != "bahmni-lite" || len(images.Images) < 14 {
		return nil, fmt.Errorf("Bahmni Lite image lock is incomplete or source is not pinned")
	}
	for _, img := range images.Images {
		if !strings.Contains(img.Reference, "@sha256:") {
			return nil, fmt.Errorf("Bahmni Lite image %s is not digest-pinned", img.Service)
		}
	}
	return bahmniresource.NewOwner(controller.Home, filepath.Join(controller.Root, "resources", "bahmni-lite"), images), nil
}

func showResourceBahmniLiteHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource bahmni-lite <subcommand> [options]", "Bahmni Lite", resourcecli.BahmniLiteCommandSpecs())
}
