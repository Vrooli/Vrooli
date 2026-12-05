package schedule

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/api-core/storage"
)

// MaintenanceFileEnv names an operator-owned file shared by deferred workers.
const MaintenanceFileEnv = "VROOLI_COMPUTE_MAINTENANCE_FILE"

const maintenanceFileLimit = 4096

// MaintenancePath resolves the operator's shared file for a worker or CLI.
func MaintenancePath(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if path := strings.TrimSpace(getenv(MaintenanceFileEnv)); path != "" {
		if !filepath.IsAbs(path) {
			return "", errors.New("maintenance file path must be absolute")
		}
		return path, nil
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{EnvGet: getenv})
	if err != nil {
		return "", err
	}
	return resolver.HostStatePath("compute-maintenance.json")
}

// IdleModel names an exact worker its resource owner may release from memory.
type IdleModel struct {
	Resource string `json:"resource"`
	Model    string `json:"model"`
}

var resourceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

// MaintenanceWindow is the operator-authored interval for deferred compute.
type MaintenanceWindow struct {
	Start            time.Time   `json:"start"`
	End              time.Time   `json:"end"`
	AllowInteractive bool        `json:"allow_interactive,omitempty"`
	IdleModels       []IdleModel `json:"idle_models,omitempty"`
}

func (w MaintenanceWindow) validate() error {
	if w.Start.IsZero() || !w.Start.Before(w.End) {
		return errors.New("maintenance window requires an RFC3339 start earlier than end")
	}
	if len(w.IdleModels) > 16 {
		return errors.New("maintenance can release at most 16 named idle models")
	}
	seen := make(map[IdleModel]bool, len(w.IdleModels))
	for _, target := range w.IdleModels {
		if !resourceName.MatchString(target.Resource) || target.Model == "" || len(target.Model) > 160 ||
			strings.IndexFunc(target.Model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return errors.New("idle release requires an exact resource and model name")
		}
		if seen[target] {
			return fmt.Errorf("maintenance repeats idle model %s=%s", target.Resource, target.Model)
		}
		seen[target] = true
	}
	return nil
}

type MaintenanceStatus struct {
	Start            time.Time   `json:"start"`
	End              time.Time   `json:"end"`
	Active           bool        `json:"active"`
	AllowInteractive bool        `json:"allow_interactive,omitempty"`
	IdleModels       []IdleModel `json:"idle_models,omitempty"`
	Error            string      `json:"error,omitempty"`
}

// ReadMaintenance evaluates a single operator-owned window at now.
func ReadMaintenance(path string, now time.Time) (*MaintenanceStatus, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("maintenance file path must be absolute")
	}
	stat, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > maintenanceFileLimit {
		return nil, fmt.Errorf("maintenance window must be a regular file of at most %d bytes", maintenanceFileLimit)
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maintenanceFileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maintenanceFileLimit {
		return nil, fmt.Errorf("maintenance window exceeds %d bytes", maintenanceFileLimit)
	}
	var window MaintenanceWindow
	if err := json.Unmarshal(raw, &window); err != nil {
		return nil, err
	}
	if err := window.validate(); err != nil {
		return nil, err
	}
	return &MaintenanceStatus{
		Start: window.Start, End: window.End, AllowInteractive: window.AllowInteractive, IdleModels: window.IdleModels,
		Active: !now.Before(window.Start) && now.Before(window.End),
	}, nil
}

// WriteMaintenance publishes an evaluated interval as one complete file. A
// scheduler observing concurrent replacement sees either complete interval.
func WriteMaintenance(path string, window MaintenanceWindow) error {
	if err := window.validate(); err != nil {
		return err
	}
	if _, err := maintenanceFileExists(path); err != nil {
		return err
	}
	data, err := json.Marshal(window)
	if err != nil {
		return err
	}
	if len(data)+1 > maintenanceFileLimit {
		return fmt.Errorf("maintenance window exceeds %d bytes", maintenanceFileLimit)
	}
	return storage.WriteFileAtomic(path, append(data, '\n'), 0o600)
}

// ClearMaintenance removes a configured interval. Clearing a missing file
// succeeds so an interrupted operator command can be retried.
func ClearMaintenance(path string) error {
	exists, err := maintenanceFileExists(path)
	if err != nil || !exists {
		return err
	}
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func maintenanceFileExists(path string) (bool, error) {
	if !filepath.IsAbs(path) {
		return false, errors.New("maintenance file path must be absolute")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("maintenance path must refer to a regular file")
	}
	return true, nil
}

// MaintenanceReason explains why a deferred worker must wait. Empty means
// work may start. A malformed configured window gates admissions.
func MaintenanceReason(path string, now time.Time) string {
	return MaintenanceReasonFor(path, now, false)
}

// MaintenanceReasonFor also recognizes an operator window that holds only
// deferred work. Interactive capacity admission still applies.
func MaintenanceReasonFor(path string, now time.Time, interactive bool) string {
	window, err := ReadMaintenance(path, now)
	if err != nil {
		return "maintenance: window unavailable: " + err.Error()
	}
	if window != nil && window.Active && !(interactive && window.AllowInteractive) {
		return "maintenance: paused until " + window.End.Format(time.RFC3339)
	}
	return ""
}
