package mcpcatalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	ProbeReceiptSchemaVersion   = 2
	ProbeReceiptPreviousVersion = 1
	ProbeFreshness              = 24 * time.Hour
)

// ProbeReceipt stores bounded protocol evidence for one exact server
// definition. It contains no command, environment, credentials, stderr, or
// tool schemas.
type ProbeReceipt struct {
	SchemaVersion   int       `json:"schema_version"`
	ServerID        string    `json:"server_id"`
	DefinitionHash  string    `json:"definition_hash"`
	ObservedAt      time.Time `json:"observed_at"`
	State           string    `json:"state"`
	Protocol        string    `json:"protocol,omitempty"`
	ToolCount       int       `json:"tool_count,omitempty"`
	ToolSurface     string    `json:"tool_surface,omitempty"`
	UnexpectedTools []string  `json:"unexpected_tools,omitempty"`
	MissingTools    []string  `json:"missing_tools,omitempty"`
}

type ProbeStatus struct {
	State           string    `json:"state"`
	ObservedAt      time.Time `json:"observed_at,omitempty"`
	Protocol        string    `json:"protocol,omitempty"`
	ToolCount       int       `json:"tool_count,omitempty"`
	ToolSurface     string    `json:"tool_surface,omitempty"`
	UnexpectedTools []string  `json:"unexpected_tools,omitempty"`
	MissingTools    []string  `json:"missing_tools,omitempty"`
}

// SaveProbeReceipt atomically stores a protocol-only observation beside the
// user's MCP catalog, under private directory and file permissions.
func SaveProbeReceipt(catalogPath string, server Server, result ProbeResult, succeeded bool, observedAt time.Time) error {
	var failure error
	if !succeeded {
		failure = errors.New("unspecified probe failure")
	}
	return SaveProbeOutcome(catalogPath, server, result, failure, observedAt)
}

// ProbeState classifies the exchange without persisting provider error text.
func ProbeState(probeErr error) string {
	if probeErr == nil {
		return "protocol_ok"
	}
	if errors.Is(probeErr, errProbeHTTPAuth) {
		return "access_denied"
	}
	return "probe_failed"
}

func SaveProbeOutcome(catalogPath string, server Server, result ProbeResult, probeErr error, observedAt time.Time) error {
	state := ProbeState(probeErr)
	succeeded := probeErr == nil
	// A failed exchange may have produced partial or untrusted metadata. Keep
	// the durable receipt as an outcome only; never present partial protocol or
	// tool evidence as if it came from a completed discovery.
	if !succeeded {
		result = ProbeResult{}
	}
	if result.ToolCount < 0 || result.ToolCount > maxProbeTools {
		return errors.New("MCP probe tool count is out of range")
	}
	if succeeded && result.ToolCount != len(result.ToolNames) {
		return errors.New("MCP probe tool count does not match its tool names")
	}
	path, err := probeReceiptPath(catalogPath, server.ID)
	if err != nil {
		return err
	}
	definitionHash, err := Digest([]Server{server})
	if err != nil {
		return err
	}
	receipt := ProbeReceipt{
		SchemaVersion:  ProbeReceiptSchemaVersion,
		ServerID:       server.ID,
		DefinitionHash: definitionHash,
		ObservedAt:     observedAt.UTC(),
		State:          state,
		Protocol:       result.ProtocolVersion,
		ToolCount:      result.ToolCount,
	}
	if succeeded && len(server.ExpectedTools) > 0 {
		receipt.ToolSurface = "matches_expected"
		receipt.UnexpectedTools, receipt.MissingTools = server.CompareInventory(result.ToolNames)
		if len(receipt.UnexpectedTools) > 0 || len(receipt.MissingTools) > 0 {
			receipt.ToolSurface = "differs_from_expected"
		}
	}
	if err := validateProbeReceipt(receipt); err != nil {
		return err
	}
	return savePrivateJSON(path, receipt)
}

// LoadProbeStatus returns local evidence only if it still describes the exact
// catalog definition and is fresh. It never contacts or starts a server.
func LoadProbeStatus(catalogPath string, server Server, now time.Time) (ProbeStatus, error) {
	path, err := probeReceiptPath(catalogPath, server.ID)
	if err != nil {
		return ProbeStatus{State: "invalid_receipt"}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ProbeStatus{State: "not_probed"}, nil
	}
	if err != nil {
		return ProbeStatus{State: "receipt_unavailable"}, err
	}
	var receipt ProbeReceipt
	if err := decodeStrict(data, &receipt); err != nil {
		return ProbeStatus{State: "invalid_receipt"}, err
	}
	if err := validateProbeReceipt(receipt); err != nil {
		return ProbeStatus{State: "invalid_receipt"}, err
	}
	if receipt.ServerID != server.ID {
		return ProbeStatus{State: "invalid_receipt"}, errors.New("MCP probe receipt server ID did not match its path")
	}
	status := ProbeStatus{State: receipt.State, ObservedAt: receipt.ObservedAt, Protocol: receipt.Protocol, ToolCount: receipt.ToolCount, ToolSurface: receipt.ToolSurface, UnexpectedTools: receipt.UnexpectedTools, MissingTools: receipt.MissingTools}
	definitionHash, err := Digest([]Server{server})
	if err != nil {
		return ProbeStatus{State: "invalid_receipt"}, err
	}
	if receipt.DefinitionHash != definitionHash {
		status.State = "stale_config"
		return status, nil
	}
	if !ProbeIsCurrent(receipt.ObservedAt, now) {
		status.State = "stale"
	}
	return status, nil
}

// ProbeIsCurrent applies the same expiration and clock skew allowance to
// local receipts and redacted observations read through Integration Hub.
func ProbeIsCurrent(observed, now time.Time) bool {
	return !observed.IsZero() && !observed.After(now.Add(5*time.Minute)) && now.Sub(observed) <= ProbeFreshness
}

func probeReceiptPath(catalogPath, serverID string) (string, error) {
	if !idPattern.MatchString(serverID) {
		return "", fmt.Errorf("invalid MCP ID %q for probe receipt", serverID)
	}
	if strings.TrimSpace(catalogPath) == "" {
		return "", errors.New("MCP catalog path is required for a probe receipt")
	}
	return filepath.Join(filepath.Dir(catalogPath), "probes", serverID+".json"), nil
}

func validateProbeReceipt(receipt ProbeReceipt) error {
	if receipt.SchemaVersion != ProbeReceiptSchemaVersion && receipt.SchemaVersion != ProbeReceiptPreviousVersion {
		return fmt.Errorf("unsupported MCP probe receipt schema version %d", receipt.SchemaVersion)
	}
	if !idPattern.MatchString(receipt.ServerID) {
		return fmt.Errorf("invalid MCP probe receipt server ID %q", receipt.ServerID)
	}
	if len(receipt.DefinitionHash) != 64 {
		return errors.New("MCP probe receipt definition hash is invalid")
	}
	if receipt.ObservedAt.IsZero() {
		return errors.New("MCP probe receipt observation time is missing")
	}
	if receipt.State != "protocol_ok" && receipt.State != "probe_failed" && receipt.State != "access_denied" {
		return fmt.Errorf("invalid MCP probe receipt state %q", receipt.State)
	}
	if receipt.State != "protocol_ok" && (receipt.Protocol != "" || receipt.ToolCount != 0 || receipt.ToolSurface != "" || len(receipt.UnexpectedTools) != 0 || len(receipt.MissingTools) != 0) {
		return errors.New("failed MCP probe receipt contains protocol evidence")
	}
	if receipt.State == "protocol_ok" && receipt.Protocol == "" {
		return errors.New("successful MCP probe receipt is missing the negotiated protocol")
	}
	if receipt.SchemaVersion == ProbeReceiptSchemaVersion && receipt.State == "protocol_ok" {
		if receipt.ToolSurface == "matches_expected" && (len(receipt.UnexpectedTools) != 0 || len(receipt.MissingTools) != 0) {
			return errors.New("matching MCP probe receipt contains tool differences")
		}
		if receipt.ToolSurface == "differs_from_expected" && len(receipt.UnexpectedTools)+len(receipt.MissingTools) == 0 {
			return errors.New("changed MCP probe receipt is missing tool differences")
		}
	}
	if receipt.ToolCount < 0 || receipt.ToolCount > 10000 {
		return errors.New("MCP probe receipt tool count is out of range")
	}
	if receipt.ToolSurface != "" && receipt.ToolSurface != "matches_expected" && receipt.ToolSurface != "differs_from_expected" {
		return fmt.Errorf("invalid MCP probe tool surface state %q", receipt.ToolSurface)
	}
	if len(receipt.UnexpectedTools)+len(receipt.MissingTools) > maxExpectedTools {
		return errors.New("MCP probe tool surface difference is out of range")
	}
	for _, name := range append(append([]string(nil), receipt.UnexpectedTools...), receipt.MissingTools...) {
		if name == "" || len(name) > maxToolNameBytes || strings.ContainsAny(name, "\x00\r\n") {
			return errors.New("MCP probe tool surface contains an invalid tool name")
		}
	}
	if len(receipt.Protocol) > 32 || strings.ContainsAny(receipt.Protocol, "\x00\r\n") {
		return errors.New("MCP probe receipt protocol value is invalid")
	}
	return nil
}

// CompareToolNames returns sorted names present in only one of the two tool sets.
func CompareToolNames(expected, observed []string) (unexpected, missing []string) {
	expectedSet := make(map[string]bool, len(expected))
	observedSet := make(map[string]bool, len(observed))
	for _, name := range expected {
		expectedSet[name] = true
	}
	for _, name := range observed {
		observedSet[name] = true
	}
	for name := range observedSet {
		if !expectedSet[name] {
			unexpected = append(unexpected, name)
		}
	}
	for name := range expectedSet {
		if !observedSet[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(unexpected)
	sort.Strings(missing)
	return unexpected, missing
}

// CompareInventory checks the complete discovery response, including known
// tools intentionally excluded from the callable surface.
func (s Server) CompareInventory(observed []string) (unexpected, missing []string) {
	return CompareToolNames(s.inventory(), observed)
}
