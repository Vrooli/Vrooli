package setup_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Use the actual library parser and planner. No app, clock, signed catalog,
// operator data, or network is needed to check the first-day mapping.
type emptyDesk struct {
	planner library.Planner
	plan    library.Plan
}

func (*emptyDesk) Apps(context.Context) ([]controlplane.App, error)       { return nil, nil }
func (*emptyDesk) Engines(context.Context) ([]controlplane.Engine, error) { return nil, nil }
func (*emptyDesk) Wake(context.Context, string) (controlplane.Woken, error) {
	panic("planning should not start an app")
}
func (*emptyDesk) Library(context.Context) (appinstall.Library, error) {
	return appinstall.Library{}, nil
}
func (desk *emptyDesk) PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	plan, err := desk.planner.Plan(ctx, wishes)
	desk.plan = plan
	return &libraryv1.PlanChangeResponse{PlanDigest: plan.Digest, Blockers: plan.Blockers}, err
}

func TestFirstDayWishesPlanRealAppsFromTheBundledManifests(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	desk := &emptyDesk{}
	book := library.New(library.Config{
		Files: &library.Files{Root: root, Home: t.TempDir()}, Control: desk, Offers: desk,
		House:    &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: time.Now},
		Computer: func() library.Computer { return library.Computer{Name: "New computer"} },
		Here:     func(string) bool { return false },
	})
	desk.planner.Library = book
	service := setup.New(setup.Config{Library: book, Planner: desk, JobApps: firstjob.RequiredApps})
	wants, err := service.Wants(t.Context())
	if err != nil || len(wants) != 6 {
		t.Fatalf("wishes = %v, %v", wants, err)
	}
	for _, want := range wants {
		t.Run(want.GetId(), func(t *testing.T) {
			if !want.GetAvailable() || want.GetAppName() == "" || want.GetRoom().GetKind() == "" {
				t.Fatalf("wish without an app that can open: %v", want)
			}
			plan, err := service.Plan(t.Context(), &setupv1.Setup{Wants: []string{want.GetId()}})
			if err != nil || plan.GetPlanDigest() == "" || len(plan.GetBlockers()) > 0 {
				t.Fatalf("cannot plan %s: %v, %v", want.GetAppId(), plan, err)
			}
			needs := append([]string{want.GetAppId()}, firstjob.RequiredApps(want.GetAppId())...)
			for _, id := range needs {
				if !slices.ContainsFunc(desk.plan.Steps, func(step library.Step) bool {
					return step.Change.GetSubjectId() == id && step.Change.GetKind() == libraryv1.ChangeKind_CHANGE_KIND_ADD_APP
				}) {
					t.Errorf("no step to add %s", id)
				}
			}
			t.Logf("%s → %s (%s), required apps %v", want.GetSentence(), want.GetAppName(), want.GetAppId(), needs[1:])
		})
	}
}
