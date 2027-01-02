package checkup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/observations"
)

// [REQ:ONB-READY-RESOURCE-PROBE]
// A second read has to observe recovery
// without an API restart or a successful check for a different resource.
func TestSelectedResourceFailsThenRecovers(t *testing.T) {
	root := testutil.Root(t)
	write := observations.New(t)
	testutil.Swap(t, &keystore.DoctorCommand, testutil.HealthyKeys)
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return nil })
	keystore.ForgetStoreCheck()
	t.Cleanup(keystore.ForgetStoreCheck)
	testutil.Swap(t, &ReleaseStatusCommand, testutil.SignedReleases)
	testutil.AppFile(t, root, "writer", `"resources":{"records":{"required":true},"unused":{"required":false}}`)
	testutil.Write(t, filepath.Join(root, "resources", "records", "resource.json"), `{"name":"records"}`)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","apps":{"writer":{"mode":"always_on"}}}`)
	write("unused", true)
	for _, stage := range []struct {
		status  string
		blocked bool
	}{{hostcheck.NotKnown, true}, {"missing", true}, {"ready", false}} {
		if stage.status != hostcheck.NotKnown {
			write("records", stage.status == "ready")
		}
		response, err := Settled(t.Context(), "local")
		if err != nil {
			t.Fatal(err)
		}
		var rows []readiness.Host
		for _, row := range response.Hosts {
			if row.Kind == "resource" {
				rows = append(rows, row)
			}
		}
		if len(rows) != 1 || rows[0].Name != "records" || rows[0].Status != stage.status || !rows[0].Required {
			t.Fatalf("want one selected resource %s, got %+v", stage.status, rows)
		}
		if containsCompletionBlocker(response.Blockers, "resource", "records") != stage.blocked {
			t.Fatalf("resource %s, blockers %+v", stage.status, response.Blockers)
		}
		if response.Status != stage.status || (stage.blocked && rows[0].Remediation == "") {
			t.Fatalf("resource %s, composed verdict %s, blockers %+v", stage.status, response.Status, response.Blockers)
		}
	}
	if err := os.Remove(filepath.Join(root, "resources", "records", "resource.json")); err != nil {
		t.Fatal(err)
	}
	response, err := Settled(t.Context(), "local")
	if err != nil || response.Status != hostcheck.NotKnown || !containsCompletionBlocker(response.Blockers, "resource", "records") {
		t.Fatalf("absent declaration with a previous good observation: %s, %+v, %v", response.Status, response.Blockers, err)
	}
}

func TestResourceHealthEvidence(t *testing.T) {
	member := installation.Member{Name: "records", Required: true}
	for _, tc := range []struct {
		name string
		seen controlplane.ResourceHealth
		want string
	}{
		{"not installed", controlplane.ResourceHealth{State: controlplane.StateNotInstalled}, "missing"},
		{"stopped", controlplane.ResourceHealth{State: controlplane.StateStopped}, "missing"},
		{"failed check", controlplane.ResourceHealth{State: controlplane.StateTrouble}, "missing"},
		{"no evidence", controlplane.ResourceHealth{}, hostcheck.NotKnown},
		{"stale", controlplane.ResourceHealth{State: controlplane.StateUnknown}, hostcheck.NotKnown},
		{"serves slowly", controlplane.ResourceHealth{State: controlplane.StateRunning, Degraded: true}, "degraded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := resourceCheck(member, tc.seen, false, false)
			answer := readiness.Response{Hosts: []readiness.Host{row}}
			assessment := Assess(answer)
			if row.Status != tc.want || verdict(answer, assessment) != tc.want || row.Remediation == "" || len(assessment.Degraded)+len(assessment.Blockers) != 1 {
				t.Fatalf("want %s and one action, got %+v %+v", tc.want, row, assessment)
			}
		})
	}
}

// Calling anything beyond the read would panic on the embedded nil door.
type engineReader struct {
	doors.ControlPlane
	items []controlplane.Engine
}

func (d engineReader) Engines(context.Context) ([]controlplane.Engine, error) { return d.items, nil }

func TestOnlyUnusedEnginesCanSleep(t *testing.T) {
	now := time.Now()
	root := testutil.Root(t)
	testutil.AppFile(t, root, "writer", `"scenarios":{"child":{"required":true}}`)
	testutil.AppFile(t, root, "child", `"resources":{"shared":{"required":true}}`)
	testutil.Write(t, filepath.Join(root, "resources", "shared", "resource.json"), `{}`)
	apps := []installation.App{{Name: "writer", Mode: operatorstate.ModeAlwaysOn}, {Name: "reader", Mode: operatorstate.ModeWhenNeeded}}
	engine := engineReader{items: []controlplane.Engine{
		{ID: "quiet", State: controlplane.StateAsleep, ObservedAt: now},
		{ID: "shared", State: controlplane.StateAsleep, ObservedAt: now},
		{ID: "held", State: controlplane.StateStopped, ObservedAt: now},
	}}
	testutil.Swap(t, &doors.Engine, func() doors.ControlPlane { return engine })
	asleep := sleepingEngines(t.Context(), root, apps)
	if len(asleep) != 1 || !asleep["quiet"].Equal(now) {
		t.Fatalf("unexpected sleeping parts %+v", asleep)
	}
	member := installation.Member{Name: "quiet", Required: true}
	seen := controlplane.ResourceHealth{State: controlplane.StateStopped, ObservedAt: now}
	if got := resourceCheck(member, seen, false, true); got.Status != "deferred" {
		t.Fatalf("sleeping engine: %+v", got)
	}
	if got := resourceCheck(member, seen, true, true); got.Status != "missing" {
		t.Fatalf("disabled engine: %+v", got)
	}
}
