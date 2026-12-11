package model

import (
	"flow-verifier/internal/flows/kinds/temporal/contract"
	"flow-verifier/internal/flows/kinds/temporal/layout"
)

const (
	SchemaVersion = contract.SchemaVersion
	SelfTarget    = "self"
)

type Flow struct {
	SchemaVersion      int
	FlowID             string
	Domain             string
	Description        string
	ContractPath       string
	ContractSHA256     string
	Model              contract.Model
	Layout             layout.Layout
	States             []contract.State
	Events             []contract.Event
	TransitionDefaults contract.TransitionDefaults
	Transitions        []contract.Transition
	Invariants         []contract.Invariant
	Traces             []contract.Trace
	Runtime            contract.Runtime
	Replay             contract.Replay
	Product            *contract.Product
	Initial            contract.State
	Matrix             TransitionMatrix
	StateByID          map[string]contract.State
	EventByID          map[string]contract.Event
	InvariantByQuint   map[string]contract.Invariant
}

func FromRaw(raw contract.Contract, initial contract.State, matrix TransitionMatrix, indexes Indexes) Flow {
	return Flow{
		SchemaVersion:      raw.SchemaVersion,
		FlowID:             raw.FlowID,
		Domain:             raw.Domain,
		Description:        raw.Description,
		ContractPath:       raw.ContractPath,
		ContractSHA256:     raw.ContractSHA256,
		Model:              raw.Model,
		Layout:             raw.Layout,
		States:             append([]contract.State(nil), raw.States...),
		Events:             append([]contract.Event(nil), raw.Events...),
		TransitionDefaults: raw.TransitionDefaults,
		Transitions:        append([]contract.Transition(nil), raw.Transitions...),
		Invariants:         append([]contract.Invariant(nil), raw.Invariants...),
		Traces:             append([]contract.Trace(nil), raw.Traces...),
		Runtime:            raw.Runtime,
		Replay:             raw.Replay,
		Product:            raw.Product,
		Initial:            initial,
		Matrix:             matrix,
		StateByID:          indexes.StateByID,
		EventByID:          indexes.EventByID,
		InvariantByQuint:   indexes.InvariantByQuint,
	}
}

type Indexes struct {
	StateByID        map[string]contract.State
	StateQuintByID   map[string]string
	EventByID        map[string]contract.Event
	EventQuintByID   map[string]string
	InvariantByQuint map[string]contract.Invariant
}

func StateIDs(flow Flow) []string {
	out := make([]string, 0, len(flow.States))
	for _, state := range flow.States {
		out = append(out, state.ID)
	}
	return out
}

func EventIDs(flow Flow) []string {
	out := make([]string, 0, len(flow.Events))
	for _, event := range flow.Events {
		out = append(out, event.ID)
	}
	return out
}
