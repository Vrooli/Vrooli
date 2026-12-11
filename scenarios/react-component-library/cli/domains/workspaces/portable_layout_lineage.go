package workspaces

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

const regionSourceLineageSchema = "rcl.region-source-lineage/v1"

type regionSourceLineage struct {
	Schema       string                       `json:"schema"`
	ScenarioRoot string                       `json:"scenarioRoot"`
	TargetPath   string                       `json:"targetPath"`
	WorkspaceID  string                       `json:"workspaceId"`
	PageID       string                       `json:"pageId"`
	DisplayID    string                       `json:"displayId"`
	StateID      string                       `json:"stateId"`
	RegionID     string                       `json:"regionId"`
	RegionVer    int                          `json:"regionVersion"`
	BaseRevision int                          `json:"baseRevision"`
	BaseSource   string                       `json:"baseSource"`
	BaseSHA256   string                       `json:"baseSha256"`
	TargetSHA256 string                       `json:"targetSha256"`
	Previous     *regionSourceLineageSnapshot `json:"previous,omitempty"`
}

type regionSourceLineageSnapshot struct {
	BaseSource   string `json:"baseSource"`
	BaseSHA256   string `json:"baseSha256"`
	TargetSource string `json:"targetSource"`
	TargetSHA256 string `json:"targetSha256"`
	BaseRevision int    `json:"baseRevision"`
}

func (h *handlers) installRegionSourceCall(ctx cliapp.RunContext) error {
	root, err := resolveScenarioRoot(ctx.Flag("root"))
	if err != nil {
		return err
	}
	sourcePath := strings.TrimSpace(ctx.Flag("source"))
	targetRel, err := safeScenarioRelativePath(ctx.Flag("target"))
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}
	source, err := readRegionMergeSource(sourcePath)
	if err != nil {
		return fmt.Errorf("read generated RCL source: %w", err)
	}
	identity, err := parseSourceArtifactIdentity(source)
	if err != nil {
		return fmt.Errorf("validate generated RCL source: %w", err)
	}
	if countRegionSlots(source) == 0 {
		return errors.New("generated RCL source must expose at least one named behavior slot")
	}
	targetPath, err := resolveScenarioPath(root, targetRel, false)
	if err != nil {
		return fmt.Errorf("resolve target: %w", err)
	}
	if err := writeNewRegionMergeReport(targetPath, source); err != nil {
		return fmt.Errorf("install generated source: %w", err)
	}
	lineageRel := strings.TrimSpace(ctx.Flag("lineage"))
	if lineageRel == "" {
		lineageRel = filepath.ToSlash(filepath.Join(".vrooli", "rcl-region-sync", identity.RegionID+".json"))
	}
	lineageRel, err = safeScenarioRelativePath(lineageRel)
	if err != nil {
		_ = removeFileIfDigest(targetPath, digestHex(source))
		return fmt.Errorf("lineage path: %w", err)
	}
	if err := ensureScenarioParent(root, lineageRel); err != nil {
		_ = removeFileIfDigest(targetPath, digestHex(source))
		return fmt.Errorf("prepare lineage directory: %w", err)
	}
	lineagePath, err := resolveScenarioPath(root, lineageRel, false)
	if err != nil {
		_ = removeFileIfDigest(targetPath, digestHex(source))
		return fmt.Errorf("resolve lineage receipt: %w", err)
	}
	lineage := regionSourceLineage{
		Schema:       regionSourceLineageSchema,
		ScenarioRoot: root,
		TargetPath:   filepath.ToSlash(targetRel),
		WorkspaceID:  identity.WorkspaceID,
		PageID:       identity.PageID,
		DisplayID:    identity.DisplayID,
		StateID:      identity.StateID,
		RegionID:     identity.RegionID,
		RegionVer:    identity.RegionVer,
		BaseRevision: identity.Revision,
		BaseSource:   string(source),
		BaseSHA256:   digestHex(source),
		TargetSHA256: digestHex(source),
	}
	if err := validateRegionSourceLineage(lineage); err != nil {
		_ = removeFileIfDigest(targetPath, digestHex(source))
		return err
	}
	if err := writeNewRegionMergeReport(lineagePath, mustJSON(lineage)); err != nil {
		_ = removeFileIfDigest(targetPath, digestHex(source))
		return fmt.Errorf("write initial lineage receipt: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Installed RCL region %s at %s.", identity.RegionID, targetRel)},
		Changes: []string{
			fmt.Sprintf("source workspace %s, page %s, display %s, state %s, revision %d", identity.WorkspaceID, identity.PageID, identity.DisplayID, identity.StateID, identity.Revision),
			fmt.Sprintf("receiver source SHA-256 %s", lineage.TargetSHA256),
			fmt.Sprintf("lineage receipt %s", lineageRel),
		},
	})
}

func (h *handlers) updateRegionSourceCall(ctx cliapp.RunContext) error {
	root, err := resolveScenarioRoot(ctx.Flag("root"))
	if err != nil {
		return err
	}
	lineageRel, err := safeScenarioRelativePath(ctx.Flag("lineage"))
	if err != nil {
		return fmt.Errorf("lineage path: %w", err)
	}
	lineagePath, err := resolveScenarioPath(root, lineageRel, true)
	if err != nil {
		return fmt.Errorf("resolve lineage receipt: %w", err)
	}
	lineageBytes, err := readRegionLineageFile(lineagePath)
	if err != nil {
		return fmt.Errorf("read lineage receipt: %w", err)
	}
	var lineage regionSourceLineage
	if err := json.Unmarshal(lineageBytes, &lineage); err != nil {
		return fmt.Errorf("decode lineage receipt: %w", err)
	}
	if err := validateRegionSourceLineage(lineage); err != nil {
		return fmt.Errorf("validate lineage receipt: %w", err)
	}
	if lineage.ScenarioRoot != root {
		return errors.New("lineage receipt belongs to a different scenario root")
	}
	reportRel, err := safeScenarioRelativePath(ctx.Flag("report"))
	if err != nil {
		return fmt.Errorf("report path: %w", err)
	}
	reportPath, err := resolveScenarioPath(root, reportRel, false)
	if err != nil {
		return fmt.Errorf("resolve update report: %w", err)
	}
	if _, err := os.Lstat(reportPath); err == nil {
		return errors.New("update report already exists; choose a new report path")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect update report: %w", err)
	}
	targetPath, err := resolveScenarioPath(root, lineage.TargetPath, true)
	if err != nil {
		return fmt.Errorf("resolve receiver source: %w", err)
	}
	receiver, err := readRegionMergeSource(targetPath)
	if err != nil {
		return fmt.Errorf("read receiver source: %w", err)
	}
	proposed, err := readRegionMergeSource(strings.TrimSpace(ctx.Flag("proposed")))
	if err != nil {
		return fmt.Errorf("read proposed RCL source: %w", err)
	}
	plan, err := previewRegionSourceMerge([]byte(lineage.BaseSource), receiver, proposed)
	if err != nil {
		return err
	}
	plan.LineagePath = filepath.ToSlash(lineageRel)
	plan.TargetPath = filepath.ToSlash(lineage.TargetPath)
	idempotentReplay := plan.Status == "clean" && ctx.BoolFlag("apply") &&
		plan.ProposedSHA256 == plan.BaseSHA256 && plan.MergedSHA256 == plan.ReceiverSHA256
	if plan.Status == "clean" && ctx.BoolFlag("apply") && !idempotentReplay {
		beforeTarget := append([]byte(nil), receiver...)
		beforeLineage := append([]byte(nil), lineageBytes...)
		proposedIdentity, _ := parseSourceArtifactIdentity(proposed)
		lineage.Previous = &regionSourceLineageSnapshot{
			BaseSource:   lineage.BaseSource,
			BaseSHA256:   lineage.BaseSHA256,
			TargetSource: string(beforeTarget),
			TargetSHA256: digestHex(beforeTarget),
			BaseRevision: lineage.BaseRevision,
		}
		lineage.BaseSource = string(proposed)
		lineage.BaseSHA256 = digestHex(proposed)
		lineage.BaseRevision = proposedIdentity.Revision
		lineage.TargetSHA256 = plan.MergedSHA256
		if err := validateRegionSourceLineage(lineage); err != nil {
			return err
		}
		if err := replaceScenarioFileCAS(targetPath, digestHex(beforeTarget), []byte(plan.MergedSource)); err != nil {
			return fmt.Errorf("apply merged receiver source: %w", err)
		}
		if err := replaceScenarioFileCAS(lineagePath, digestHex(beforeLineage), mustJSON(lineage)); err != nil {
			rollbackErr := replaceScenarioFileCAS(targetPath, plan.MergedSHA256, beforeTarget)
			if rollbackErr != nil {
				return fmt.Errorf("write updated lineage receipt: %v; receiver rollback also failed: %w", err, rollbackErr)
			}
			return fmt.Errorf("write updated lineage receipt; receiver source was restored: %w", err)
		}
		plan.Applied = true
	}
	if err := writeNewRegionMergeReport(reportPath, mustJSON(plan)); err != nil {
		if plan.Applied {
			// If review evidence cannot be persisted, restore the exact prior receiver and receipt.
			restoreLineageErr := replaceScenarioFileCAS(lineagePath, digestHex(mustJSON(lineage)), lineageBytes)
			restoreTargetErr := replaceScenarioFileCAS(targetPath, plan.MergedSHA256, []byte(lineage.Previous.TargetSource))
			if restoreLineageErr != nil || restoreTargetErr != nil {
				return fmt.Errorf("write update report: %v; rollback failed (lineage: %v, receiver: %v)", err, restoreLineageErr, restoreTargetErr)
			}
			return fmt.Errorf("write update report; applied files were restored: %w", err)
		}
		return err
	}
	changes := []string{
		fmt.Sprintf("previous RCL revision %d; proposed revision %d", plan.BaseRevision, plan.ProposedRevision),
		fmt.Sprintf("merge status %s", plan.Status),
		fmt.Sprintf("review report written to %s", reportPath),
	}
	if plan.Applied {
		changes = append(changes, fmt.Sprintf("updated receiver %s with SHA-256 %s", lineage.TargetPath, plan.MergedSHA256))
		changes = append(changes, "one guarded undo snapshot is stored in the lineage receipt")
	} else if idempotentReplay {
		changes = append(changes, "the exact RCL baseline is already applied; receiver and lineage were left unchanged")
	} else if plan.Status == "clean" {
		changes = append(changes, "receiver and lineage are unchanged; pass --apply=true to commit the reviewed merge")
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("RCL region update %s.", plan.Status)},
		Changes: changes,
	})
}

func (h *handlers) undoRegionSourceCall(ctx cliapp.RunContext) error {
	root, err := resolveScenarioRoot(ctx.Flag("root"))
	if err != nil {
		return err
	}
	lineageRel, err := safeScenarioRelativePath(ctx.Flag("lineage"))
	if err != nil {
		return fmt.Errorf("lineage path: %w", err)
	}
	lineagePath, err := resolveScenarioPath(root, lineageRel, true)
	if err != nil {
		return err
	}
	lineageBytes, err := readRegionLineageFile(lineagePath)
	if err != nil {
		return err
	}
	var lineage regionSourceLineage
	if err := json.Unmarshal(lineageBytes, &lineage); err != nil {
		return fmt.Errorf("decode lineage receipt: %w", err)
	}
	if err := validateRegionSourceLineage(lineage); err != nil {
		return err
	}
	if lineage.ScenarioRoot != root || lineage.Previous == nil {
		return errors.New("lineage has no reversible applied update for this scenario root")
	}
	targetPath, err := resolveScenarioPath(root, lineage.TargetPath, true)
	if err != nil {
		return err
	}
	previous := lineage.Previous
	current, err := readRegionMergeSource(targetPath)
	if err != nil {
		return err
	}
	if digestHex(current) != lineage.TargetSHA256 {
		return errors.New("receiver source changed after the recorded update; undo refused to overwrite newer edits")
	}
	lineage.BaseSource = previous.BaseSource
	lineage.BaseSHA256 = previous.BaseSHA256
	lineage.BaseRevision = previous.BaseRevision
	lineage.TargetSHA256 = previous.TargetSHA256
	lineage.Previous = nil
	if err := validateRegionSourceLineage(lineage); err != nil {
		return err
	}
	if err := replaceScenarioFileCAS(targetPath, digestHex(current), []byte(previous.TargetSource)); err != nil {
		return fmt.Errorf("restore prior receiver source: %w", err)
	}
	if err := replaceScenarioFileCAS(lineagePath, digestHex(lineageBytes), mustJSON(lineage)); err != nil {
		rollbackErr := replaceScenarioFileCAS(targetPath, previous.TargetSHA256, current)
		if rollbackErr != nil {
			return fmt.Errorf("restore lineage receipt: %v; receiver rollback also failed: %w", err, rollbackErr)
		}
		return fmt.Errorf("restore lineage receipt; receiver source was restored: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Undid the last RCL region update for %s.", lineage.RegionID)},
		Changes: []string{
			fmt.Sprintf("receiver source restored to SHA-256 %s", lineage.TargetSHA256),
			fmt.Sprintf("lineage baseline restored to RCL revision %d", lineage.BaseRevision),
		},
	})
}

func validateRegionSourceLineage(lineage regionSourceLineage) error {
	if lineage.Schema != regionSourceLineageSchema || strings.TrimSpace(lineage.ScenarioRoot) == "" || lineage.TargetPath == "" || !isSHA256(lineage.BaseSHA256) || !isSHA256(lineage.TargetSHA256) || lineage.RegionVer != 1 {
		return errors.New("lineage receipt has an invalid schema, path, region version, or digest")
	}
	if _, err := safeScenarioRelativePath(lineage.TargetPath); err != nil {
		return fmt.Errorf("lineage receiver path is unsafe: %w", err)
	}
	identity, err := parseSourceArtifactIdentity([]byte(lineage.BaseSource))
	if err != nil {
		return fmt.Errorf("lineage baseline is invalid: %w", err)
	}
	if digestHex([]byte(lineage.BaseSource)) != lineage.BaseSHA256 || identity.WorkspaceID != lineage.WorkspaceID || identity.PageID != lineage.PageID || identity.DisplayID != lineage.DisplayID || identity.StateID != lineage.StateID || identity.RegionID != lineage.RegionID || identity.RegionVer != lineage.RegionVer || identity.Revision != lineage.BaseRevision {
		return errors.New("lineage receipt metadata or baseline hash does not match its source")
	}
	if lineage.Previous != nil {
		previousBase := []byte(lineage.Previous.BaseSource)
		previousTarget := []byte(lineage.Previous.TargetSource)
		previousIdentity, baseErr := parseSourceArtifactIdentity(previousBase)
		previousTargetIdentity, targetErr := parseSourceArtifactIdentity(previousTarget)
		if len(previousBase) == 0 || len(previousBase) > 2<<20 || len(previousTarget) == 0 || len(previousTarget) > 2<<20 || baseErr != nil || targetErr != nil || digestHex(previousBase) != lineage.Previous.BaseSHA256 || digestHex(previousTarget) != lineage.Previous.TargetSHA256 || !sameRegionSourceIdentity(previousIdentity, identity) || !sameRegionSourceIdentity(previousTargetIdentity, identity) || previousIdentity.Revision != lineage.Previous.BaseRevision || previousTargetIdentity.Revision != lineage.Previous.BaseRevision {
			return errors.New("lineage receipt undo snapshot is invalid")
		}
	}
	return nil
}

func sameRegionSourceIdentity(left, right sourceArtifactIdentity) bool {
	return left.WorkspaceID == right.WorkspaceID && left.PageID == right.PageID && left.DisplayID == right.DisplayID && left.StateID == right.StateID && left.RegionID == right.RegionID && left.RegionVer == right.RegionVer
}

func resolveScenarioRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("--root scenario directory is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve scenario root: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve scenario root: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errors.New("scenario root must be an existing directory")
	}
	return resolved, nil
}

func safeScenarioRelativePath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || filepath.IsAbs(value) {
		return "", errors.New("a non-empty relative path is required")
	}
	clean := filepath.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path must stay inside the scenario root")
	}
	return clean, nil
}

func resolveScenarioPath(root, relative string, mustExist bool) (string, error) {
	relative, err := safeScenarioRelativePath(relative)
	if err != nil {
		return "", err
	}
	current := root
	parts := strings.Split(relative, string(filepath.Separator))
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) && !mustExist && index == len(parts)-1 {
				return current, nil
			}
			return "", fmt.Errorf("inspect scenario path %q: %w", relative, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("scenario path %q contains a symlink", relative)
		}
		if index < len(parts)-1 && !info.IsDir() {
			return "", fmt.Errorf("scenario path parent %q is not a directory", relative)
		}
		if index == len(parts)-1 && mustExist && !info.Mode().IsRegular() {
			return "", fmt.Errorf("scenario path %q is not a regular file", relative)
		}
	}
	return current, nil
}

func ensureScenarioParent(root, relative string) error {
	relative, err := safeScenarioRelativePath(relative)
	if err != nil {
		return err
	}
	parent := filepath.Dir(relative)
	if parent == "." {
		return nil
	}
	current := root
	for _, part := range strings.Split(parent, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o700); err != nil {
				return fmt.Errorf("create scenario metadata directory: %w", err)
			}
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("scenario metadata path %q is not a regular directory", parent)
		}
	}
	return nil
}

func readRegionLineageFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("lineage receipt must be a regular file, not a symlink")
	}
	if info.Size() < 1 || info.Size() > 8<<20 {
		return nil, errors.New("lineage receipt must contain 1 byte to 8 MiB")
	}
	return os.ReadFile(path)
}

func replaceScenarioFileCAS(path, expectedDigest string, contents []byte) error {
	currentInfo, err := os.Lstat(path)
	if err != nil || !currentInfo.Mode().IsRegular() || currentInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to replace a missing, non-regular, or symlinked scenario file")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if digestHex(current) != expectedDigest {
		return errors.New("scenario file changed since the update was reviewed")
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".rcl-region-sync-*.tmp")
	if err != nil {
		return fmt.Errorf("create scenario update temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(currentInfo.Mode().Perm()); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(contents); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	latest, err := os.ReadFile(path)
	latestInfo, statErr := os.Lstat(path)
	if err != nil || statErr != nil || latestInfo.Mode()&os.ModeSymlink != 0 || !latestInfo.Mode().IsRegular() || !bytes.Equal(latest, current) {
		return errors.New("scenario file changed while the update was being prepared")
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace scenario source: %w", err)
	}
	return nil
}

func removeFileIfDigest(path, digest string) error {
	contents, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if digestHex(contents) != digest {
		return errors.New("refusing to remove a changed file during install rollback")
	}
	return os.Remove(path)
}

func mustJSON(value any) []byte {
	encoded, _ := json.MarshalIndent(value, "", "  ")
	return encoded
}
