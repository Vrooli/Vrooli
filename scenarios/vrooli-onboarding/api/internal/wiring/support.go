package wiring

import (
	"context"
	"log/slog"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	accountH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/account"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/support"
)

// onboardingClientID names this app to the website when it signs in.
const onboardingClientID = "vrooli-onboarding"

// Support joins the shared supporter record to the library, which knows
// whether something needs the person, and to the computer's one sign-in.
func Support(apps *library.Library) (*support.Service, accountH.Accounts) {
	service := &support.Service{
		Dir: installation.StateDir,
		Now: installation.Now,
		NeedsPerson: func(ctx context.Context) (bool, error) {
			overview, err := apps.Overview(ctx)
			if err != nil {
				return false, err
			}
			return len(overview.GetAttention()) > 0, nil
		},
	}
	account, err := monetization.DefaultSupporter()
	if err != nil {
		slog.Default().Warn("support account unavailable", "error", err)
		return service, nil
	}
	service.Account = account
	signing := account.Account(onboardingClientID)
	// The approval page names the computer as Cepheus does.
	signing.Computer = func(ctx context.Context) string {
		overview, err := apps.Overview(ctx)
		if err != nil {
			return ""
		}
		return overview.GetComputer().GetName()
	}
	return service, signing
}
