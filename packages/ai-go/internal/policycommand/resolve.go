// Package policycommand owns the shared subprocess and JSON contract used by
// provider-specific model-policy adapters.
package policycommand

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// Runner executes one provider resource CLI command.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// Resolve invokes a resource policy command and validates its decoded model.
// The caller retains provider-specific result types and selector validation.
func Resolve[T any](ctx context.Context, runner Runner, bin, defaultBin, selectorFlag, selectorValue string, model func(T) string) (T, error) {
	if strings.TrimSpace(bin) == "" {
		bin = defaultBin
	}
	if runner == nil {
		runner = execRunner{}
	}
	args := []string{"policy", "resolve", selectorFlag, selectorValue, "--json"}
	out, err := runner.Run(ctx, bin, args...)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("%s %s: %w: %s", bin, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	var resolved T
	if err := json.Unmarshal(out, &resolved); err != nil {
		return resolved, fmt.Errorf("decode %s policy resolve output: %w", bin, err)
	}
	if strings.TrimSpace(model(resolved)) == "" {
		return resolved, fmt.Errorf("%s policy resolve returned no model", bin)
	}
	return resolved, nil
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	// Notices on stderr must not corrupt successful JSON output. Preserve stderr
	// in the returned output on failure so the caller can explain CLI errors.
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return append(out, stderr.Bytes()...), err
	}
	return out, nil
}
