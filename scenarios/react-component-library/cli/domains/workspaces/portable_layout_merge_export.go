package workspaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) previewRegionUpdateCall(ctx cliapp.RunContext) error {
	basePath := strings.TrimSpace(ctx.Flag("base"))
	receiverPath := strings.TrimSpace(ctx.Flag("receiver"))
	proposedPath := strings.TrimSpace(ctx.Flag("proposed"))
	reportPath := strings.TrimSpace(ctx.Flag("report"))
	if basePath == "" || receiverPath == "" || proposedPath == "" || reportPath == "" {
		return errors.New("--base, --receiver, --proposed, and --report are required")
	}
	base, err := readRegionMergeSource(basePath)
	if err != nil {
		return fmt.Errorf("read previous RCL source: %w", err)
	}
	receiver, err := readRegionMergeSource(receiverPath)
	if err != nil {
		return fmt.Errorf("read receiver source: %w", err)
	}
	proposed, err := readRegionMergeSource(proposedPath)
	if err != nil {
		return fmt.Errorf("read proposed RCL source: %w", err)
	}
	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	if err != nil {
		return err
	}
	if err := validateSourceMergePlan(plan); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("encode region update report: %w", err)
	}
	if err := writeNewRegionMergeReport(reportPath, encoded); err != nil {
		return err
	}
	changes := []string{
		fmt.Sprintf("previous RCL source SHA-256: %s", plan.BaseSHA256),
		fmt.Sprintf("receiver source SHA-256: %s", plan.ReceiverSHA256),
		fmt.Sprintf("proposed RCL source SHA-256: %s", plan.ProposedSHA256),
		fmt.Sprintf("review report written to %s", reportPath),
	}
	if plan.Status == "clean" {
		changes = append(changes, fmt.Sprintf("clean merge SHA-256: %s", plan.MergedSHA256))
		changes = append(changes, "merged source is included in the report; inspect it before applying")
	} else {
		for _, conflict := range plan.Conflicts {
			changes = append(changes, fmt.Sprintf("overlapping edits at base lines %d-%d; review receiver and proposed versions", conflict.BaseStartLine, conflict.BaseEndLine))
		}
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Region source update preview: %s.", plan.Status)},
		Changes: changes,
		NextCommand: []string{
			"review the JSON report; it does not write to the receiver source or advance source lineage",
		},
	})
}

func readRegionMergeSource(path string) ([]byte, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve source path: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, fmt.Errorf("inspect source path: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("source path must be a regular file, not a symlink")
	}
	if info.Size() < 1 || info.Size() > 2<<20 {
		return nil, errors.New("source file must contain 1 byte to 2 MiB")
	}
	contents, err := os.ReadFile(absolute)
	if err != nil {
		return nil, fmt.Errorf("read source file: %w", err)
	}
	return contents, nil
}

func writeNewRegionMergeReport(path string, contents []byte) error {
	if len(contents) == 0 || len(contents) > 8<<20 {
		return errors.New("merge report is empty or exceeds 8 MiB")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve merge report path: %w", err)
	}
	dirInfo, err := os.Stat(filepath.Dir(absolute))
	if err != nil || !dirInfo.IsDir() {
		return errors.New("merge report parent must be an existing directory")
	}
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create new merge report without replacing existing files: %w", err)
	}
	if _, err := file.Write(contents); err != nil {
		_ = file.Close()
		_ = os.Remove(absolute)
		return fmt.Errorf("write merge report: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(absolute)
		return fmt.Errorf("close merge report: %w", err)
	}
	return nil
}
