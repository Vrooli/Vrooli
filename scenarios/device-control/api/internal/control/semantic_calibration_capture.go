package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

const semanticCalibrationDirectoryEnv = "DEVICE_CONTROL_SEMANTIC_CALIBRATION_DIR"

var errSemanticCalibrationMultipleDecisions = errors.New("semantic calibration task made multiple provider decisions; sample is not task-independent")

func prepareSemanticCalibrationCapture(ctx context.Context, expectedSelected string) (string, internalflows.SemanticCalibrationMetadata, bool, error) {
	metadata, requested := internalflows.SemanticCalibrationMetadataFromContext(ctx)
	if !requested {
		return "", internalflows.SemanticCalibrationMetadata{}, false, nil
	}
	if err := internalflows.ValidateSemanticCalibrationMetadata(metadata); err != nil {
		return "", metadata, true, err
	}
	if strings.TrimSpace(expectedSelected) == "" {
		return "", metadata, true, errors.New("semantic calibration requires an independently asserted selected control")
	}
	directory := strings.TrimSpace(os.Getenv(semanticCalibrationDirectoryEnv))
	if directory == "" || !filepath.IsAbs(directory) {
		return "", metadata, true, fmt.Errorf("%s must name an absolute private local directory", semanticCalibrationDirectoryEnv)
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", metadata, true, fmt.Errorf("prepare private semantic calibration directory: %w", err)
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return "", metadata, true, errors.New("semantic calibration directory must be a real private directory with no group/other access")
	}
	prior, err := filepath.Glob(filepath.Join(directory, metadata.SuiteVersion+"-"+metadata.TaskID+"-*.json"))
	if err != nil {
		return "", metadata, true, errors.New("semantic calibration output identity could not be checked")
	}
	if len(prior) > 0 {
		return "", metadata, true, errors.New("semantic calibration task already has a retained capture in this directory")
	}
	return directory, metadata, true, nil
}

func writeSemanticCalibrationCaptures(directory string, metadata internalflows.SemanticCalibrationMetadata, runID, expected, observed string, calls []internalflows.AgentInferenceEvidence) (int, error) {
	if directory == "" || runID == "" || expected == "" {
		return 0, errors.New("semantic calibration capture identity is incomplete")
	}
	var decision *internalflows.AgentInferenceEvidence
	for index := range calls {
		call := &calls[index]
		if call.Role != internalflows.SemanticOptionRole || call.ProviderCallsMade < 1 {
			continue
		}
		if decision != nil {
			return 0, errSemanticCalibrationMultipleDecisions
		}
		decision = call
	}
	if decision == nil {
		return 0, nil
	}
	if decision.CalibrationWorld == nil {
		return 0, errors.New("semantic controller did not retain the opt-in decision snapshot")
	}
	terminalObserved := observed
	if terminalObserved == "" {
		terminalObserved = "unobserved"
	}
	terminal := internalflows.SemanticCalibrationTerminal{Kind: "selected_control", Expected: expected, Observed: terminalObserved}
	record, err := internalflows.NewSemanticCalibrationRecord(*decision.CalibrationWorld, metadata.SuiteVersion, metadata.TaskID, metadata.Target, runID, decision.CalibrationRepresentation, decision.CalibrationScreenContext, terminal, "local", decision)
	if err != nil {
		return 0, fmt.Errorf("build private semantic calibration record: %w", err)
	}
	path := filepath.Join(directory, fmt.Sprintf("%s-%s-00.json", metadata.SuiteVersion, metadata.TaskID))
	if err := internalflows.WriteSemanticCalibrationRecord(path, record); err != nil {
		return 0, fmt.Errorf("write private semantic calibration record: %w", err)
	}
	return 1, nil
}
