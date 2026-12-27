// Package operatorinputs owns the queue lifecycle behind the onboarding
// operator-inputs service. It deliberately has no transport dependencies.
package operatorinputs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorcapability"
)

var (
	ErrInvalidAnswer         = errors.New("invalid operator input answer")
	ErrFailedPrecondition    = errors.New("operator capability is not ready")
	ErrCapabilityUnavailable = errors.New("operator capability provider is unavailable")
	ErrRevisionConflict      = errors.New("operator input configuration revision conflict")
)

// CapabilityApplier is the narrow seam to the control plane. Queue handling
// remains testable without importing the onboarding server or a transport.
type CapabilityApplier interface {
	ApplyCapability(context.Context, operatorcapability.ActionRequest) (operatorcapability.Result, error)
}

// CapabilityApplyError marks errors from the provider call so transports do
// not mistake revision/queue failures with the same error code for provider
// loss.
type CapabilityApplyError struct{ Err error }

func (e *CapabilityApplyError) Error() string { return e.Err.Error() }
func (e *CapabilityApplyError) Unwrap() error { return e.Err }

// NotTaken says that the answers for a capability were tried and are not right. No
// answer of the call counts, and every question stays open.
type NotTaken struct {
	// Requests are the questions whose answers were not right.
	Requests []string
	Say      string
}

func (e *NotTaken) Error() string { return e.Say }

type Service struct {
	Applier         CapabilityApplier
	CurrentRevision func(context.Context) (string, error)
}

func (s Service) List(context.Context) (operatorcapability.Pending, error) {
	return operatorcapability.Load()
}

func (s Service) Resolve(ctx context.Context, target, expectedRevision string, answers []operatorcapability.Answer) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return fmt.Errorf("%w: target is required", ErrInvalidAnswer)
	}
	if len(answers) == 0 {
		return fmt.Errorf("%w: at least one answer is required", ErrInvalidAnswer)
	}
	if expectedRevision = strings.TrimSpace(expectedRevision); expectedRevision != "" {
		if s.CurrentRevision == nil {
			return fmt.Errorf("%w: current configuration revision is unavailable", ErrRevisionConflict)
		}
		current, err := s.CurrentRevision(ctx)
		if err != nil {
			return fmt.Errorf("read current configuration revision: %w", err)
		}
		if current = strings.TrimSpace(current); current != expectedRevision {
			return fmt.Errorf("%w: expected %q, found %q; reload the target questions and retry", ErrRevisionConflict, expectedRevision, current)
		}
	}
	if _, err := operatorcapability.ResolveWith(answers, func(values map[string]string) error {
		queue, err := operatorcapability.Load()
		if err != nil {
			return fmt.Errorf("load operator input queue for apply: %w", err)
		}
		requests, err := BuildCapabilityRequests(queue, values, target)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidAnswer, err)
		}
		defer ClearCapabilityRequests(requests)
		if len(requests) == 0 {
			return nil
		}
		if s.Applier == nil {
			return errors.New("operator capability applier is unavailable")
		}
		for _, request := range requests {
			result, applyErr := s.Applier.ApplyCapability(ctx, request)
			if applyErr != nil {
				if result.State == operatorcapability.StateRetryableFailure && result.Retryable {
					return fmt.Errorf("%w: retry the same target and answers", ErrCapabilityUnavailable)
				}
				return &CapabilityApplyError{Err: fmt.Errorf("apply capability %q: %w", request.CapabilityID, applyErr)}
			}
			if result.State == operatorcapability.StateNeedsInput {
				return &NotTaken{Requests: requestsOf(queue, values, request.CapabilityID), Say: strings.TrimSpace(result.Remediation)}
			}
			if result.State != operatorcapability.StateReady {
				remediation := strings.TrimSpace(result.Remediation)
				if remediation == "" {
					remediation = "review the capability status and retry"
				}
				if result.State == operatorcapability.StateRetryableFailure && result.Retryable {
					return fmt.Errorf("%w: %s", ErrCapabilityUnavailable, remediation)
				}
				return fmt.Errorf("%w: capability %q did not become ready: %s", ErrFailedPrecondition, request.CapabilityID, remediation)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

func requestsOf(queue operatorcapability.Pending, values map[string]string, capability string) []string {
	var ids []string
	for _, request := range queue.Requests {
		if _, answered := values[request.ID]; answered && strings.TrimSpace(request.CapabilityID) == capability {
			ids = append(ids, request.ID)
		}
	}
	return ids
}

func BuildCapabilityRequests(queue operatorcapability.Pending, values map[string]string, target string) ([]operatorcapability.ActionRequest, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, errors.New("target is required")
	}
	groups := map[string]*operatorcapability.ActionRequest{}
	for _, request := range queue.Requests {
		value, ok := values[request.ID]
		if !ok {
			continue
		}
		capabilityID := strings.TrimSpace(request.CapabilityID)
		inputID := strings.TrimSpace(request.InputID)
		if capabilityID == "" || inputID == "" {
			return nil, fmt.Errorf("operator input %q is missing generic capability metadata", request.ID)
		}
		group := groups[capabilityID]
		if group == nil {
			group = &operatorcapability.ActionRequest{CapabilityID: capabilityID, TargetID: target, Inputs: map[string]json.RawMessage{}}
			groups[capabilityID] = group
		}
		if inputID == "confirm" {
			group.Confirm = strings.EqualFold(strings.TrimSpace(value), "true")
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encode operator input %q: %w", request.ID, err)
		}
		if request.Kind == operatorcapability.KindBoolean || request.Kind == operatorcapability.KindConfirmation {
			if value != "true" && value != "false" {
				return nil, fmt.Errorf("operator input %q must be boolean", request.ID)
			}
			encoded = json.RawMessage(value)
		}
		group.Inputs[inputID] = encoded
	}
	requests := make([]operatorcapability.ActionRequest, 0, len(groups))
	for _, request := range groups {
		request.IdempotencyKey = operatorcapability.StableIdempotencyKey(request.CapabilityID, request.Inputs, request.TargetID)
		requests = append(requests, *request)
	}
	return requests, nil
}

func ClearCapabilityRequests(requests []operatorcapability.ActionRequest) {
	for i := range requests {
		for key, value := range requests[i].Inputs {
			for index := range value {
				value[index] = 0
			}
			delete(requests[i].Inputs, key)
		}
	}
}
