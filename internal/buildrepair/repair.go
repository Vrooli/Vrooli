// Package buildrepair coordinates narrowly scoped, deterministic repairs
// after a compiler has identified a known build-blocking condition. Action
// matching is allowlisted; unrecognized compiler errors never mutate source.
package buildrepair

import (
	"context"
	"fmt"
	"strings"
)

// Result records the selected action and whether it changed the target.
type Result struct {
	Action  string
	Changed bool
}

// RetryError marks the one build failure whose target was repaired and is
// safe for its owner to rebuild once from a fresh compiler snapshot.
type RetryError struct {
	Action string
}

func (e *RetryError) Error() string {
	return fmt.Sprintf("automatic repair %s applied; retry the build once", e.Action)
}

// RetryOnly reports whether err contains exactly one RetryError and no other
// failure. Owners must not retry when capacity, cancellation, or cleanup errors
// were joined with the repair receipt.
func RetryOnly(err error) (*RetryError, bool) {
	var found *RetryError
	if !visitRetry(err, &found) || found == nil {
		return nil, false
	}
	return found, true
}

func visitRetry(err error, found **RetryError) bool {
	if err == nil {
		return true
	}
	if retry, ok := err.(*RetryError); ok {
		if *found != nil {
			return false
		}
		*found = retry
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		children := joined.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !visitRetry(child, found) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return visitRetry(wrapped.Unwrap(), found)
	}
	return false
}

type action struct {
	id         string
	signatures []string
	repair     func(context.Context, string, string, string, string, []string) (bool, error)
}

// The catalog is the single registration point for automatic build repairs.
// Actions must be deterministic, bounded to the failed build target, and
// verify their own writes before permitting one rebuild retry.
var actions = []action{
	{
		id:         "go-module-missing-checksum",
		signatures: []string{"missing go.sum entry"},
		repair:     recoverMissingChecksum,
	},
}

// Recover applies one registered repair when diagnostics strongly match its
// failure class. moduleDir scopes the repair to the module that failed to build.
func Recover(ctx context.Context, repoRoot, moduleDir, diagnostic string) (Result, error) {
	return RecoverWithGo(ctx, repoRoot, moduleDir, diagnostic, "", nil)
}

// RecoverWithGo is Recover bound to the exact Go command and environment used
// for the failed build. Checksum repair is skipped unless the environment pins
// GOWORK=off, because a missing checksum may belong to a workspace sum file.
func RecoverWithGo(ctx context.Context, repoRoot, moduleDir, diagnostic, goCommand string, environment []string) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, candidate := range actions {
		if !matches(candidate, diagnostic) {
			continue
		}
		if candidate.id == "go-module-missing-checksum" {
			workspace, hasWorkspace := environmentValue(environment, "GOWORK")
			if !hasWorkspace || !strings.EqualFold(workspace, "off") {
				return Result{}, nil
			}
			if _, err := parseChecksumTarget(moduleDir, diagnostic); err != nil {
				return Result{}, nil
			}
		}
		changed, err := candidate.repair(ctx, repoRoot, moduleDir, diagnostic, goCommand, environment)
		return Result{Action: candidate.id, Changed: changed}, err
	}
	return Result{}, nil
}

func environmentValue(environment []string, key string) (string, bool) {
	for _, entry := range environment {
		name, value, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(name, key) {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

func matches(candidate action, diagnostic string) bool {
	for _, signature := range candidate.signatures {
		if strings.Contains(diagnostic, signature) {
			return true
		}
	}
	return false
}
