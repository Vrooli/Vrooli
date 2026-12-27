package support

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// CLIName is the invocation name used in retrieval hints and next-command strings.
const CLIName = "vrooli-onboarding"

// RequestProto performs the shared JSON-over-Connect request used by typed CLI
// domains. Domain packages supply only their procedure, messages, and error
// label; transport and protobuf handling remain one implementation.
func RequestProto(core *cliapp.ScenarioApp, procedure string, message, response proto.Message, label string) error {
	payload, err := protojson.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode %s request: %w", label, err)
	}
	body, err := core.RequestRoot("POST", procedure, nil, payload)
	if err != nil {
		return err
	}
	if err := protojson.Unmarshal(body, response); err != nil {
		return fmt.Errorf("decode %s response: %w", label, err)
	}
	return nil
}

// PrintProto renders a typed response consistently for CLI JSON output.
func PrintProto(writer io.Writer, message proto.Message, label string) error {
	body, err := (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(message)
	if err != nil {
		return fmt.Errorf("render %s response: %w", label, err)
	}
	_, err = fmt.Fprintln(writer, string(body))
	return err
}

// ReadJSONFile reads one JSON document.
func ReadJSONFile(path string) (json.RawMessage, error) {
	if path = strings.TrimSpace(path); path == "" {
		return nil, fmt.Errorf("a JSON file path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("%s is not JSON", path)
	}
	return data, nil
}
