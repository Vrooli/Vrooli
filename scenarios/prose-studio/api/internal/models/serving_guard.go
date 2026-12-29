package models

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
)

// servingForgeArgv is the reviewed, typed validation for the only Model Forge
// variants/adapters operations Prose Studio may invoke. It intentionally
// rejects serving-policy planning/apply commands so private promotion cannot
// edit global provider or gateway policy files.
type servingCommandSpec struct {
	values   map[string]func(string) bool
	required []string
}

var servingModelValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)

func servingForgeGroup(value string) bool {
	return value == "variants" || value == "adapters"
}

func validServingIdentifier(value string) bool {
	return resourceID.MatchString(value)
}

func validServingPath(value string) bool {
	return filepath.IsAbs(value) && filepath.Clean(value) == value && servingForgeText(value)
}

func validServingOllamaTarget(value string) bool {
	return value == "ollama"
}

func validServingModel(value string) bool {
	return servingModelValue.MatchString(value)
}

func servingForgeText(value string) bool {
	if len(value) == 0 || len(value) > 4096 || strings.HasPrefix(value, "-") {
		return false
	}
	return stringsValidUTF8ControlFree(value)
}

func servingCommandSpecs() map[string]servingCommandSpec {
	return map[string]servingCommandSpec{
		"adapters check": {
			values: map[string]func(string) bool{
				"--id":     validServingIdentifier,
				"--target": validServingOllamaTarget,
				"--root":   validServingPath,
			},
			required: []string{"--id", "--target"},
		},
		"adapters materialize": {
			values: map[string]func(string) bool{
				"--id":         validServingIdentifier,
				"--target":     validServingOllamaTarget,
				"--base-model": validServingModel,
				"--model-id":   validServingModel,
				"--out":        validServingPath,
				"--root":       validServingPath,
			},
			required: []string{"--id", "--target", "--base-model", "--out"},
		},
		"variants promote": {
			values: map[string]func(string) bool{
				"--job":  validServingIdentifier,
				"--role": validServingIdentifier,
				"--id":   validServingIdentifier,
				"--root": validServingPath,
			},
			required: []string{"--job", "--role"},
		},
		"variants rollback": {
			values: map[string]func(string) bool{
				"--role":   validServingIdentifier,
				"--reason": servingForgeText,
				"--root":   validServingPath,
			},
			required: []string{"--role", "--reason"},
		},
	}
}

func servingForgeArgv(args []string) ([]string, error) {
	if len(args) < 2 || !servingForgeGroup(args[0]) {
		return nil, errors.New("unsupported Model Forge command")
	}
	spec, ok := servingCommandSpecs()[args[0]+" "+args[1]]
	if !ok {
		return nil, errors.New("unsupported Model Forge command")
	}
	argv, seen, err := parseServingForgeArgs(args, spec)
	if err != nil || !servingRequiredSeen(spec.required, seen) {
		return nil, errors.New("invalid Model Forge argument")
	}
	return argv, nil
}

func parseServingForgeArgs(args []string, spec servingCommandSpec) ([]string, map[string]bool, error) {
	argv := []string{args[0], args[1]}
	seen := map[string]bool{}
	for i := 2; i < len(args); i++ {
		flag := args[i]
		if flag == "--json" {
			if seen[flag] {
				return nil, nil, errors.New("duplicate flag")
			}
			seen[flag] = true
			argv = append(argv, flag)
			continue
		}
		validate, allowed := spec.values[flag]
		if !allowed || seen[flag] || i+1 >= len(args) {
			return nil, nil, errors.New("invalid flag")
		}
		value := args[i+1]
		if !validate(value) {
			return nil, nil, errors.New("invalid value")
		}
		seen[flag] = true
		argv = append(argv, flag, value)
		i++
	}
	return argv, seen, nil
}

func servingRequiredSeen(required []string, seen map[string]bool) bool {
	for _, flag := range required {
		if !seen[flag] {
			return false
		}
	}
	return true
}
