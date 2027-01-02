package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

func (h *handlers) exportRegionSourceCall(ctx cliapp.RunContext) error {
	workspaceID := strings.TrimSpace(ctx.Positional("id"))
	pageID := strings.TrimSpace(ctx.Flag("page"))
	stateID := strings.TrimSpace(ctx.Flag("state"))
	regionID := strings.TrimSpace(ctx.Flag("region-id"))
	output := strings.TrimSpace(ctx.Flag("output"))
	componentName := strings.TrimSpace(ctx.Flag("component"))
	if workspaceID == "" || pageID == "" || stateID == "" || regionID == "" || output == "" {
		return errors.New("workspace id, --page, --state, --region-id, and --output are required")
	}
	if componentName == "" {
		componentName = "RCLWorkspaceRegion"
	}
	receiptPath := strings.TrimSpace(ctx.Flag("receipt"))
	if receiptPath == "" {
		receiptPath = output + ".receipt.json"
	}
	snapshotPath := strings.TrimSpace(ctx.Flag("snapshot"))
	if snapshotPath == "" {
		snapshotPath = output + ".workspace.json"
	}
	response, err := h.client.GetWorkspace(context.Background(), connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: workspaceID}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("get workspace %q", workspaceID), err, nil)
	}
	if response == nil || response.Msg == nil || response.Msg.GetWorkspace() == nil {
		return fmt.Errorf("server returned no workspace for %q", workspaceID)
	}
	workspace := response.Msg.GetWorkspace()
	page := findWorkspacePage(workspace, pageID)
	if page == nil {
		return fmt.Errorf("workspace %s has no page %q", workspaceID, pageID)
	}
	state, displayID, err := findWorkspaceState(page, strings.TrimSpace(ctx.Flag("display")), stateID)
	if err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("workspace page %s has no state %q under the selected display", pageID, stateID)
	}
	layoutJSON := state.GetArgsJson()
	if strings.TrimSpace(layoutJSON) == "" || strings.TrimSpace(layoutJSON) == "{}" {
		layoutJSON = page.GetSpecJson()
	}
	source, err := generateWorkspaceRegionSource(layoutJSON, regionSourceOrigin{
		WorkspaceID: workspaceID,
		PageID:      pageID,
		DisplayID:   displayID,
		StateID:     stateID,
		Revision:    workspace.GetRevision(),
	}, regionID, componentName, workspace.GetThemeJson())
	if err != nil {
		return err
	}
	snapshotBytes, err := marshalWorkspaceSnapshot(workspace)
	if err != nil {
		return err
	}
	receipt, err := newRegionExportReceipt(workspace, page, state, displayID, regionID, output, snapshotPath, source, snapshotBytes)
	if err != nil {
		return err
	}
	receiptBytes, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return fmt.Errorf("encode export receipt: %w", err)
	}
	receiptBytes = append(receiptBytes, '\n')
	replaceSHA256 := strings.TrimSpace(ctx.Flag("replace-sha256"))
	receiptReplaceSHA256 := strings.TrimSpace(ctx.Flag("receipt-replace-sha256"))
	snapshotReplaceSHA256 := strings.TrimSpace(ctx.Flag("snapshot-replace-sha256"))
	if err := preflightRegionSourceOutput(output, replaceSHA256); err != nil {
		return err
	}
	if err := preflightRegionSourceOutput(receiptPath, receiptReplaceSHA256); err != nil {
		return fmt.Errorf("receipt output: %w", err)
	}
	if err := preflightRegionSourceOutput(snapshotPath, snapshotReplaceSHA256); err != nil {
		return fmt.Errorf("workspace snapshot output: %w", err)
	}
	paths := []string{output, receiptPath, snapshotPath}
	for i := 0; i < len(paths); i++ {
		for j := i + 1; j < len(paths); j++ {
			same, err := sameAbsolutePath(paths[i], paths[j])
			if err != nil {
				return err
			}
			if same {
				return errors.New("source, receipt, and workspace snapshot outputs must be different paths")
			}
		}
	}
	if err := writeGeneratedRegionSource(output, source, replaceSHA256); err != nil {
		return err
	}
	if err := writeGeneratedRegionSource(receiptPath, receiptBytes, receiptReplaceSHA256); err != nil {
		return fmt.Errorf("write export receipt: %w", err)
	}
	if err := writeGeneratedRegionSource(snapshotPath, snapshotBytes, snapshotReplaceSHA256); err != nil {
		return fmt.Errorf("write workspace snapshot: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Exported RCL workspace %s revision %d as region source to %s with receipt %s and workspace snapshot %s.", workspaceID, workspace.GetRevision(), output, receiptPath, snapshotPath)},
		Changes: []string{
			fmt.Sprintf("generated %s with %d named receiver behavior slot(s)", componentName, countRegionSlots(source)),
			"receiver-owned controls, async state, callbacks, and unsupported media remain outside the generated layout",
		},
		NextCommand: []string{
			fmt.Sprintf("import the generated component at the receiving scenario's unique rcl-region:v1 %s anchor", regionID),
			"inspect the generated React source before installing it into scenario code",
		},
	})
}

func sameAbsolutePath(a, b string) (bool, error) {
	aa, err := filepath.Abs(a)
	if err != nil {
		return false, fmt.Errorf("resolve source output path: %w", err)
	}
	bb, err := filepath.Abs(b)
	if err != nil {
		return false, fmt.Errorf("resolve receipt output path: %w", err)
	}
	return filepath.Clean(aa) == filepath.Clean(bb), nil
}

func findWorkspacePage(workspace *workspacev1.Workspace, pageID string) *workspacev1.WorkspacePage {
	for _, page := range workspace.GetPages() {
		if page != nil && page.GetId() == pageID {
			return page
		}
	}
	return nil
}

func findWorkspaceState(page *workspacev1.WorkspacePage, displayID, stateID string) (*workspacev1.WorkspaceState, string, error) {
	var match *workspacev1.WorkspaceState
	var matchedDisplay string
	for _, display := range page.GetDisplays() {
		if display == nil || (displayID != "" && display.GetId() != displayID) {
			continue
		}
		for _, state := range display.GetStates() {
			if state != nil && state.GetId() == stateID {
				if match != nil {
					return nil, "", fmt.Errorf("state %q is ambiguous across displays; specify --display", stateID)
				}
				match = state
				matchedDisplay = display.GetId()
			}
		}
	}
	return match, matchedDisplay, nil
}

func writeGeneratedRegionSource(output string, source []byte, replaceSHA256 string) error {
	if len(source) == 0 || len(source) > 2<<20 {
		return errors.New("generated region source is empty or exceeds 2 MiB")
	}
	if err := preflightRegionSourceOutput(output, replaceSHA256); err != nil {
		return err
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return fmt.Errorf("resolve generated source path: %w", err)
	}
	dir := filepath.Dir(absolute)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("inspect generated source directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("generated source parent must be a directory")
	}
	if current, statErr := os.Lstat(absolute); statErr == nil {
		if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() {
			return errors.New("refusing to replace a non-regular generated source target")
		}
		body, readErr := os.ReadFile(absolute)
		if readErr != nil {
			return fmt.Errorf("read existing generated source: %w", readErr)
		}
		if replaceSHA256 == "" {
			return fmt.Errorf("output already exists at SHA-256 %s; review it and pass --replace-sha256 to authorize replacement", digestHex(body))
		}
		if !isSHA256(replaceSHA256) || digestHex(body) != replaceSHA256 {
			return fmt.Errorf("output changed since the reviewed replacement hash; current SHA-256 is %s", digestHex(body))
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect generated source target: %w", statErr)
	} else if replaceSHA256 != "" {
		return errors.New("--replace-sha256 was supplied but the output file does not exist")
	}
	temp, err := os.CreateTemp(dir, ".rcl-region-*.tsx")
	if err != nil {
		return fmt.Errorf("create temporary generated source: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set generated source permissions: %w", err)
	}
	if _, err := temp.Write(source); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write generated region source: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close generated region source: %w", err)
	}
	if err := os.Rename(tempName, absolute); err != nil {
		return fmt.Errorf("install generated region source: %w", err)
	}
	return nil
}

func preflightRegionSourceOutput(output string, replaceSHA256 string) error {
	absolute, err := filepath.Abs(output)
	if err != nil {
		return fmt.Errorf("resolve generated output path: %w", err)
	}
	dir := filepath.Dir(absolute)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("inspect generated output directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("generated output parent must be a directory")
	}
	if current, statErr := os.Lstat(absolute); statErr == nil {
		if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() {
			return errors.New("refusing to replace a non-regular generated output target")
		}
		body, readErr := os.ReadFile(absolute)
		if readErr != nil {
			return fmt.Errorf("read existing generated output: %w", readErr)
		}
		if replaceSHA256 == "" {
			return fmt.Errorf("output already exists at SHA-256 %s; review it and pass --replace-sha256 (or --receipt-replace-sha256 for a receipt) to authorize replacement", digestHex(body))
		}
		if !isSHA256(replaceSHA256) || digestHex(body) != replaceSHA256 {
			return fmt.Errorf("output changed since the reviewed replacement hash; current SHA-256 is %s", digestHex(body))
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect generated output target: %w", statErr)
	} else if replaceSHA256 != "" {
		return errors.New("replacement hash was supplied but the output file does not exist")
	}
	return nil
}

func countRegionSlots(source []byte) int {
	// Each emitted field is a stable identifier followed by an optional ReactNode type.
	return strings.Count(string(source), "?: ReactNode;")
}
