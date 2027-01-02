package mcpcatalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	UpdateReceiptSchemaVersion = 1
	UpdateFreshness            = 7 * 24 * time.Hour
)

// UpdateReceipt records an official package metadata check for one exact
// catalog definition. It is local operational evidence, not an update action.
type UpdateReceipt struct {
	SchemaVersion  int       `json:"schema_version"`
	ServerID       string    `json:"server_id"`
	DefinitionHash string    `json:"definition_hash"`
	ObservedAt     time.Time `json:"observed_at"`
	Pinned         string    `json:"pinned"`
	Latest         string    `json:"latest,omitempty"`
	State          string    `json:"state"`
	Message        string    `json:"message,omitempty"`
}

// UpdateStatus is the latest fresh metadata result for the exact definition.
type UpdateStatus struct {
	State      string    `json:"state"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
	Pinned     string    `json:"pinned,omitempty"`
	Latest     string    `json:"latest,omitempty"`
	Message    string    `json:"message,omitempty"`
}

// SaveUpdateReceipt stores the result atomically with private file
// permissions. It never changes the catalog pin or installs package code.
func SaveUpdateReceipt(catalogPath string, server Server, result UpdateResult, observedAt time.Time) error {
	path, err := updateReceiptPath(catalogPath, server.ID)
	if err != nil {
		return err
	}
	if result.ID != server.ID || result.Pinned != server.Version {
		return errors.New("MCP update result does not match the catalog definition")
	}
	hash, err := Digest([]Server{server})
	if err != nil {
		return err
	}
	receipt := UpdateReceipt{
		SchemaVersion: UpdateReceiptSchemaVersion, ServerID: server.ID,
		DefinitionHash: hash, ObservedAt: observedAt.UTC(), Pinned: result.Pinned,
		Latest: result.Latest, State: result.State, Message: result.Message,
	}
	if err := validateUpdateReceipt(receipt); err != nil {
		return err
	}
	return savePrivateJSON(path, receipt)
}

// LoadUpdateStatus reads only the local receipt. Missing or expired evidence
// is reported as not_checked/stale so inventory remains a local operation.
func LoadUpdateStatus(catalogPath string, server Server, now time.Time) (UpdateStatus, error) {
	path, err := updateReceiptPath(catalogPath, server.ID)
	if err != nil {
		return UpdateStatus{State: "invalid_receipt"}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return UpdateStatus{State: "not_checked"}, nil
	}
	if err != nil {
		return UpdateStatus{State: "receipt_unavailable"}, err
	}
	var receipt UpdateReceipt
	if err := decodeStrict(data, &receipt); err != nil {
		return UpdateStatus{State: "invalid_receipt"}, err
	}
	if err := validateUpdateReceipt(receipt); err != nil {
		return UpdateStatus{State: "invalid_receipt"}, err
	}
	if receipt.ServerID != server.ID {
		return UpdateStatus{State: "invalid_receipt"}, errors.New("MCP update receipt server ID did not match its path")
	}
	status := UpdateStatus{
		State: receipt.State, ObservedAt: receipt.ObservedAt, Pinned: receipt.Pinned,
		Latest: receipt.Latest, Message: receipt.Message,
	}
	hash, err := Digest([]Server{server})
	if err != nil {
		return UpdateStatus{State: "invalid_receipt"}, err
	}
	if receipt.DefinitionHash != hash || receipt.Pinned != server.Version {
		status.State = "stale_config"
		return status, nil
	}
	if receipt.ObservedAt.After(now.Add(5*time.Minute)) || now.Sub(receipt.ObservedAt) > UpdateFreshness {
		status.State = "stale"
	}
	return status, nil
}

func updateReceiptPath(catalogPath, serverID string) (string, error) {
	if !idPattern.MatchString(serverID) {
		return "", fmt.Errorf("invalid MCP ID %q for update receipt", serverID)
	}
	if strings.TrimSpace(catalogPath) == "" {
		return "", errors.New("MCP catalog path is required for an update receipt")
	}
	return filepath.Join(filepath.Dir(catalogPath), "updates", serverID+".json"), nil
}

func validateUpdateReceipt(receipt UpdateReceipt) error {
	if receipt.SchemaVersion != UpdateReceiptSchemaVersion {
		return fmt.Errorf("unsupported MCP update receipt schema version %d", receipt.SchemaVersion)
	}
	if !idPattern.MatchString(receipt.ServerID) {
		return fmt.Errorf("invalid MCP update receipt server ID %q", receipt.ServerID)
	}
	if len(receipt.DefinitionHash) != 64 {
		return errors.New("MCP update receipt definition hash is invalid")
	}
	if receipt.ObservedAt.IsZero() {
		return errors.New("MCP update receipt observation time is missing")
	}
	if strings.TrimSpace(receipt.Pinned) == "" || len(receipt.Pinned) > 128 || len(receipt.Latest) > 128 {
		return errors.New("MCP update receipt version is invalid")
	}
	switch receipt.State {
	case "current":
		if receipt.Latest == "" || receipt.Pinned != receipt.Latest {
			return errors.New("current MCP update receipt must match the pinned version")
		}
	case "version_differs":
		if receipt.Latest == "" || receipt.Pinned == receipt.Latest {
			return errors.New("version-differs MCP update receipt must contain distinct versions")
		}
	case "unknown":
	default:
		return fmt.Errorf("invalid MCP update receipt state %q", receipt.State)
	}
	if len(receipt.Message) > 512 || strings.ContainsAny(receipt.Message, "\x00\r\n") {
		return errors.New("MCP update receipt message is invalid")
	}
	return nil
}
