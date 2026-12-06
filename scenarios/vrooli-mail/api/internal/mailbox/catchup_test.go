package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type catchupFixture struct {
	providerFixture
	histories  map[string]gmail.HistoryPage
	wantStart  string
	historyErr error
	fail       bool
}

func (p *catchupFixture) ListHistory(_ context.Context, _ string, start, page string, max int) (gmail.HistoryPage, error) {
	if p.historyErr != nil {
		return gmail.HistoryPage{}, p.historyErr
	}
	want := p.wantStart
	if want == "" {
		want = "start"
	}
	if start != want || max != 1 {
		return gmail.HistoryPage{}, errors.New("incorrect cursor")
	}
	return p.histories[page], nil
}
func (p *catchupFixture) GetMessage(ctx context.Context, binding, id string) (gmail.Message, error) {
	if id == "deleted" {
		return gmail.Message{}, gmail.ErrMessageGone
	}
	if p.fail {
		return gmail.Message{}, errors.New("unavailable")
	}
	return p.providerFixture.GetMessage(ctx, binding, id)
}
func TestCatchUpAtomicallyReconcilesOnlyAfterFinalPage(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding'); INSERT INTO mail_captured_messages VALUES ('a','stale','t','old','{}',1,0); INSERT INTO mail_captured_messages VALUES ('a','deleted','t','old','{}',1,0)`); err != nil {
		t.Fatal(err)
	}
	b := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	p := &catchupFixture{providerFixture: providerFixture{pages: map[string]gmail.MessagePage{"": {}}, messages: map[string]gmail.Message{"updated": {ID: "updated", ThreadID: "t", Payload: &gmail.MessagePart{MimeType: "text/plain"}}}}, histories: map[string]gmail.HistoryPage{
		"":   {History: []gmail.HistoryRecord{{ID: "2", MessagesAdded: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "updated"}}}, MessagesDeleted: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "deleted"}}}}}, NextPageToken: "p2"},
		"p2": {HistoryID: "final"},
	}}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	syncer := FullSync{DB: db, Store: store, Bindings: b, Provider: p}
	ctx := context.Background()
	if _, err = syncer.Begin(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	state, err := syncer.Step(ctx, "a")
	if err != nil || state.Phase != "catchup" {
		t.Fatalf("scan %+v %v", state, err)
	}
	p.fail = true
	if _, err = syncer.CatchUpStep(ctx, "a"); err == nil {
		t.Fatal("expected fetch failure")
	}
	unchanged, err := store.Load(ctx, "a", "binding")
	if err != nil || unchanged.PageToken != state.PageToken || unchanged.Revision != state.Revision+1 {
		t.Fatalf("advanced on failure %+v %v", unchanged, err)
	}
	p.fail = false
	first, err := syncer.CatchUpStep(ctx, "a")
	if err != nil || first.Phase != "catchup" || first.PageToken != "p2" || first.StartHistoryID != "start" {
		t.Fatalf("page %+v %v", first, err)
	}
	var stale, deleted int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='stale'`).Scan(&stale); err != nil || stale != 1 {
		t.Fatalf("premature prune %d %v", stale, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='deleted'`).Scan(&deleted); err != nil || deleted != 0 {
		t.Fatalf("delete %d %v", deleted, err)
	}
	if _, err = db.Exec(`CREATE TRIGGER fail_finish BEFORE UPDATE ON mail_sync_state BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = syncer.CatchUpStep(ctx, "a"); err == nil {
		t.Fatal("expected rollback")
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='stale'`).Scan(&stale); err != nil || stale != 1 {
		t.Fatalf("rollback prune %d %v", stale, err)
	}
	if _, err = db.Exec(`DROP TRIGGER fail_finish`); err != nil {
		t.Fatal(err)
	}
	final, err := syncer.CatchUpStep(ctx, "a")
	if err != nil || final.Phase != "idle" || final.StartHistoryID != "final" || final.CapturedCount != 1 {
		t.Fatalf("final %+v %v", final, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='stale'`).Scan(&stale); err != nil || stale != 0 {
		t.Fatalf("stale retained %d %v", stale, err)
	}
	var updated int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='updated'`).Scan(&updated); err != nil || updated != 1 {
		t.Fatalf("updated lost %d %v", updated, err)
	}
}

func TestCatchUpStagesLargePageAndResumesInBoundedChunks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	b := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	p := &catchupFixture{providerFixture: providerFixture{pages: map[string]gmail.MessagePage{"": {}}, messages: map[string]gmail.Message{}}, histories: map[string]gmail.HistoryPage{}}
	changes := make([]gmail.HistoryChange, 0, 121)
	for i := 0; i < 121; i++ {
		id := fmt.Sprintf("m%03d", i)
		changes = append(changes, gmail.HistoryChange{Message: gmail.MessageRef{ID: id}})
		p.messages[id] = gmail.Message{ID: id, ThreadID: "t", Payload: &gmail.MessagePart{MimeType: "text/plain"}}
	}
	p.histories[""] = gmail.HistoryPage{History: []gmail.HistoryRecord{{ID: "2", MessagesAdded: changes}}, HistoryID: "checkpoint"}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	syncer := FullSync{DB: db, Store: store, Bindings: b, Provider: p}
	ctx := context.Background()
	if _, err = syncer.Begin(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = syncer.Step(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	first, err := syncer.CatchUpStep(ctx, "a")
	if err != nil || first.Phase != "catchup" || first.PageToken != "" {
		t.Fatalf("first chunk %+v %v", first, err)
	}
	var remaining int
	if err = db.QueryRow(`SELECT count(*) FROM mail_history_pending WHERE account_id='a'`).Scan(&remaining); err != nil || remaining != 116 {
		t.Fatalf("pending %d %v", remaining, err)
	}
	for i := 0; i < 24; i++ {
		last, e := syncer.CatchUpStep(ctx, "a")
		if e != nil {
			t.Fatal(e)
		}
		if i < 23 && last.Phase != "catchup" {
			t.Fatalf("early completion %+v", last)
		}
		if i == 23 && (last.Phase != "idle" || last.StartHistoryID != "checkpoint") {
			t.Fatalf("final %+v", last)
		}
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE account_id='a'`).Scan(&count); err != nil || count != 121 {
		t.Fatalf("captured %d %v", count, err)
	}
}

func TestIncrementalHistoryKeepsUnchangedMailAndHandlesExpiredCursor(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	b := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	p := &catchupFixture{providerFixture: providerFixture{pages: map[string]gmail.MessagePage{"": {}}, messages: map[string]gmail.Message{"updated": {ID: "updated", ThreadID: "t", Payload: &gmail.MessagePart{MimeType: "text/plain"}}}}, histories: map[string]gmail.HistoryPage{"": {HistoryID: "final"}}}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	syncer := FullSync{DB: db, Store: store, Bindings: b, Provider: p}
	ctx := context.Background()
	if _, err = syncer.Begin(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = syncer.Step(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	idle, err := syncer.CatchUpStep(ctx, "a")
	if err != nil || idle.Phase != "idle" || idle.ReconcileFull {
		t.Fatalf("full complete %+v %v", idle, err)
	}
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('a','unchanged','t','old','{}',1,0); INSERT INTO mail_captured_messages VALUES ('a','deleted','t','old','{}',1,0)`); err != nil {
		t.Fatal(err)
	}
	incremental, err := syncer.BeginIncremental(ctx, "a")
	if err != nil || incremental.ReconcileFull || incremental.StartHistoryID != "final" {
		t.Fatalf("incremental %+v %v", incremental, err)
	}
	if _, err = syncer.BeginIncremental(ctx, "a"); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent incremental %v", err)
	}
	p.wantStart = "final"
	p.histories[""] = gmail.HistoryPage{History: []gmail.HistoryRecord{{ID: "7", MessagesAdded: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "updated"}}}, MessagesDeleted: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "deleted"}}}}}, HistoryID: "new-final"}
	finished, err := syncer.CatchUpStep(ctx, "a")
	if err != nil || finished.Phase != "idle" || finished.StartHistoryID != "new-final" || finished.CapturedCount != 2 {
		t.Fatalf("incremental complete %+v %v", finished, err)
	}
	var keep, del, update int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='unchanged'`).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='deleted'`).Scan(&del); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='updated'`).Scan(&update); err != nil {
		t.Fatal(err)
	}
	if keep != 1 || del != 0 || update != 1 {
		t.Fatalf("incorrect incremental state keep=%d deleted=%d updated=%d", keep, del, update)
	}
	started, err := syncer.BeginIncremental(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	p.historyErr = gmail.ErrHistoryExpired
	if _, err = syncer.CatchUpStep(ctx, "a"); !errors.Is(err, gmail.ErrHistoryExpired) {
		t.Fatalf("expired cursor: %v", err)
	}
	still, err := store.Load(ctx, "a", "binding")
	if err != nil || still.Revision != started.Revision || still.StartHistoryID != "new-final" {
		t.Fatalf("expired cursor moved: %+v %v", still, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE provider_message_id='unchanged'`).Scan(&keep); err != nil || keep != 1 {
		t.Fatalf("expired cursor removed cached mail: %d %v", keep, err)
	}
}

func TestIncrementalLabelChangesRefreshOnlyTheSelectedAccount(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider-a','binding-a','a','a@example.test'),('b','gmail','provider-b','binding-b','b','b@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner-a','connection-a','binding-a'),('b','owner-b','connection-b','binding-b')`); err != nil {
		t.Fatal(err)
	}
	old := gmail.Message{ID: "same", ThreadID: "thread", LabelIDs: []string{"INBOX", "UNREAD"}, Payload: &gmail.MessagePart{MimeType: "text/plain"}}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('b','same','thread','h',?,1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	binding := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner-a", ConnectionID: "connection-a", BindingID: "binding-a", Provider: "gmail", ProviderAccountID: "provider-a", Address: "a@example.test"}}
	provider := &catchupFixture{providerFixture: providerFixture{pages: map[string]gmail.MessagePage{"": {Messages: []gmail.MessageRef{{ID: "same", ThreadID: "thread"}}}}, messages: map[string]gmail.Message{"same": old}}, histories: map[string]gmail.HistoryPage{"": {HistoryID: "checkpoint"}}}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	engine := FullSync{DB: db, Store: store, Bindings: binding, Provider: provider}
	ctx := context.Background()
	if _, err = engine.Begin(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = engine.Step(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = engine.CatchUpStep(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	provider.wantStart = "checkpoint"
	changed := old
	changed.LabelIDs = []string{"STARRED"}
	provider.messages["same"] = changed
	provider.histories[""] = gmail.HistoryPage{History: []gmail.HistoryRecord{{ID: "next", LabelsRemoved: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "same"}, LabelIDs: []string{"INBOX", "UNREAD"}}}, LabelsAdded: []gmail.HistoryChange{{Message: gmail.MessageRef{ID: "same"}, LabelIDs: []string{"STARRED"}}}}}, HistoryID: "after"}
	if _, err = engine.BeginIncremental(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	finished, err := engine.CatchUpStep(ctx, "a")
	if err != nil || finished.Phase != "idle" || finished.CapturedCount != 1 || finished.StartHistoryID != "after" {
		t.Fatalf("sync %+v %v", finished, err)
	}
	for _, item := range []struct {
		account string
		labels  []string
	}{{"a", []string{"STARRED"}}, {"b", []string{"INBOX", "UNREAD"}}} {
		var body []byte
		if err = db.QueryRow(`SELECT payload_json FROM mail_captured_messages WHERE account_id=? AND provider_message_id='same'`, item.account).Scan(&body); err != nil {
			t.Fatal(err)
		}
		var msg gmail.Message
		if err = json.Unmarshal(body, &msg); err != nil || !reflect.DeepEqual(msg.LabelIDs, item.labels) {
			t.Fatalf("account %s labels %v err=%v", item.account, msg.LabelIDs, err)
		}
	}
}
