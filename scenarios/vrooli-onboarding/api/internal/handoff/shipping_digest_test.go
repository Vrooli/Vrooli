package handoff

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Another computer gets the files of what an app could also use, so they count
// here, although they are not set up there by themselves.
func TestTheDigestCoversWhatIsShipped(t *testing.T) {
	yes, no := true, false
	digest := func(uses string, choice *bool) string {
		t.Helper()
		root := t.TempDir()
		t.Setenv("VROOLI_ROOT", root)
		t.Setenv("BUNDLE_ROOT", "")
		testutil.AppFile(t, root, "writer", `"scenarios":{"shop":{"startup_policy":"`+uses+`"}},"resources":{"whisper":{}}`)
		testutil.AppFile(t, root, "shop", `"scenarios":{"writer":{"startup_policy":"try_start"}}`)
		testutil.Write(t, filepath.Join(root, "resources", "whisper", "resource.json"), `{"name":"whisper"}`)
		models := []installation.App{{Name: "writer", Mode: operatorstate.ModeAlwaysOn}}
		got, err := shippingDigest(root, models, installation.Settings{Resources: map[string]operatorstate.EnabledChoice{"whisper": {Enabled: choice}}})
		if err != nil || got == "" {
			t.Fatalf("digest = %q, %v", got, err)
		}
		return got
	}
	first := digest("try_start", nil)
	if again := digest("try_start", nil); again != first {
		t.Error("the same files give another digest")
	}
	for name, other := range map[string]string{"without the shop": digest("ignore", nil), "whisper is off": digest("try_start", &no), "whisper is chosen": digest("try_start", &yes)} {
		if other == first {
			t.Errorf("%s: the same digest", name)
		}
	}
}
