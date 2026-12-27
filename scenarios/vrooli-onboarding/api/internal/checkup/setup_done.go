package checkup

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectstate"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

// setupMark is where `vrooli setup` reads that a person has set up this computer.
func setupMark() (string, string, projectstate.Locator, error) {
	root, err := installation.Catalog()
	if err != nil {
		return "", "", projectstate.Locator{}, err
	}
	home, err := config.HomeDir()
	if err != nil {
		return "", "", projectstate.Locator{}, err
	}
	locator, err := projectstate.NewLocator(home, root)
	return home, root, locator, err
}

// MarkSetUp writes down that what was chosen is here and works. chosen names the
// choices it is about.
func MarkSetUp(ctx context.Context, chosen string) error {
	home, root, _, err := setupMark()
	if err != nil {
		return err
	}
	if _, err := installation.SettingsStore().MarkApplied(ctx, chosen, installation.Now()); err != nil {
		return err
	}
	return projectstate.MarkConfigurationComplete(home, root, chosen)
}

// markSetUpWhenReady looks after every change, and after a key was given, whether
// that was the last thing missing. It writes the mark once: when a person has
// chosen something, and nothing required is missing.
func markSetUpWhenReady(ctx context.Context, target string) error {
	_, _, locator, err := setupMark()
	if err != nil || locator.HasConfigurationComplete() || !locator.HasBootstrapComplete() {
		return err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil || !somethingChosen(state) {
		return err
	}
	keystore.ForgetStoreCheck() // this is decided once, and the store may have been opened just now
	readiness, err := Settled(ctx, target)
	if err != nil || len(Assess(readiness).Blockers) > 0 {
		return err
	}
	return MarkSetUp(ctx, "state:"+operatorstate.Revision(state))
}

func somethingChosen(state operatorstate.Document) bool {
	for _, choice := range state.Scenarios {
		if choice.Mode == operatorstate.ModeAlwaysOn || choice.Mode == operatorstate.ModeWhenNeeded {
			return true
		}
	}
	return false
}

// Afterwards runs what nobody waits for.
var Afterwards = func(work func()) { go work() }

// LookWhetherSetUp is markSetUpWhenReady for a caller whose own work is done
// already, and stays done when this fails.
func LookWhetherSetUp(ctx context.Context, target string) {
	if err := markSetUpWhenReady(ctx, target); err != nil {
		slog.Default().Warn("cannot tell whether this computer is set up", "error", err)
	}
}

// ProvisionKey stores a key. It may be the last thing that was missing.
func ProvisionKey(ctx context.Context, logicalID, field, value string) (credentialclient.ProvisionResponse, error) {
	answer, err := keystore.Provision(ctx, logicalID, field, value)
	if err == nil {
		Afterwards(func() { LookWhetherSetUp(context.WithoutCancel(ctx), "local") })
	}
	return answer, err
}

const settleWait = 10 * time.Second

// Settled gives checks that are still running a bounded chance to finish.
// A screen gets its answer at once, but a change that has a person's yes must not
// end as incomplete only because it was quicker than a check. A check that could
// not run is an answer, and waiting does not change it.
func Settled(ctx context.Context, target string) (readinessdomain.Response, error) {
	readiness, err := Readiness(ctx, target)
	if err != nil || !stillChecking(readiness) {
		return readiness, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, settleWait)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-waitCtx.Done():
			return readiness, nil
		case <-ticker.C:
			next, err := Readiness(waitCtx, target)
			if waitCtx.Err() != nil && ctx.Err() == nil {
				return readiness, nil // The last whole answer says what was still running.
			}
			if err != nil || !stillChecking(next) {
				return next, err
			}
			readiness = next
		}
	}
}

// stillChecking reports whether something required has a check that is running.
func stillChecking(readiness readinessdomain.Response) bool {
	return readiness.StillChecking || slices.ContainsFunc(readiness.Credentials, func(credential readinessdomain.Credential) bool {
		return credential.Required && credential.Status == keystore.Pending
	}) || slices.ContainsFunc(readiness.Hosts, func(host readinessdomain.Host) bool {
		return host.Required && host.Status == "pending"
	})
}
