package mcpcatalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Separate receipts prevent discovery from overwriting a failed call, and
// simultaneous calls to different tools from overwriting each other's state.
// Hash the definition into the file name. No endpoint or query is persisted.
type toolObservation struct {
	Version int               `json:"version"`
	At      time.Time         `json:"at"`
	Inputs  map[string]string `json:"inputs"`
	Outcome string            `json:"outcome,omitempty"`
}

type ToolHealth struct {
	CurrentSchema bool   `json:"current_schema,omitempty"`
	Name          string `json:"name"`
	State         string `json:"state"`
	CheckedAt     string `json:"called_at,omitempty"`
}

func toolPath(path string, server Server, name string) (string, error) {
	if path == "" {
		return "", errors.New("MCP catalog path required")
	}
	hash, err := Digest([]Server{server})
	if err != nil {
		return "", err
	}
	id := sha256.Sum256([]byte(hash + "\x00" + name))
	return filepath.Join(filepath.Dir(path), "tool-health", hex.EncodeToString(id[:])+".json"), nil
}

// Normalize object order and whitespace before fingerprinting the input schema.
// A destructive hint blocks the tool regardless of whether it has been used.
func inputHash(tool PublicTool) (string, error) {
	if tool.Annotations != nil && tool.Annotations.Destructive {
		return "blocked", nil
	}
	var obj map[string]any
	decoder := json.NewDecoder(bytes.NewReader(tool.InputSchema))
	decoder.UseNumber()
	if decoder.Decode(&obj) != nil || obj == nil || decoder.Decode(new(any)) != io.EOF {
		return "", errProbeProtocol
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *PublicSession) record(path string, server Server, name, outcome string, at time.Time) error {
	file, err := toolPath(path, server, name)
	if err != nil {
		return err
	}
	entry := toolObservation{Version: 1, At: at.UTC(), Inputs: map[string]string{}, Outcome: outcome}
	for _, tool := range s.Tools {
		if name != "" && name != tool.Name || !containsString(server.ExpectedTools, tool.Name) {
			continue
		}
		hash, err := inputHash(tool)
		if err != nil {
			return err
		}
		entry.Inputs[tool.Name] = hash
	}
	return savePrivateJSON(file, entry)
}

// SavePublicDiscovery shares the protocol receipt with vrooli mcp probe.
// Keep schema fingerprints separate so old probe readers remain compatible.
func SavePublicDiscovery(path string, server Server, session *PublicSession, at time.Time) error {
	var probe ProbeResult
	if session != nil {
		probe = session.Observation
		if err := session.record(path, server, "", "", at); err != nil {
			return err
		}
	}
	return SaveProbeReceipt(path, server, probe, session != nil, at)
}

type publicCall struct{ name, state string }

// SaveCallReceipt ignores local validation failures. They are not evidence
// about the provider and must not erase evidence of the last actual call.
func (s *PublicSession) SaveCallReceipt(path string, server Server, at time.Time) error {
	call := s.outcome.Load()
	if call == nil {
		return nil
	}
	return s.record(path, server, call.name, call.state, at)
}

func readObservation(path string, server Server, name string, now time.Time) (toolObservation, error) {
	var entry toolObservation
	file, err := toolPath(path, server, name)
	if err != nil {
		return entry, err
	}
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return entry, nil
	}
	if err != nil {
		return entry, err
	}
	defer f.Close()
	const maxBytes = 32 << 10
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes || decodeStrict(raw, &entry) != nil || entry.Version != 1 || entry.At.IsZero() || entry.At.After(now.Add(5*time.Minute)) || entry.Inputs == nil {
		return toolObservation{}, errProbeProtocol
	}
	if name == "" {
		if entry.Outcome != "" {
			return toolObservation{}, errProbeProtocol
		}
	} else if len(entry.Inputs) != 1 || entry.Inputs[name] == "" || (entry.Outcome != "failed" && entry.Outcome != "succeeded") {
		return toolObservation{}, errProbeProtocol
	}
	for key, value := range entry.Inputs {
		if !containsString(server.ExpectedTools, key) {
			return toolObservation{}, errProbeProtocol
		}
		if name == "" && value == "blocked" {
			continue
		}
		if b, err := hex.DecodeString(value); err != nil || len(b) != sha256.Size {
			return toolObservation{}, errProbeProtocol
		}
	}
	return entry, nil
}

// ToolHealth reads only the callable tools of reviewed public and account servers.
func (c Catalog) ToolHealth(path, id string, now time.Time) ([]ToolHealth, error) {
	server, ok := c.PublicToolServer(id)
	if !ok {
		server, ok = c.Lookup(id)
		if !ok || !server.ReviewedAccount() {
			return nil, nil
		}
	}
	latest, err := readObservation(path, server, "", now)
	if err != nil {
		return nil, err
	}
	rows := make([]ToolHealth, 0, len(server.ExpectedTools))
	for _, name := range server.ExpectedTools {
		if !server.AllowPublicCalls && !server.AllowsAccountTool(name) {
			continue
		}
		entry, err := readObservation(path, server, name, now)
		if err != nil {
			return nil, err
		}
		row := ToolHealth{Name: name, State: entry.Outcome, CurrentSchema: ProbeIsCurrent(latest.At, now) && latest.Inputs[name] != "" && latest.Inputs[name] != "blocked"}
		if !entry.At.IsZero() {
			row.CheckedAt = entry.At.Format(time.RFC3339)
		}
		switch {
		case latest.Inputs[name] == "blocked":
			row.State = "blocked"
		case entry.At.IsZero():
			row.State = "not_called"
		case now.Sub(entry.At) > ProbeFreshness:
			row.State = "stale"
		case latest.At.IsZero() || latest.Inputs[name] == "":
			row.State = "unverified"
		case latest.Inputs[name] != entry.Inputs[name]:
			row.State = "schema_changed"
		}
		rows = append(rows, row)
	}
	return rows, nil
}
