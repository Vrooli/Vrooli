package timing

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/timing"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/reminders"
	internal "nutrition-planner/internal/timing"
)

type planner struct {
	down      bool
	reminds   bool
	revision  int64
	upserts   []plannerlink.Request
	withdrawn []string
}

func (p *planner) Upsert(_ context.Context, request plannerlink.Request) (plannerlink.View, error) {
	if p.down {
		return plannerlink.View{}, plannerlink.ErrPlannerUnavailable
	}
	p.upserts = append(p.upserts, request)
	p.revision++
	return plannerlink.View{ExternalID: request.ExternalID, State: plannerlink.StatePlaced, PlannerReminds: p.reminds, Revision: p.revision,
		Placement: &plannerlink.Placement{Date: request.DueDate, StartMinute: request.Preferred[0].StartMinute, Minutes: request.Minutes}}, nil
}

func (p *planner) Withdraw(_ context.Context, id string) (plannerlink.View, error) {
	if p.down {
		return plannerlink.View{}, plannerlink.ErrPlannerUnavailable
	}
	p.withdrawn = append(p.withdrawn, id)
	p.revision++
	return plannerlink.View{ExternalID: id, State: plannerlink.StateWithdrawn, Revision: p.revision}, nil
}

func (p *planner) List(context.Context, int64) ([]plannerlink.View, error) {
	if p.down {
		return nil, plannerlink.ErrPlannerUnavailable
	}
	return nil, nil
}

type publisher struct{ events []eventbus.DomainEvent }

func (p *publisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return nil
}

type plans struct {
	revision int64
	draft    planning.Draft
}

func (p *plans) Get(context.Context, string) (int64, string, error) {
	raw, err := json.Marshal(p.draft)
	return p.revision, string(raw), err
}

// fixture: the person ate dinner around 18:30 and started cooking around
// 17:30 on recent weekdays; the plan has a soup for Monday dinner.
func fixture(t *testing.T, client plannerlink.Client) (*Service, *schedule.Fake, *plans, *publisher) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	for _, schema := range []string{nutrition.Schema(), cooking.Schema(), Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	for i, date := range []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"} {
		if _, err := db.Exec(`INSERT INTO nutrition_meal_intakes(workspace_id,event_date,slot_name,recipe_id,recipe_revision,quantity,remaining_quantity,eaten_minute)
			VALUES ('ws',?,'dinner','r0',1,'1','0',?)`, date, 18*60+25+i*2); err != nil {
			t.Fatal(err)
		}
		id := "planned." + date + "." + hex.EncodeToString([]byte("dinner")) + ".session"
		if _, err := db.Exec(`INSERT INTO cooking_sessions(workspace_id,session_id,recipe_id,recipe_revision,method_id,scale,started_at,updated_at)
			VALUES ('ws',?,'r0',1,'m','1',?,?)`, id, date+"T17:3"+string(rune('0'+i))+":00Z", date+"T18:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.NewFake(time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC))
	plan := &plans{revision: 1, draft: planning.Draft{Occurrences: []planning.Occurrence{{Date: "2026-12-21", SlotName: "dinner", RecipeID: "r1", RecipeRevision: 2, RecipeName: "Lentil soup"}}}}
	sent := &publisher{}
	service := &Service{
		Timing: internal.NewStore(db), Links: plannerlink.NewStore(db),
		Syncer:    plannerlink.Syncer{Store: plannerlink.NewStore(db), Client: client},
		Reminders: reminders.NewStore(db), Sender: reminders.Sender{Store: reminders.NewStore(db), Publisher: sent},
		Plans: plan, Intakes: nutrition.NewMealIntakeRepository(db), Clock: clock,
		Prep: func(_ context.Context, _ string, occurrences []planning.Occurrence, from, to string) (planning.PrepWorkload, error) {
			var days []planning.PrepDay
			for _, meal := range occurrences {
				if meal.Date >= from && meal.Date <= to {
					days = append(days, planning.PrepDay{Date: meal.Date,
						Meals: []planning.PrepMeal{{SlotName: meal.SlotName, RecipeName: meal.RecipeName, RecipeID: meal.RecipeID, Revision: meal.RecipeRevision}},
						Tasks: []planning.PrepTask{{SlotName: meal.SlotName, ActiveMinutes: 25, PassiveMinutes: 20}}})
				}
			}
			return planning.PrepWorkload{Days: days}, nil
		},
	}
	if err := service.Timing.SetTimezone(context.Background(), "ws", "UTC", clock.Now()); err != nil {
		t.Fatal(err)
	}
	return service, clock, plan, sent
}

func workspaces(context.Context) ([]string, error) { return []string{"ws"}, nil }

func TestPassRequestsLearnedTimeAndLeavesRemindersToThePlanner(t *testing.T) {
	client := &planner{reminds: true}
	service, clock, plan, sent := fixture(t, client)
	ctx := context.Background()

	service.pass(ctx, workspaces)
	if len(client.upserts) != 1 {
		t.Fatalf("upserts = %d", len(client.upserts))
	}
	request := client.upserts[0]
	window := request.Preferred[0]
	if request.Kind != plannerlink.KindCook || request.Minutes != 25 || window.StartMinute > 17*60+30 || window.EndMinute < 17*60+30 || window.StartMinute < 17*60 {
		t.Fatalf("the request should carry the learned cooking time around 17:30: %+v", request)
	}

	// At the cook time the planner reminds, so the app stays quiet.
	clock.Advance(2*24*time.Hour + time.Duration(window.StartMinute)*time.Minute - 9*time.Hour)
	service.pass(ctx, workspaces)
	if len(sent.events) != 0 {
		t.Fatalf("the planner owns this reminder: %+v", sent.events)
	}

	// The plan drops the meal: the next pass withdraws the block.
	plan.revision, plan.draft.Occurrences = 2, nil
	service.pass(ctx, workspaces)
	if len(client.withdrawn) != 1 {
		t.Fatalf("a changed plan should withdraw the dropped block on the next pass")
	}
}

func TestPassRemindsItselfWhenThePlannerIsUnreachable(t *testing.T) {
	service, clock, _, sent := fixture(t, plannerlink.Unavailable{})
	ctx := context.Background()
	service.pass(ctx, workspaces)

	response, err := NewConnectHandler(service, nil).blocks(ctx, &v1.ListPlannerBlocksRequest{WorkspaceId: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	blocks := response.Msg.Blocks
	if len(blocks) != 1 || blocks[0].State != string(plannerlink.StatePlannerUnreachable) || blocks[0].ReminderOwner != string(reminders.OwnerNutrition) ||
		response.Msg.Planner.State != "unreachable" {
		t.Fatalf("blocks = %+v planner = %+v", blocks, response.Msg.Planner)
	}
	at, err := time.Parse(time.RFC3339, blocks[0].ReminderAt)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(at.Sub(clock.Now()) + time.Minute)
	service.pass(ctx, workspaces)
	service.pass(ctx, workspaces)
	if len(sent.events) != 1 || sent.events[0].EventType != "nutrition_planner.cooking.notification.v1" {
		t.Fatalf("one cooking reminder from the app: %+v", sent.events)
	}
}

func TestEatenTimeFeedsTheLearnedDinnerWindow(t *testing.T) {
	service, _, _, _ := fixture(t, plannerlink.Unavailable{})
	state, err := service.read(context.Background(), "ws")
	if err != nil {
		t.Fatal(err)
	}
	dinner := state.profile.Window(internal.Key{Activity: internal.Eat, Slot: "dinner", Group: internal.Weekday})
	if dinner.Basis != internal.BasisLearned || dinner.Samples != 5 || dinner.Start > 18*60+25 || dinner.End < 18*60+35 {
		t.Fatalf("dinner = %+v (%s)", dinner, dinner.Explain())
	}
	cook := state.profile.Window(internal.Key{Activity: internal.Cook, Slot: "dinner", Group: internal.Weekday})
	if cook.Basis != internal.BasisLearned || cook.Samples != 5 {
		t.Fatalf("planned cooking sessions should teach the cook window: %+v", cook)
	}
}
