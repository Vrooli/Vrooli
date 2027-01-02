// Package handoff is what another part of Vrooli asks for when it sets up a
// computer: the choices that count for it, kept under one reference.
package handoff

import (
	"context"

	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection"
)

// Service answers the two calls. Create gives the choices, and keeps them when a
// deployment names itself. Get reads what was kept, for the same one who made it.
type Service struct {
	Create func(context.Context, *selectionv1.CreateHandoffRequest) (*selectionv1.CreateHandoffResponse, error)
	Get    func(context.Context, *selectionv1.GetHandoffRequest) (*selectionv1.GetHandoffResponse, error)
}
