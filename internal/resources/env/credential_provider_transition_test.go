package env

import (
	"fmt"
	"testing"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestCredentialEnvironmentRetainsStoredWorkAcrossProviderLoss(t *testing.T) {
	store := testenv.NewCredentialStore(securestore.ErrNotFound)
	withAuthority(t, store)
	authority, err := credentialauthority.DefaultAuthority()
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Put("vrooli/openrouter", "api-key", "test-key-retained"); err != nil {
		t.Fatal(err)
	}
	if err := authority.Put("vrooli/openrouter", "org-id", "test-org-retained"); err != nil {
		t.Fatal(err)
	}
	first, second := openrouterDescriptor(), openrouterDescriptor()
	second.Field, second.Env = "org-id", "OPENROUTER_ORG_ID"
	manifest := credentialManifest(first, second)

	initial, err := ResolveCredentialValues(manifest)
	if err != nil || initial.Values[first.Env] != "test-key-retained" || initial.Values[second.Env] != "test-org-retained" || len(initial.Missing) != 0 {
		t.Fatalf("initial resolved environment = %+v, err=%v", initial, err)
	}

	// Loss is injected after both values are stored. Reads report the outage;
	// they neither mislabel values as unconfigured nor rewrite the authority.
	store.GetError = fmt.Errorf("%w: credential provider disconnected", securestore.ErrUnavailable)
	lost, err := ResolveCredentialValues(manifest)
	if err != nil || lost.Provider != credentialauthority.ProviderUnavailable || len(lost.Values) != 0 || len(lost.Missing) != 2 {
		t.Fatalf("provider-loss resolution = %+v, err=%v", lost, err)
	}
	for _, gap := range lost.Missing {
		if gap.Reason != GapProviderUnavailable {
			t.Fatalf("gap %s reason = %q, want provider unavailable", gap.Env, gap.Reason)
		}
	}

	store.GetError = nil
	recovered, err := ResolveCredentialValues(manifest)
	if err != nil || recovered.Provider != credentialauthority.ProviderAvailable || len(recovered.Missing) != 0 || recovered.Values[first.Env] != initial.Values[first.Env] || recovered.Values[second.Env] != initial.Values[second.Env] {
		t.Fatalf("recovered environment = %+v, err=%v", recovered, err)
	}
}
