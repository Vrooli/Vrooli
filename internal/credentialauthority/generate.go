package credentialauthority

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/securestore"
)

// A generated credential is one no person knows, so two different values of it
// lock data for good. Two things could make a second one, and this file closes
// both: two processes making it at once, and a later process reaching another,
// empty store because the desktop store was missing (or newly there) when it
// started.

// ClaimGeneration gives this process the installation's one right to make a
// generated credential until release is called. It refuses when the
// installation keeps its credentials in another store than this process
// reached.
func (a *Authority) ClaimGeneration(ctx context.Context) (func(), error) {
	release, err := artifactlock.AcquireWithPathContext(ctx, "generated-credential", func(string) (string, error) {
		home, err := config.VrooliHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "state", "locks", "generated-credential.lock"), nil
	})
	if err != nil {
		return nil, fmt.Errorf("lock generated credential: %w", err)
	}
	if _, err := a.storeChoice(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// KeepStoreChoice records the store that holds a generated credential as the
// installation's store, so every later process uses that one or nothing.
func (a *Authority) KeepStoreChoice() error {
	unrecorded, err := a.storeChoice()
	if err != nil || unrecorded == "" {
		return err
	}
	if err := securestore.SelectBackend(unrecorded, "keeps a generated credential"); err != nil {
		return fmt.Errorf("record the credential store that holds generated credentials: %w", err)
	}
	return nil
}

// storeChoice compares the store this process reached with the recorded one,
// and returns the backend to record when none is. An authority over a store the
// caller supplied, or one an operator forced for this process, has no choice to
// keep.
func (a *Authority) storeChoice() (string, error) {
	if a == nil || !a.choosesStore || strings.TrimSpace(os.Getenv(securestore.BackendOverrideEnv)) != "" {
		return "", nil
	}
	reached := securestore.BackendOf(a.store)
	recorded, found, err := securestore.SelectedBackend()
	switch {
	case err != nil:
		return "", providerError{kind: ErrProviderUnavailable, cause: err}
	case !found:
		return reached, nil
	case recorded != reached:
		return "", providerError{kind: ErrProviderUnavailable, cause: fmt.Errorf("this installation keeps its credentials in the %s store and this process reached the %s store; start it again", recorded, reached)}
	}
	return "", nil
}
