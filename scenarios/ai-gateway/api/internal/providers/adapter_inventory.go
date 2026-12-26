package providers

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func (a Adapter) ListRoles(ctx context.Context) (Inventory, error) {
	if a.Door != nil {
		return Inventory{Roles: []Role{{Provider: ProviderMetered, Role: "metered", Locality: "remote", Status: "available"}}}, nil
	}
	if a.HTTP != nil {
		return a.HTTP.ListRoles(), nil
	}
	if a.Provider == ProviderMetered {
		return a.listMeteredRoles()
	}
	return a.listPolicyRoles(ctx)
}

func (a Adapter) listMeteredRoles() (Inventory, error) {
	if a.Metered == nil {
		return Inventory{}, &CommandError{Code: "unavailable", Command: a.Provider, ExitCode: -1, Err: errors.New("metered inference client is not configured")}
	}
	return Inventory{Roles: []Role{{Provider: a.Provider, Role: "metered", Locality: "remote", Status: "available"}}}, nil
}

func (a Adapter) listPolicyRoles(ctx context.Context) (Inventory, error) {
	result, err := a.runPolicyRoles(ctx)
	if err != nil {
		return Inventory{}, mapCommandError(a.Provider, err)
	}
	var report rolePolicyReport
	if err := json.Unmarshal([]byte(result.Stdout), &report); err != nil {
		return Inventory{}, &CommandError{Code: "malformed_json", Command: a.command().String(), ExitCode: result.ExitCode, Stderr: result.Stderr, Err: err}
	}
	inventory := Inventory{Roles: make([]Role, 0, len(report.Roles))}
	var currentDigests map[string]string
	if a.Provider == ProviderOllama {
		currentDigests, err = a.ollamaModelDigests(ctx)
		if err != nil {
			inventory.Warnings = append(inventory.Warnings, "Ollama installed model inventory unavailable; model-tag, digest, and rights state remain unknown")
		}
	}
	for _, entry := range report.Roles {
		role, warnings := a.inventoryRole(entry, currentDigests)
		inventory.Warnings = append(inventory.Warnings, warnings...)
		if role != nil {
			inventory.Roles = append(inventory.Roles, *role)
		}
	}
	sort.Slice(inventory.Roles, func(i, j int) bool { return inventory.Roles[i].Role < inventory.Roles[j].Role })
	return inventory, nil
}

func (a Adapter) inventoryRole(entry rolePolicyEntry, currentDigests map[string]string) (*Role, []string) {
	roleName := strings.TrimSpace(entry.Role)
	if roleName == "" {
		return nil, []string{fmt.Sprintf("%s policy returned a role without a name", a.Provider)}
	}
	capabilities := entry.RequiredCapabilities
	if len(capabilities) == 0 {
		capabilities = entry.Capabilities
	}
	var warnings []string
	if len(capabilities) == 0 {
		warnings = append(warnings, fmt.Sprintf("%s role %q has no declared capabilities", a.Provider, roleName))
	}
	model := strings.TrimSpace(entry.Model)
	if a.Provider == ProviderOllama && currentDigests != nil {
		if model == "" {
			warnings = append(warnings, fmt.Sprintf("%s role %q has no configured model identity", a.Provider, roleName))
		} else if digest, exists := currentDigests[model]; !exists {
			warnings = append(warnings, fmt.Sprintf("%s role %q selects model %q that is absent from installed model inventory", a.Provider, roleName, model))
		} else {
			observedDigest := strings.TrimSpace(digest)
			if observedDigest == "" {
				warnings = append(warnings, fmt.Sprintf("%s role %q model %q has no observed installed digest", a.Provider, roleName, model))
			} else if !validRuntimeDigest(observedDigest) {
				warnings = append(warnings, fmt.Sprintf("%s role %q model %q has a malformed observed installed digest; currency is unknown", a.Provider, roleName, model))
			} else if entry.RuntimeIdentity == nil {
				warnings = append(warnings, fmt.Sprintf("%s role %q model %q has no configured runtime artifact identity; currency is unknown", a.Provider, roleName, model))
			} else {
				expectedDigest := strings.TrimSpace(entry.RuntimeIdentity.Digest)
				if expectedDigest == "" {
					warnings = append(warnings, fmt.Sprintf("%s role %q model %q runtime artifact identity has no configured digest; currency is unknown", a.Provider, roleName, model))
				} else if !validRuntimeDigest(expectedDigest) {
					warnings = append(warnings, fmt.Sprintf("%s role %q model %q runtime artifact identity has a malformed digest; currency is unknown", a.Provider, roleName, model))
				} else if expectedDigest != observedDigest {
					warnings = append(warnings, fmt.Sprintf("%s role %q model %q has an installed digest different from its configured runtime identity", a.Provider, roleName, model))
				}
			}
		}
	}
	return &Role{
		Provider: a.Provider, Role: roleName, Model: model,
		Limits: entry.Limits, Placement: entry.Placement,
		Rights: entry.Rights, RuntimeIdentity: entry.RuntimeIdentity,
		ObservedRuntimeDigest: currentDigests[model],
		Capabilities:          sortedUnique(capabilities), InputModalities: parseModalities(entry.Modalities.Input),
		Locality: firstNonEmpty(entry.Locality, a.Locality), Status: firstNonEmpty(entry.Status, "available"),
		PolicySchemaVersion: strings.TrimSpace(entry.SchemaVersion), PolicyFileSHA256: strings.TrimSpace(entry.PolicySHA256),
	}, warnings
}

func validRuntimeDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func (a Adapter) Smoke(ctx context.Context) SmokeResult {
	inventory, err := a.ListRoles(ctx)
	if err != nil {
		var cmdErr *CommandError
		if errors.As(err, &cmdErr) {
			return SmokeResult{Provider: a.Provider, Status: "unavailable", Code: cmdErr.Code, Message: cmdErr.Error(), ExitCode: cmdErr.ExitCode}
		}
		return SmokeResult{Provider: a.Provider, Status: "unavailable", Code: "unknown", Message: err.Error(), ExitCode: -1}
	}
	warnings := append([]string{}, inventory.Warnings...)
	if len(inventory.Roles) == 0 {
		warnings = append(warnings, "provider policy returned zero roles")
		return SmokeResult{Provider: a.Provider, Status: "degraded", Code: "empty_inventory", Message: "provider command responded but returned no roles", Warnings: warnings}
	}
	return SmokeResult{Provider: a.Provider, Status: "available", Code: "ok", Message: fmt.Sprintf("provider policy returned %d role(s)", len(inventory.Roles)), Warnings: warnings}
}

func (a Adapter) runPolicyRoles(ctx context.Context) (Result, error) {
	return a.runner().Run(ctx, a.command())
}

func (a Adapter) ollamaModelDigests(ctx context.Context) (map[string]string, error) {
	command := Command{Name: a.CommandName, Args: []string{"models", "inventory", "--json"}, Timeout: DefaultCommandTimeout, Fact: true}
	result, err := a.runner().Run(ctx, command)
	if err != nil {
		return nil, mapCommandError(a.Provider, err)
	}
	var report struct {
		Models *[]struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &report); err != nil {
		return nil, &CommandError{Code: "malformed_inventory", Command: command.String(), ExitCode: result.ExitCode, Stderr: result.Stderr, Err: err}
	}
	if report.Models == nil {
		return nil, &CommandError{Code: "malformed_inventory", Command: command.String(), ExitCode: result.ExitCode, Stderr: result.Stderr, Err: errors.New("models field is required")}
	}
	digests := make(map[string]string, len(*report.Models))
	for index, model := range *report.Models {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			return nil, &CommandError{Code: "malformed_inventory", Command: command.String(), ExitCode: result.ExitCode, Stderr: result.Stderr, Err: fmt.Errorf("model entry %d has no name", index+1)}
		}
		if _, duplicate := digests[name]; duplicate {
			return nil, &CommandError{Code: "malformed_inventory", Command: command.String(), ExitCode: result.ExitCode, Err: fmt.Errorf("duplicate model identity %q", name)}
		}
		digests[name] = strings.TrimSpace(model.Digest)
	}
	return digests, nil
}

func parseModalities(values []string) []sharedv1.Modality {
	out := make([]sharedv1.Modality, 0, len(values))
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "text":
			out = append(out, sharedv1.Modality_MODALITY_TEXT)
		case "image":
			out = append(out, sharedv1.Modality_MODALITY_IMAGE)
		case "vector":
			out = append(out, sharedv1.Modality_MODALITY_VECTOR)
		case "video":
			out = append(out, sharedv1.Modality_MODALITY_VIDEO)
		case "audio":
			out = append(out, sharedv1.Modality_MODALITY_AUDIO)
		}
	}
	return out
}
