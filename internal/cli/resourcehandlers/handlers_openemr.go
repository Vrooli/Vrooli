package resourcehandlers

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/resources"
	openemrresource "github.com/vrooli/vrooli/internal/resources/openemr"
)

func buildResourceOpenEMRHandlers[C any](deps rootcli.HandlerDeps[C]) map[string]rootcli.ResourceHandler[C] {
	items := map[resourcecli.OpenEMRCommandID]rootcli.ResourceHandler[C]{}
	for _, spec := range resourcecli.OpenEMRCommandSpecs() {
		action := spec.Handler
		items[action] = resourceCommandWithFormat(deps, func(ctx C, controller *resources.Controller, args []string, format cliout.Format) error {
			req, err := resourcecli.ParseOpenEMRRequest(action, args)
			if err != nil {
				return err
			}
			opCtx := rootcli.ResolveOperationContext(deps, ctx)
			if action == resourcecli.OpenEMRCredentials {
				credentials, err := readOpenEMRCredentials(controller.Home, req.InstanceID)
				if err != nil {
					return err
				}
				return writeN8NRuntimeResponse(deps.Stdout(ctx), credentials, req.JSON || format == cliout.FormatJSON)
			}
			owner, err := newOpenEMRResourceOwner(controller)
			if err != nil {
				return err
			}
			var response any
			switch action {
			case resourcecli.OpenEMRInstall, resourcecli.OpenEMRAcquire:
				response, err = owner.Acquire(opCtx)
			case resourcecli.OpenEMRStart:
				response, err = owner.Start(opCtx, req.InstanceID, req.Version)
			case resourcecli.OpenEMRStop:
				response, err = owner.Stop(opCtx, req.InstanceID)
			case resourcecli.OpenEMRStatus, resourcecli.OpenEMRHealth:
				response, err = owner.Status(opCtx, req.InstanceID)
			case resourcecli.OpenEMRLogs:
				var output string
				output, err = owner.Logs(opCtx, req.InstanceID, req.Kind, req.Tail)
				response = map[string]string{"instanceId": req.InstanceID, "kind": req.Kind, "logs": output}
			case resourcecli.OpenEMRSnapshot:
				response, err = owner.Snapshot(opCtx, req.InstanceID)
			case resourcecli.OpenEMRBackup:
				if req.DestinationID != "" {
					response, err = owner.Backup(opCtx, req.InstanceID, req.DestinationID)
				} else {
					response, err = owner.BackupKopiaSnapshot(opCtx, req.InstanceID, req.Snapshot, req.Destination)
				}
			case resourcecli.OpenEMRRestore:
				response, err = owner.Restore(opCtx, req.InstanceID, req.Snapshot)
			case resourcecli.OpenEMRVerifySnapshot:
				response, err = owner.VerifySnapshot(req.InstanceID, req.Snapshot)
			case resourcecli.OpenEMRUpgrade:
				response, err = owner.Upgrade(opCtx, req.InstanceID, req.Version)
			case resourcecli.OpenEMRExport:
				response, err = owner.Export(opCtx, req.InstanceID, req.Destination)
			case resourcecli.OpenEMRRemove:
				response, err = owner.Remove(opCtx, req.InstanceID)
			default:
				return fmt.Errorf("unsupported OpenEMR operation %q", action)
			}
			if err != nil {
				return err
			}
			return writeN8NRuntimeResponse(deps.Stdout(ctx), response, req.JSON || format == cliout.FormatJSON)
		})
	}
	return commandtree.BuildHandlerMap(commandtree.BindSpecs(resourcecli.OpenEMRCommandSpecs(), items))
}

func newOpenEMRResourceOwner(controller *resources.Controller) (*openemrresource.Owner, error) {
	manifestPath := filepath.Join(controller.Root, "resources", "openemr", "resource.json")
	manifest, err := controller.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	if manifest.Name != "openemr" || manifest.ManagedService == nil || !manifest.ManagedService.TaskScopedContainer {
		return nil, fmt.Errorf("OpenEMR manifest does not match the isolated owner contract")
	}
	imagesPath := filepath.Join(controller.Root, "resources", "openemr", "images.json")
	b, err := os.ReadFile(imagesPath)
	if err != nil {
		return nil, err
	}
	var images openemrresource.Images
	if err = json.Unmarshal(b, &images); err != nil {
		return nil, fmt.Errorf("decode OpenEMR pinned image profile: %w", err)
	}
	if manifest.Runtime.Image != images.OpenEMR["8.5.0"] || images.Database != openemrresource.DatabaseImage || images.OpenEMR["8.4.1"] != openemrresource.Image841 || images.OpenEMR["8.5.0"] != openemrresource.Image850 {
		return nil, fmt.Errorf("OpenEMR resource manifest and owner image pins differ")
	}
	return openemrresource.NewOwner(controller.Home, images), nil
}

func readOpenEMRCredentials(home, id string) (map[string]string, error) {
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`).MatchString(id) {
		return nil, fmt.Errorf("--instance-id must be a lowercase slug")
	}
	path := filepath.Join(home, ".local", "share", "vrooli", "resources", "openemr", "secrets", id+".env")
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("OpenEMR credential file permissions are not private")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[k] = v
		}
	}
	return out, nil
}

func showResourceOpenEMRHelp(w io.Writer) {
	resourcecli.RenderCommandHelp(w, "", "vrooli resource openemr <subcommand> [options]", "OpenEMR", resourcecli.OpenEMRCommandSpecs())
}
