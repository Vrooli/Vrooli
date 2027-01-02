package business

import (
	"context"
	"deployment-manager/internal/testutil"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/eventbus"
)

type fakeEvents struct {
	events []eventbus.DomainEvent
	err    error
}

func (f *fakeEvents) PublishDomainEvent(_ context.Context, e eventbus.DomainEvent) error {
	f.events = append(f.events, e)
	return f.err
}
func TestRefundNoticeDurabilityAndPrivacy(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	in := Inbox{DB: db}
	q := Question{Kind: "Refund", App: "hidden", Shop: "Your website", Key: "private-message-id", Due: "2027-01-02T04:00:00-05:00", Body: "customer@example.invalid"}
	for range 2 {
		if err := in.Add(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	checkState := func(want string) {
		t.Helper()
		items, err := in.List(ctx, "hidden")
		if err != nil || len(items) != 1 || items[0].Notice != want {
			t.Fatalf("notice should be %s: %v %+v", want, err, items)
		}
	}
	checkState("queued")
	var hub = fakeEvents{err: errors.New("unavailable")}
	now := time.Now()
	if _, err := in.dispatchRefund(ctx, &hub, now); !errors.Is(err, hub.err) {
		t.Fatal(err)
	}
	if ok, err := in.dispatchRefund(ctx, &hub, now); err != nil || ok {
		t.Fatal("retried before claim expired", err)
	}
	checkState("retrying")
	hub.err = nil
	restarted := Inbox{DB: db}
	if ok, err := restarted.dispatchRefund(ctx, &hub, now.Add(time.Minute)); err != nil || !ok {
		t.Fatal("missed retry", err)
	}
	if ok, err := in.dispatchRefund(ctx, &hub, now.Add(2*time.Minute)); err != nil || ok {
		t.Fatal("repeated accepted notification", err)
	}
	checkState("handed_off")
	if len(hub.events) != 2 || !reflect.DeepEqual(hub.events[0], hub.events[1]) {
		t.Fatal("event identity changed across retry")
	}
	e := hub.events[0]
	payload, _ := json.Marshal(e)
	if strings.Contains(string(payload), q.Body) || strings.Contains(string(payload), q.Key) {
		t.Fatal("customer data reached the event")
	}
	if e.Source != "deployment-manager" || !strings.HasSuffix(e.EventType, ".notification.v1") || e.Payload["urgency"] != "high" || e.Payload["sensitivity"] != "private" || e.Payload["category"] != "refund-questions" || e.Payload["context_url"] != "/?page=people&app=hidden" || !strings.Contains(e.Payload["body"].(string), "2 Jan 2027, 09:00 UTC") || e.Payload["correlation"].(map[string]any)["due"] != "2027-01-02T09:00:00Z" {
		t.Fatalf("wrong notification %+v", e)
	}
}
func TestRefundNoticeSkipsClosedTestAndNonRefund(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	in := Inbox{DB: db}
	q := Question{Kind: "Refund", App: "hidden", Shop: "Your website", Key: "answered", Due: "2027-01-02T04:00:00Z", Body: "help"}
	if err := in.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	if err := in.Save(ctx, Question{ID: 1, App: q.App, Draft: "Answered.", Revision: 1, Answered: true}); err != nil {
		t.Fatal(err)
	}
	q.Key = "test"
	if err := in.Add(database.WithTestMode(ctx), q); err != nil {
		t.Fatal(err)
	}
	q.Kind = "Review"
	q.Key = "review"
	if err := in.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	var hub fakeEvents
	if sent, err := in.dispatchRefund(ctx, &hub, time.Now()); sent || err != nil || len(hub.events) != 0 {
		t.Fatal("unwanted event", err)
	}
}
