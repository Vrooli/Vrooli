package reminders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/timing"
)

var berlin = time.FixedZone("CET", 3600)

func block(state plannerlink.State, reminds bool, placement *plannerlink.Placement) plannerlink.Block {
	return plannerlink.Block{
		ExternalID: "meal-1", Date: "2026-12-21", SlotName: "dinner", Kind: plannerlink.KindCook, RecipeName: "Lentil soup", Minutes: 25,
		Window: timing.Window{Start: 17*60 + 10, End: 18 * 60}, Wanted: true, State: state, PlannerReminds: reminds, Placement: placement,
	}
}

func TestBlockOwnerSendsOnlyWhatThePlannerDoesNot(t *testing.T) {
	placed := &plannerlink.Placement{Date: "2026-12-21", StartMinute: 17 * 60, Minutes: 25}
	prefs := Defaults()
	cases := []struct {
		name   string
		block  plannerlink.Block
		owner  Owner
		minute int
	}{
		{"planner placed and reminds", block(plannerlink.StatePlaced, true, placed), OwnerPlanner, 0},
		{"planner placed without reminding", block(plannerlink.StatePlaced, false, placed), OwnerNutrition, 17 * 60},
		{"planner unreachable keeps the last placement", block(plannerlink.StatePlannerUnreachable, false, placed), OwnerNutrition, 17 * 60},
		{"waiting for the owner uses the learned time", block(plannerlink.StateWaitingForOwner, false, nil), OwnerNutrition, 17*60 + 10},
		{"unplaceable uses the learned time", block(plannerlink.StateUnplaceable, false, nil), OwnerNutrition, 17*60 + 10},
		{"declined by the owner", block(plannerlink.StateDeclined, false, nil), OwnerNone, 0},
		{"withdrawn", block(plannerlink.StateWithdrawn, false, nil), OwnerNone, 0},
	}
	for _, tc := range cases {
		owner, _, minute := BlockOwner(tc.block, prefs)
		if owner != tc.owner || minute != tc.minute {
			t.Errorf("%s: owner %s at %d, want %s at %d", tc.name, owner, minute, tc.owner, tc.minute)
		}
	}
	prefs["cooking"] = Preference{Key: "cooking", Enabled: false}
	if owner, _, _ := BlockOwner(block(plannerlink.StateUnplaceable, false, nil), prefs); owner != OwnerNone {
		t.Fatalf("a category turned off sends nothing, got %s", owner)
	}
}

func TestPlanTimesRemindersByLeadAndOptInMeals(t *testing.T) {
	prefs := Defaults()
	link := func(date, slot string) string { return "http://nooch.test/" + date + "/" + slot }
	meals := []Meal{
		{Date: "2026-12-21", SlotName: "dinner", RecipeName: "Lentil soup", Window: timing.Window{Start: 18 * 60}},
		{Date: "2026-12-21", SlotName: "lunch", RecipeName: "Salad", Logged: true, Window: timing.Window{Start: 12 * 60}},
	}
	due := Plan([]plannerlink.Block{block(plannerlink.StateUnplaceable, false, nil)}, meals, prefs, berlin, link)
	if len(due) != 1 {
		t.Fatalf("meals are opt-in: %+v", due)
	}
	if want := time.Date(2026, 12, 21, 17, 0, 0, 0, berlin); !due[0].At.Equal(want) {
		t.Fatalf("cook reminder at %s, want ten minutes before 17:10", due[0].At)
	}
	if due[0].Title != "Time to cook: Lentil soup" || due[0].URL != "http://nooch.test/2026-12-21/dinner" {
		t.Fatalf("due = %+v", due[0])
	}
	prefs["meals"] = Preference{Key: "meals", Enabled: true, LeadMinutes: 15}
	due = Plan(nil, meals, prefs, berlin, link)
	if len(due) != 1 || due[0].Title != "Dinner: Lentil soup" || !due[0].At.Equal(time.Date(2026, 12, 21, 17, 45, 0, 0, berlin)) {
		t.Fatalf("only the unlogged meal is reminded: %+v", due)
	}
}

type fakePublisher struct {
	err    error
	events []eventbus.DomainEvent
}

func (f *fakePublisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, event)
	return nil
}

func openStore(t *testing.T) Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	return NewStore(db)
}

func TestSenderPublishesOnceInsideTheWindow(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	publisher := &fakePublisher{}
	sender := Sender{Store: store, Publisher: publisher}
	due := Plan([]plannerlink.Block{block(plannerlink.StateUnplaceable, false, nil)}, nil, Defaults(), berlin, func(string, string) string { return "" })
	at := due[0].At

	if sent, _ := sender.Send(ctx, "ws", due, at.Add(-time.Minute)); sent != 0 {
		t.Fatalf("nothing is due before its time")
	}
	if sent, err := sender.Send(ctx, "ws", due, at.Add(time.Minute)); err != nil || sent != 1 {
		t.Fatalf("sent %d, %v", sent, err)
	}
	if sent, _ := sender.Send(ctx, "ws", due, at.Add(2*time.Minute)); sent != 0 {
		t.Fatalf("a reminder is sent once")
	}
	got := publisher.events[0]
	if got.Source != Source || got.EventType != "nutrition_planner.cooking.notification.v1" || got.Payload["category"] != "cooking" ||
		got.Payload["dedupe_key"] != due[0].Subject || !got.Occurred.Equal(at) {
		t.Fatalf("event = %+v", got)
	}
	if delivery, _ := store.Delivery(ctx, "ws"); delivery.State != DeliveryReady || delivery.LastSentAt.IsZero() {
		t.Fatalf("delivery = %+v", delivery)
	}

	late := openStore(t)
	if sent, _ := (Sender{Store: late, Publisher: &fakePublisher{}}).Send(ctx, "ws", due, at.Add(MaxAge+time.Minute)); sent != 0 {
		t.Fatalf("a stale reminder is skipped")
	}
}

func TestSenderRecordsARefusedIdentityAndRetries(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	publisher := &fakePublisher{err: errors.New("vrooli-events domain event publish: 401 Unauthorized")}
	sender := Sender{Store: store, Publisher: publisher}
	due := Plan([]plannerlink.Block{block(plannerlink.StateUnplaceable, false, nil)}, nil, Defaults(), berlin, func(string, string) string { return "" })
	now := due[0].At.Add(time.Minute)

	if sent, err := sender.Send(ctx, "ws", due, now); err != nil || sent != 0 {
		t.Fatalf("sent %d, %v", sent, err)
	}
	delivery, _ := store.Delivery(ctx, "ws")
	if delivery.State != DeliveryRefused || delivery.LastError == "" {
		t.Fatalf("delivery = %+v", delivery)
	}
	publisher.err = nil
	if sent, _ := sender.Send(ctx, "ws", due, now.Add(time.Minute)); sent != 1 {
		t.Fatalf("the released claim should be retried once the grant exists")
	}
}

func TestPreferencesValidateAndKeepDefaults(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	if err := store.SavePreferences(ctx, "ws", []Preference{{Key: "unknown", Enabled: true}}); !errors.Is(err, ErrInvalidPreference) {
		t.Fatalf("err = %v", err)
	}
	if err := store.SavePreferences(ctx, "ws", []Preference{{Key: "meals", Enabled: true, LeadMinutes: 20}}); err != nil {
		t.Fatal(err)
	}
	prefs, _ := store.Preferences(ctx, "ws")
	if !prefs["meals"].Enabled || prefs["meals"].LeadMinutes != 20 || !prefs["cooking"].Enabled {
		t.Fatalf("prefs = %+v", prefs)
	}
}

func TestCategoriesMatchTheDeclaredNotificationCatalog(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/notifications.json")
	if err != nil {
		t.Fatal(err)
	}
	var declared struct {
		Categories []struct {
			Key string `json:"key"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(raw, &declared); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, category := range declared.Categories {
		keys = append(keys, category.Key)
	}
	for _, category := range Categories {
		if !slices.Contains(keys, category.Key) {
			t.Errorf("category %q is not declared in .vrooli/notifications.json", category.Key)
		}
	}
	if len(keys) != len(Categories) {
		t.Errorf("declared %v, code has %d categories", keys, len(Categories))
	}
}
