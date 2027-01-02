package checkup

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// Without a choice there is nothing to be finished with.
func TestAKeyAloneDoesNotEndSetup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("HOME", t.TempDir())
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0"}`)
	testutil.Installed(t, root)
	answerProbes(t)
	if err := markSetUpWhenReady(context.Background(), "local"); err != nil {
		t.Fatal(err)
	}
	if testutil.IsSetUp(t, root) {
		t.Error("set up, although nobody chose anything")
	}
	if somethingChosen(operatorstate.Document{Scenarios: map[string]operatorstate.ScenarioChoice{"old": {Mode: operatorstate.ModePutAway}}}) {
		t.Error("an app that was put away counts as chosen")
	}
}
