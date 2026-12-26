//go:build journey

package rental

import (
	"testing"
	"time"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

// Journey is a rental world with a real Treasury in place of the pretend one.
type Journey struct{ w *world }

func NewJourney(t *testing.T, allowance Allowance) *Journey {
	w := newWorld(t)
	w.Allowance = allowance
	return &Journey{w}
}

func (j *Journey) Engine() *Engine { return j.w.Engine }

// Hour is the change that rents the small computer for an hour.
func (j *Journey) Hour() *rentalv1.Change { return rentFor(smallOffer, time.Hour) }

// Rented lets the engine work, and says how many computers it created.
func (j *Journey) Rented() int {
	j.w.pass(0)
	return j.w.fake.CreateCalls
}
