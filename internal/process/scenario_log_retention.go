package process

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

const lifecycleRunLogDir = "lifecycle-runs"

// LifecycleRunLogsDir resolves retained lifecycle logs for one scenario:
// <home>/.vrooli/state/lifecycle-runs/<scenario>.
func LifecycleRunLogsDir(home, scenarioName string) (string, error) {
	if err := validateScenarioLogName(scenarioName); err != nil {
		return "", err
	}
	root, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, lifecycleRunLogDir, scenarioName), nil
}

// LatestRetainedLifecycleRunLogs returns the phase logs associated with the
// latest retained lifecycle operation, ordered by its sortable run ID.
func LatestRetainedLifecycleRunLogs(home, scenarioName string) ([]string, error) {
	dir, err := LifecycleRunLogsDir(home, scenarioName)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	latestGroup := ""
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		group, ok := retainedLifecycleLogGroup(entry.Name())
		if ok {
			latestGroup = group
		}
	}
	if latestGroup == "" {
		return nil, nil
	}
	paths := make([]string, 0, 2)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		group, ok := retainedLifecycleLogGroup(entry.Name())
		if ok && group == latestGroup {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths, nil
}

// LifecycleLogPaths prefers the current lifecycle log and falls back to the
// latest retained run when disk-pressure cleanup removed the regenerable logs
// root. os.ErrNotExist means the scenario has no readable lifecycle log.
func LifecycleLogPaths(home, scenarioName string) ([]string, error) {
	if err := validateScenarioLogName(scenarioName); err != nil {
		return nil, err
	}
	current, err := ScenarioLifecycleLogPath(home, scenarioName)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(current); err == nil {
		return []string{current}, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	paths, err := LatestRetainedLifecycleRunLogs(home, scenarioName)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no lifecycle log found for scenario %q: %w", scenarioName, os.ErrNotExist)
	}
	return paths, nil
}

func retainedLifecycleLogGroup(filename string) (string, bool) {
	if !strings.HasSuffix(filename, ".log") {
		return "", false
	}
	parts := strings.Split(strings.TrimSuffix(filename, ".log"), ".")
	if len(parts) < 3 {
		return "", false
	}
	runID := strings.Join(parts[:len(parts)-2], ".")
	return runID, runID != ""
}

func validateScenarioLogName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return ErrInvalidLogSelector
	}
	return nil
}
