// Command gen-endpoints writes the endpoint catalog from what the modules serve and
// from the commands in cli/manifest.json. A row nobody serves disappears; a new one
// appears by itself.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
)

type catalog struct {
	Schema      string                      `json:"$schema"`
	Version     string                      `json:"version"`
	Service     string                      `json:"service"`
	Categories  []string                    `json:"categories"`
	CLICommands []cliCommand                `json:"cli_commands"`
	Endpoints   []module.EndpointDescriptor `json:"endpoints"`
}

type cliCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	EndpointID  string `json:"endpoint_id"`
}

func main() {
	output := flag.String("output", "../.vrooli/endpoints.json", "endpoint catalog to validate")
	commands := flag.String("commands", "../cli/manifest.json", "manifest of the commands")
	check := flag.Bool("check", false, "validate without writing")
	flag.Parse()
	if err := generate(*output, *commands, *check); err != nil {
		fmt.Fprintf(os.Stderr, "gen-endpoints: %v\n", err)
		os.Exit(1)
	}
}

func generate(outputPath, commandsPath string, check bool) error {
	served := modules.AllEndpoints()
	if err := validateTransport(served); err != nil {
		return err
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", outputPath, err)
	}
	// The rows are replaced, so whatever shape they had does not matter.
	var current struct {
		catalog
		Endpoints   json.RawMessage `json:"endpoints"`
		CLICommands json.RawMessage `json:"cli_commands"`
	}
	if err := json.Unmarshal(data, &current); err != nil {
		return fmt.Errorf("decode %s: %w", outputPath, err)
	}
	next := current.catalog
	next.Endpoints = served
	if next.CLICommands, err = commandsFor(commandsPath, served); err != nil {
		return err
	}
	if check {
		want, marshalErr := json.Marshal(next)
		if marshalErr != nil {
			return fmt.Errorf("encode generated endpoint catalog: %w", marshalErr)
		}
		var wantJSON, gotJSON any
		if err := json.Unmarshal(want, &wantJSON); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &gotJSON); err != nil {
			return fmt.Errorf("decode %s: %w", outputPath, err)
		}
		if !bytes.Equal(mustJSON(wantJSON), mustJSON(gotJSON)) {
			return fmt.Errorf("%s is stale; run gen-endpoints", outputPath)
		}
		return nil
	}
	data, err = json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", outputPath, err)
	}
	return os.WriteFile(outputPath, append(data, '\n'), 0o644)
}

// commandsFor lists each command that is one call, with the endpoint it calls. A
// command that does more has no single endpoint and is left out.
func commandsFor(path string, served []module.EndpointDescriptor) ([]cliCommand, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var manifest struct {
		Groups []struct {
			Name     string `json:"name"`
			Flat     bool   `json:"flat"`
			Commands []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Binding     struct {
					Service string `json:"service"`
					Method  string `json:"method"`
				} `json:"binding"`
			} `json:"commands"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	// cli-core owns the one command that is not in the manifest.
	commands := []cliCommand{{Name: "status", Description: "Check that the server answers", EndpointID: "health"}}
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			if command.Binding.Method == "" {
				continue
			}
			call := "." + command.Binding.Service + "/" + command.Binding.Method
			at := slices.IndexFunc(served, func(endpoint module.EndpointDescriptor) bool { return strings.HasSuffix(endpoint.Path, call) })
			if at < 0 {
				return nil, fmt.Errorf("command %s %s calls %s, and nothing serves it", group.Name, command.Name, call[1:])
			}
			name := command.Name
			if !group.Flat {
				name = group.Name + " " + name
			}
			commands = append(commands, cliCommand{Name: name, Description: command.Description, EndpointID: served[at].ID})
		}
	}
	return commands, nil
}

func mustJSON(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}

func validateTransport(endpoints []module.EndpointDescriptor) error {
	for _, endpoint := range endpoints {
		if strings.HasPrefix(endpoint.Path, "/vrooli.") {
			continue
		}
		if endpoint.RESTException == nil || !validRESTReason(endpoint.RESTException.Reason) {
			return fmt.Errorf("endpoint %q has path %q without a canonical RESTException", endpoint.ID, endpoint.Path)
		}
		payloads := endpoint.RESTException.ProtoPayloads
		if payloads == nil {
			return fmt.Errorf("REST endpoint %q must describe its payloads", endpoint.ID)
		}
		for _, role := range []struct {
			name    string
			payload module.RESTPayload
		}{{"request", payloads.Request}, {"response", payloads.Response}, {"error", payloads.Error}} {
			if role.payload.Transport == "" || role.payload.Conformance == "" {
				return fmt.Errorf("REST endpoint %q must describe its %s payload", endpoint.ID, role.name)
			}
		}
	}
	return nil
}

func validRESTReason(reason module.RESTReason) bool {
	switch reason {
	case module.RESTReasonMultipartUpload, module.RESTReasonWebhookReceiver,
		module.RESTReasonThirdPartyShape, module.RESTReasonOpsProbe:
		return true
	default:
		return false
	}
}
