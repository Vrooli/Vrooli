package harnesscontract

import (
	"fmt"
	"strings"
)

// ControlRequest is one attempt to invoke a harness control.
//
// Event is required only when an operation offers more than one outcome (for
// example, a permission decision may grant or deny). Capabilities are the
// capabilities the caller believes it has; they are checked against the
// operation's declared requirements.
type ControlRequest struct {
	Operation    string   `json:"operation"`
	Event        string   `json:"event,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ControlDecision is the answer to "may this operation run from this state, and
// what does it do". A blocked decision still carries the reason, so a caller can
// explain the refusal without inspecting the contract.
type ControlDecision struct {
	Allowed              bool     `json:"allowed"`
	Operation            string   `json:"operation"`
	Machine              string   `json:"machine,omitempty"`
	From                 string   `json:"from,omitempty"`
	Event                string   `json:"event,omitempty"`
	To                   string   `json:"to,omitempty"`
	Effect               string   `json:"effect,omitempty"`
	RequiredCapabilities []string `json:"required_capabilities,omitempty"`
	MissingCapabilities  []string `json:"missing_capabilities,omitempty"`
	Reason               string   `json:"reason"`
}

// Control decides whether an operation is valid from a state and, when it is,
// which transition it causes. An empty state starts from the machine's initial
// state. The decision is derived entirely from the contract: operations name a
// machine and events, so there is no second description of what a control does.
func (c *Contract) Control(request ControlRequest, state string) ControlDecision {
	decision := ControlDecision{Operation: strings.TrimSpace(request.Operation)}
	operation, ok := c.Operation(decision.Operation)
	if !ok {
		decision.Reason = fmt.Sprintf("unknown operation %q", decision.Operation)
		return decision
	}
	decision.Machine = operation.Machine
	decision.Effect = operation.Effect
	decision.RequiredCapabilities = append([]string(nil), operation.Capabilities...)

	machine, ok := c.Machines[operation.Machine]
	if !ok {
		decision.Reason = fmt.Sprintf("operation %q references undeclared machine %q", operation.ID, operation.Machine)
		return decision
	}
	if strings.TrimSpace(state) == "" {
		state = machine.Initial
	}
	decision.From = state
	if !containsFold(operation.RequiresState, state) {
		decision.Reason = fmt.Sprintf("operation %q is not valid in state %q; valid states: %s", operation.ID, state, strings.Join(operation.RequiresState, ", "))
		return decision
	}
	if missing := missingCapabilities(operation.Capabilities, request.Capabilities); len(missing) > 0 {
		decision.MissingCapabilities = missing
		decision.Reason = fmt.Sprintf("operation %q requires capabilities: %s", operation.ID, strings.Join(missing, ", "))
		return decision
	}

	events := operation.Events
	if requested := strings.TrimSpace(request.Event); requested != "" {
		if !containsFold(events, requested) {
			decision.Reason = fmt.Sprintf("operation %q offers events %s, not %q", operation.ID, strings.Join(events, ", "), requested)
			return decision
		}
		events = []string{requested}
	}
	applicable := make([]string, 0, len(events))
	for _, event := range events {
		if target, ok := machine.next(state, event); ok {
			applicable = append(applicable, event)
			if decision.Event == "" {
				decision.Event, decision.To = event, target
			}
		}
	}
	if len(applicable) == 0 {
		decision.Reason = fmt.Sprintf("no transition from %q on %s", state, strings.Join(events, ", "))
		return decision
	}
	if len(applicable) > 1 && strings.TrimSpace(request.Event) == "" {
		decision.Event, decision.To = "", ""
		decision.Reason = fmt.Sprintf("operation %q has multiple outcomes from %q; choose an event: %s", operation.ID, state, strings.Join(applicable, ", "))
		return decision
	}
	decision.Allowed = true
	decision.Reason = "allowed"
	return decision
}

// PlanResult is a simulated sequence of controls, one state per machine.
type PlanResult struct {
	Valid  bool              `json:"valid"`
	States map[string]string `json:"states"`
	Steps  []ControlDecision `json:"steps"`
	Error  string            `json:"error,omitempty"`
}

// Plan applies controls from each machine's initial state, propagating state so
// a caller can verify an operation sequence before sending it to a live run.
// The first blocked decision stops the plan and is reported in Error.
func (c *Contract) Plan(requests []ControlRequest) PlanResult {
	result := PlanResult{States: map[string]string{}, Steps: make([]ControlDecision, 0, len(requests))}
	for name, machine := range c.Machines {
		result.States[name] = machine.Initial
	}
	for index, request := range requests {
		operation, ok := c.Operation(strings.TrimSpace(request.Operation))
		if !ok {
			result.Error = fmt.Sprintf("step %d: unknown operation %q", index+1, request.Operation)
			return result
		}
		state := result.States[operation.Machine]
		decision := c.Control(request, state)
		result.Steps = append(result.Steps, decision)
		if !decision.Allowed {
			result.Error = fmt.Sprintf("step %d: %s", index+1, decision.Reason)
			return result
		}
		result.States[operation.Machine] = decision.To
	}
	result.Valid = true
	return result
}

// RunState returns the final state of one machine in a plan. It is what a
// caller usually asks after planning a run.
func (p PlanResult) RunState() string {
	return p.States["run"]
}

func missingCapabilities(required, available []string) []string {
	var missing []string
	for _, capability := range required {
		if !containsFold(available, capability) {
			missing = append(missing, capability)
		}
	}
	return missing
}
