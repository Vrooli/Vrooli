package fakecomputer

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
)

// silentSite is a vrooli.com that gives no answer. The installed vrooli is never
// run by a test.
type silentSite struct{ appinstall.Operator }

func (silentSite) Refresh(context.Context) (appinstall.SiteStatus, error) {
	return appinstall.SiteStatus{}, errors.New("not in a test")
}

// New is a computer with three apps in the folder of this test: writer needs
// speller, and base always runs.
func New(t *testing.T) *Door {
	t.Helper()
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("HOME", t.TempDir())
	for name, manifest := range map[string]string{
		"base":    `{"service":{"name":"base","displayName":"Base","system_required":true}}`,
		"writer":  `{"service":{"name":"writer","displayName":"Writer"},"dependencies":{"scenarios":{"speller":{"required":true}}}}`,
		"speller": `{"service":{"name":"speller","displayName":"Speller"}}`,
	} {
		testutil.Write(t, filepath.Join(root, "scenarios", name, ".vrooli", "service.json"), manifest)
	}
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0"}`)
	door := &Door{Modes: map[string]operatorstate.Mode{"base": operatorstate.ModeAlwaysOn}}
	testutil.Swap(t, &doors.OpenControlPlane, func(string, string) doors.ControlPlane { return door })
	testutil.Swap(t, &wiring.MeasureMemory, func(context.Context) (library.Reading, error) {
		return library.Reading{}, errors.New("not in a test")
	})
	testutil.Swap(t, &doors.Packages, func() appinstall.Operator { return silentSite{} })
	return door
}
