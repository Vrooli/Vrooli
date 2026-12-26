// Package instance owns the provider-independent instance lifecycle.
package instance

import "fmt"

type State string

const (
	Requested State = "requested"
	Creating  State = "creating"
	Running   State = "running"
	Draining  State = "draining"
	Destroyed State = "destroyed"
	Orphaned  State = "orphaned"
	Unknown   State = "unknown"
)

var transitions = map[State]map[State]bool{
	Requested: {Creating: true, Unknown: true},
	Creating:  {Running: true, Unknown: true},
	Running:   {Draining: true, Orphaned: true, Unknown: true},
	Draining:  {Destroyed: true, Unknown: true},
	Orphaned:  {Draining: true, Destroyed: true, Unknown: true},
	Unknown:   {Running: true, Draining: true, Orphaned: true, Destroyed: true},
}

var ErrInvalidTransition = fmt.Errorf("invalid instance state transition")

func Transition(from, to State) error {
	if from == to {
		return nil
	}
	if transitions[from][to] {
		return nil
	}
	return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, from, to)
}
