package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/process"
)

type CompanionStatus struct {
	Name     string `json:"name"`
	Port     int    `json:"port,omitempty"`
	Required bool   `json:"required"`
	PID      int    `json:"pid,omitempty"`
	Alive    bool   `json:"alive"`
	Failed   bool   `json:"failed,omitempty"`
	Failure  string `json:"failure,omitempty"`
}

// ResourceProcessRecord is the durable ownership projection written for a
// detached resource companion. The PID-file modification time bounds process
// creation because startCompanion writes the file immediately after Start.
type ResourceProcessRecord struct {
	Resource  string
	Name      string
	PID       int
	StartedAt time.Time
}

// ReadResourceProcessRecords reads the companion PID authority under the
// runtime-home processes tree. Malformed individual files are stale evidence
// and are skipped; an unreadable authority root is returned as an error.
func ReadResourceProcessRecords(home string) ([]ResourceProcessRecord, error) {
	root, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyProcesses)
	if err != nil {
		return nil, err
	}
	resourceRoot := filepath.Join(root, "resources")
	resourcesEntries, err := os.ReadDir(resourceRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []ResourceProcessRecord{}, nil
		}
		return nil, err
	}
	records := make([]ResourceProcessRecord, 0)
	for _, resourceEntry := range resourcesEntries {
		if !resourceEntry.IsDir() {
			continue
		}
		companionEntries, err := os.ReadDir(filepath.Join(resourceRoot, resourceEntry.Name()))
		if err != nil {
			continue
		}
		for _, companionEntry := range companionEntries {
			if companionEntry.IsDir() || filepath.Ext(companionEntry.Name()) != ".pid" {
				continue
			}
			pidPath := filepath.Join(resourceRoot, resourceEntry.Name(), companionEntry.Name())
			pid, ok := readCompanionPID(pidPath)
			if !ok {
				continue
			}
			info, err := companionEntry.Info()
			if err != nil {
				continue
			}
			records = append(records, ResourceProcessRecord{
				Resource:  resourceEntry.Name(),
				Name:      strings.TrimSuffix(companionEntry.Name(), ".pid"),
				PID:       pid,
				StartedAt: info.ModTime(),
			})
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Resource == records[j].Resource {
			return records[i].Name < records[j].Name
		}
		return records[i].Resource < records[j].Resource
	})
	return records, nil
}

func stopCompanion(resourceName string, c ResourceCompanion) error {
	dir, err := resolveCompanionDir(resourceName)
	if err != nil {
		return err
	}
	pidPath := filepath.Join(dir, c.Name+".pid")
	pid, ok := readCompanionPID(pidPath)
	if !ok {
		clearCompanionCrashState(dir, c.Name)
		return nil // nothing tracked — already stopped
	}
	if process.IsPIDRunning(pid) {
		if err := terminateCompanion(pid); err != nil {
			return err
		}
		// Signal delivery is not completion. A proxy may hold the public port
		// while it drains, so retain its ownership record until it has exited.
		deadline := time.Now().Add(companionStopTimeout)
		for process.IsPIDRunning(pid) {
			if time.Now().After(deadline) {
				return fmt.Errorf("companion %s pid %d did not exit within %s; ownership retained", c.Name, pid, companionStopTimeout)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	clearCompanionCrashState(dir, c.Name)
	_ = os.Remove(filepath.Join(dir, c.Name+".state"))
	return os.Remove(pidPath)
}

func companionStatuses(resourceName string, companions []ResourceCompanion) ([]CompanionStatus, error) {
	if len(companions) == 0 {
		return nil, nil
	}
	dir, err := resolveCompanionDir(resourceName)
	if err != nil {
		return nil, err
	}
	statuses := make([]CompanionStatus, 0, len(companions))
	for _, c := range companions {
		boundCompanionLog(filepath.Join(dir, c.Name+".log"), tuning.CompanionLogMaxBytes())
		pid, _ := readCompanionPID(filepath.Join(dir, c.Name+".pid"))
		failed, failure := readCompanionFailure(dir, c.Name)
		statuses = append(statuses, CompanionStatus{
			Name:     c.Name,
			Port:     c.Port,
			Required: c.Required,
			PID:      pid,
			Alive:    pid > 0 && process.IsPIDRunning(pid),
			Failed:   failed,
			Failure:  failure,
		})
		if pid > 0 && !process.IsPIDRunning(pid) {
			_ = os.Remove(filepath.Join(dir, c.Name+".pid"))
		}
	}
	return statuses, nil
}

func downCompanions(statuses []CompanionStatus) []CompanionStatus {
	down := make([]CompanionStatus, 0)
	for _, status := range statuses {
		if !status.Alive {
			down = append(down, status)
		}
	}
	return down
}

func requiredDownCompanions(statuses []CompanionStatus) []CompanionStatus {
	down := make([]CompanionStatus, 0)
	for _, status := range statuses {
		if status.Required && !status.Alive {
			down = append(down, status)
		}
	}
	return down
}

func companionDownMessage(resourceName string, down []CompanionStatus) string {
	if len(down) == 0 {
		return scenarioruntime.HealthStatusHealthy
	}
	parts := make([]string, 0, len(down))
	for _, status := range down {
		label := strings.TrimSpace(status.Name)
		if label == "" {
			label = "unnamed"
		}
		if status.Port > 0 {
			label = fmt.Sprintf("%s companion down (port %d)", label, status.Port)
		} else {
			label = fmt.Sprintf("%s companion down", label)
		}
		if status.Failed {
			if strings.TrimSpace(status.Failure) != "" {
				label += ": " + status.Failure
			} else {
				label += ": crash-loop cap reached"
			}
		}
		parts = append(parts, label)
	}
	message := "running; " + strings.Join(parts, "; ")
	if resourceName == "whisper" {
		message += " - STT unavailable, capacity reporting blind"
	}
	return message
}
