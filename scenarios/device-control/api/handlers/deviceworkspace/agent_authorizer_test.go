package deviceworkspace

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

func TestRunAuthorizerFencesHandoff(t *testing.T) {
	for _, during := range []string{"admission", "between effects", "effect check", "empty turn"} {
		t.Run(during, func(t *testing.T) {
			ctx := t.Context()
			lease := control.Session{ID: "initial", DeviceID: "phone"}
			binding := control.DeviceTargetRunBinding{TargetID: lease.DeviceID, GrantReceipt: "accepted"}
			if during == "empty turn" {
				lease.ID = ""
			}
			// A successful response for the same grant cannot carry authority
			// across the operator's intervention, even while Verify is in flight.
			atAdmission := true
			authority := RunAuthorizer{
				Current: func(context.Context, string) (control.DeviceTargetRunBinding, control.Session, error) {
					return binding, lease, nil
				},
				Verify: func(_ context.Context, identity string, observed control.DeviceTargetRunBinding) error {
					if identity != "agent" || observed != binding {
						t.Fatal("wrong run")
					}
					if atAdmission && during == "admission" || !atAdmission && during == "effect check" {
						lease.ID = "next"
					}
					return nil
				},
			}
			check, held, err := authority.Bind(ctx, "agent", "phone")
			if during == "admission" || during == "empty turn" {
				if !errors.Is(err, ErrAgentRunRefused) || check != nil || held.ID != "" {
					t.Fatal("admitted a stale lease")
				}
				return
			}
			if err != nil || held != lease || check == nil || check(ctx) != nil {
				t.Fatal("no access on original lease")
			}
			atAdmission = false
			if during == "between effects" {
				lease.ID = "next"
			}
			if err := check(ctx); !errors.Is(err, ErrAgentRunRefused) {
				t.Fatalf("stale effect allowed, got %v", err)
			}
		})
	}
}
