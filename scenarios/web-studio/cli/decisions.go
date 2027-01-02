package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

//go:embed research.json
var researchPolicies []byte

func researchInstruction(mode string) (string, error) {
	var policies map[string]string
	if err := json.Unmarshal(researchPolicies, &policies); err != nil {
		return "", err
	}
	if task := policies[mode]; task != "" {
		return task, nil
	}
	return "", fmt.Errorf("--research must be online, local or off")
}

func readDecisions(path string) (json.RawMessage, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var doc struct {
		Version int
		Fields  []struct {
			ID, Label, Group, Origin, Guidance, Source string
			Value                                      json.RawMessage
		}
	}
	if !utf8.Valid(raw) {
		return nil, "", fmt.Errorf("--decisions requires UTF-8 JSON")
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", fmt.Errorf("--decisions: %w", err)
	}
	if doc.Version != 1 || doc.Fields == nil {
		return nil, "", fmt.Errorf("--decisions requires version 1 and a fields array")
	}
	seen := map[string]bool{}
	var lines []string
	for i, f := range doc.Fields {
		id := strings.TrimSpace(f.ID)
		if id == "" || strings.TrimSpace(f.Label) == "" || strings.TrimSpace(f.Group) == "" || strings.TrimSpace(f.Origin) == "" || f.Value == nil {
			return nil, "", fmt.Errorf("--decisions fields[%d] requires id, label, group, origin and value", i)
		}
		if seen[id] {
			return nil, "", fmt.Errorf("--decisions duplicate field id %q", id)
		}
		seen[id] = true
		value := string(f.Value)
		if f.Value[0] == '"' {
			if err := json.Unmarshal(f.Value, &value); err != nil {
				return nil, "", err
			}
		}
		provenance := f.Origin
		if f.Source != "" {
			provenance += ", " + f.Source
		}
		line := fmt.Sprintf("- %s / %s (%s): %s", f.Group, f.Label, provenance, value)
		if f.Guidance != "" {
			line += "\n  " + f.Guidance
		}
		lines = append(lines, line)
	}
	return raw, strings.Join(lines, "\n"), nil
}

//go:embed motion.json
var motionPolicy []byte

//go:embed design-standard.txt
var designStandard string

func motionInstruction(requested string, decisions json.RawMessage) (string, string, error) {
	return policyInstruction("motion", motionPolicy, requested, decisions)
}

//go:embed ambition.json
var ambitionPolicy []byte

func ambitionInstruction(requested string, decisions json.RawMessage) (string, string, error) {
	return policyInstruction("ambition", ambitionPolicy, requested, decisions)
}

// policyInstruction resolves one named creative policy from its flag, the
// decisions document or the policy's own default, in that order.
func policyInstruction(name string, policy []byte, requested string, decisions json.RawMessage) (string, string, error) {
	var def struct {
		ID, Default, Guidance string
		Options               []struct{ ID, Value string }
	}
	if err := json.Unmarshal(policy, &def); err != nil {
		return "", "", err
	}
	if len(decisions) > 0 {
		var doc struct {
			Fields []struct {
				ID    string
				Value json.RawMessage
			}
		}
		if err := json.Unmarshal(decisions, &doc); err != nil {
			return "", "", err
		}
		for _, f := range doc.Fields {
			if f.ID != def.ID {
				continue
			}
			var choice struct{ ID string }
			if json.Unmarshal(f.Value, &choice) != nil || choice.ID == "" {
				return "", "", fmt.Errorf("invalid %s choice", def.ID)
			}
			if requested != "" && requested != choice.ID {
				return "", "", fmt.Errorf("conflicting %s modes in --decisions and --%s", name, name)
			}
			requested = choice.ID
		}
	}
	if requested == "" {
		requested = def.Default
	}
	for _, option := range def.Options {
		if option.ID == requested {
			return requested, option.Value + "\n" + def.Guidance, nil
		}
	}
	return "", "", fmt.Errorf("unknown %s mode %q", name, requested)
}
