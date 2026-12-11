package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// DynamicToolSpec describes a single operation offered by the managed owner.
// App-server receives only the public definition, never the operation's
// destination, credentials or authorization state.
type DynamicToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// DynamicToolCatalog is an immutable snapshot of an owner's tool definitions.
// The zero value offers no tools.
type DynamicToolCatalog struct {
	definitions json.RawMessage
	names       map[string]struct{}
}

type DynamicToolCall struct {
	ThreadID  string
	TurnID    string
	CallID    string
	Name      string
	Arguments json.RawMessage
}

// DecodeDynamicToolCall validates the provider-supplied coordinates against
// the current owner and its active turn before any operation handler runs.
func (o *ManagedOwner) DecodeDynamicToolCall(params json.RawMessage) (DynamicToolCall, error) {
	var wire struct {
		Namespace json.RawMessage `json:"namespace"`
		ThreadID  string          `json:"threadId"`
		TurnID    string          `json:"turnId"`
		CallID    string          `json:"callId"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(params)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return DynamicToolCall{}, fmt.Errorf("decode provider tool call: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return DynamicToolCall{}, errors.New("provider tool call contains trailing JSON")
	}
	if len(wire.Namespace) > 0 && string(wire.Namespace) != "null" {
		return DynamicToolCall{}, errors.New("provider tool call namespace is unsupported")
	}
	if wire.ThreadID == "" || wire.TurnID == "" || wire.CallID == "" || !o.HasDynamicTool(wire.Tool) {
		return DynamicToolCall{}, errors.New("provider tool call is outside the current owner catalog")
	}
	if o == nil || o.closing.Load() {
		return DynamicToolCall{}, ErrClosed
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	if wire.ThreadID != o.threadID {
		return DynamicToolCall{}, ErrGenerationChanged
	}
	if wire.TurnID != o.activeTurnID || wire.TurnID == "" {
		return DynamicToolCall{}, ErrTurnChanged
	}
	var arguments map[string]json.RawMessage
	if len(wire.Arguments) == 0 || json.Unmarshal(wire.Arguments, &arguments) != nil || arguments == nil {
		return DynamicToolCall{}, errors.New("provider tool arguments must be a JSON object")
	}
	return DynamicToolCall{
		ThreadID:  wire.ThreadID,
		TurnID:    wire.TurnID,
		CallID:    wire.CallID,
		Name:      wire.Tool,
		Arguments: append(json.RawMessage(nil), wire.Arguments...),
	}, nil
}

func NewDynamicToolCatalog(specs []DynamicToolSpec) (DynamicToolCatalog, error) {
	if len(specs) == 0 {
		return DynamicToolCatalog{}, nil
	}
	names := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Name) != spec.Name || strings.TrimSpace(spec.Description) == "" {
			return DynamicToolCatalog{}, fmt.Errorf("dynamic tool requires a name and description")
		}
		if _, exists := names[spec.Name]; exists {
			return DynamicToolCatalog{}, fmt.Errorf("duplicate dynamic tool %q", spec.Name)
		}
		var schema struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || schema.Type != "object" {
			return DynamicToolCatalog{}, fmt.Errorf("dynamic tool %q requires an object input schema", spec.Name)
		}
		names[spec.Name] = struct{}{}
	}
	definitions, err := json.Marshal(specs)
	if err != nil {
		return DynamicToolCatalog{}, fmt.Errorf("snapshot dynamic tool definitions: %w", err)
	}
	return DynamicToolCatalog{definitions: definitions, names: names}, nil
}
