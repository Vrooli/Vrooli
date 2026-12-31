package phone

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

// fakeRelay records the requests it was asked to relay and returns one canned
// reader report. It is the whole transport in these tests.
type fakeRelay struct {
	result   RelayResult
	err      error
	requests []RelayRequest
}

func (f *fakeRelay) Call(_ context.Context, req RelayRequest) (RelayResult, error) {
	f.requests = append(f.requests, req)
	return f.result, f.err
}

// capturedReaderJSON is a real-shaped reader report: a diagnosis plus two
// messages, one of which carries a verification code. The code must survive
// ingestion as captured text so WaitForPhoneCode can find it later.
const capturedReaderJSON = `{
  "diagnosis": {
    "reader_available": true,
    "messages_signed_in": true,
    "forwarding_enabled": true,
    "fda_granted": true,
    "last_message_unix_ms": 1798729028545,
    "self_number": "+16095796202",
    "detail": "ready"
  },
  "messages": [
    {"message_id": "GUID-CODE", "source": "sms", "sender": "22395", "received_unix_ms": 1798729028545, "body": "Your Google verification code is 482913. Do not share it.", "platform": "ios"},
    {"message_id": "GUID-CHAT", "source": "imessage", "sender": "+16095796202", "received_unix_ms": 1798728000000, "body": "Hi", "platform": "ios"}
  ]
}`

func completedRelay(t *testing.T, payload string) *fakeRelay {
	t.Helper()
	if !json.Valid([]byte(payload)) {
		t.Fatalf("fixture is not JSON")
	}
	return &fakeRelay{result: RelayResult{Outcome: RelayOutcomeCompleted, ExitCode: 0, Data: []byte(payload)}}
}

func syncFixture(t *testing.T, relay Relay, nodeID string) (SyncService, *sql.DB, Repository, MessageStore) {
	t.Helper()
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	store := MessageStore{DB: db, Now: time.Now}
	svc := SyncService{
		Relay:    relay,
		Accounts: repo,
		Messages: store,
		Statuses: ReaderStatusStore{DB: db, Now: time.Now},
		NodeID:   nodeID,
		Now:      time.Now,
	}
	return svc, db, repo, store
}

func TestParseReaderOutputRejectsIncompleteReports(t *testing.T) {
	parsed, err := ParseReaderOutput([]byte(capturedReaderJSON))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Diagnosis == nil || !parsed.Diagnosis.ReaderAvailable || len(parsed.Messages) != 2 {
		t.Fatalf("unexpected parse: %+v", parsed)
	}
	if parsed.Diagnosis.SelfNumber != "+16095796202" {
		t.Fatalf("self_number not parsed: %q", parsed.Diagnosis.SelfNumber)
	}
	if _, err := ParseReaderOutput([]byte(`{"messages":[]}`)); !errors.Is(err, ErrReaderSyncUnavailable) {
		t.Fatalf("report without a diagnosis was accepted: %v", err)
	}
	if _, err := ParseReaderOutput([]byte("not json")); !errors.Is(err, ErrReaderSyncUnavailable) {
		t.Fatalf("non-JSON report was accepted: %v", err)
	}
}

func TestSyncServiceDispatchesReaderAndIngests(t *testing.T) {
	ctx := context.Background()
	relay := completedRelay(t, capturedReaderJSON)
	svc, db, repo, _ := syncFixture(t, relay, "node-minimouse")
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1", Platform: PlatformIOS}); err != nil {
		t.Fatal(err)
	}

	result, err := svc.Sync(ctx, "", 25)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if result.AccountID != "p1" || result.NodeID != "node-minimouse" || !result.ReaderAvailable {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.MessagesRead != 2 || result.MessagesIngested != 2 || result.MessagesDuplicate != 0 {
		t.Fatalf("unexpected ingest counts: %+v", result)
	}

	// The reader must be dispatched with codes UNREDACTED so the store can
	// answer WaitForPhoneCode, and against the configured node.
	if len(relay.requests) != 1 {
		t.Fatalf("expected one relay dispatch, got %d", len(relay.requests))
	}
	req := relay.requests[0]
	if req.NodeID != "node-minimouse" || req.Scenario != ReaderScenario || req.Command != ReaderCommand {
		t.Fatalf("unexpected relay request: %+v", req)
	}
	joined := strings.Join(req.Args, " ")
	for _, want := range []string{"--json", "--limit 25", "--redact-codes false"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("reader args %q missing %q", joined, want)
		}
	}

	// The diagnosis is stored so the setup status can describe the Mac.
	status, ok, err := svc.Statuses.Get(ctx, PlatformIOS)
	if err != nil || !ok {
		t.Fatalf("reader status not stored: %v ok=%t", err, ok)
	}
	if !status.MessagesSignedIn || !status.ForwardingEnabled || !status.FDAGranted || status.NodeID != "node-minimouse" {
		t.Fatalf("unexpected reader status: %+v", status)
	}

	// Both messages are captured, newest first.
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM phone_messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 captured messages, got %d", count)
	}
}

func TestSyncServiceDeduplicatesByMessageID(t *testing.T) {
	ctx := context.Background()
	relay := completedRelay(t, capturedReaderJSON)
	svc, db, repo, _ := syncFixture(t, relay, "node-minimouse")
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Sync(ctx, "p1", 0); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	second, err := svc.Sync(ctx, "p1", 0)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if second.MessagesRead != 2 || second.MessagesIngested != 0 || second.MessagesDuplicate != 2 {
		t.Fatalf("repeat sync was not idempotent: %+v", second)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM phone_messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("repeat sync duplicated history: %d rows", count)
	}
}

func TestSyncServiceFailsClosed(t *testing.T) {
	ctx := context.Background()

	// No node id: unconfigured, and the store is never touched.
	unconfigured, db, repo, _ := syncFixture(t, completedRelay(t, capturedReaderJSON), "")
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := unconfigured.Sync(ctx, "p1", 0); !errors.Is(err, ErrReaderSyncUnconfigured) {
		t.Fatalf("unconfigured sync did not fail closed: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM phone_messages`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unconfigured sync wrote %d rows (err=%v)", count, err)
	}

	// A relay failure and a non-completed outcome are both unavailable, not a
	// silent empty read.
	relayErr, _, repo2, _ := syncFixture(t, &fakeRelay{err: errors.New("node unreachable")}, "node-minimouse")
	if err := repo2.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := relayErr.Sync(ctx, "p1", 0); !errors.Is(err, ErrReaderSyncUnavailable) {
		t.Fatalf("relay error not surfaced: %v", err)
	}

	for _, result := range []RelayResult{
		{Outcome: "RELAY_CALL_OUTCOME_TIMED_OUT", Data: []byte(capturedReaderJSON)},
		{Outcome: RelayOutcomeCompleted, ExitCode: 1, Data: []byte(capturedReaderJSON)},
	} {
		bad, _, repo3, _ := syncFixture(t, &fakeRelay{result: result}, "node-minimouse")
		if err := repo3.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := bad.Sync(ctx, "p1", 0); !errors.Is(err, ErrReaderSyncUnavailable) {
			t.Fatalf("outcome %s exit %d accepted: %v", result.Outcome, result.ExitCode, err)
		}
	}
}

func TestSyncServiceResolvesTheSingleAccount(t *testing.T) {
	ctx := context.Background()
	svc, _, repo, _ := syncFixture(t, completedRelay(t, capturedReaderJSON), "node-minimouse")

	// No account registered: nothing to attribute messages to.
	if _, err := svc.Sync(ctx, "", 0); !errors.Is(err, ErrReaderSyncInvalid) {
		t.Fatalf("sync with no account was accepted: %v", err)
	}
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, Account{ID: "p2", Provider: "phone", ProviderAccountID: "+2", BindingID: "b2", Address: "+2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Sync(ctx, "", 0); !errors.Is(err, ErrReaderSyncInvalid) {
		t.Fatalf("ambiguous account was accepted: %v", err)
	}
	if _, err := svc.Sync(ctx, "p1", 0); err != nil {
		t.Fatalf("explicit account rejected: %v", err)
	}
	if _, err := svc.Sync(ctx, "missing", 0); !errors.Is(err, ErrReaderSyncInvalid) {
		t.Fatalf("unknown account was accepted: %v", err)
	}
}

// TestSyncServiceCorrectsAPlaceholderAddress proves the point of the reader's
// self-number derivation: an account still carrying the seeded placeholder
// address is corrected to the device's real number, while a real address and
// the account's credential binding are left alone.
func TestSyncServiceCorrectsAPlaceholderAddress(t *testing.T) {
	ctx := context.Background()

	placeholder, _, repo, _ := syncFixture(t, completedRelay(t, capturedReaderJSON), "node-minimouse")
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+15555550100", BindingID: "b1", Address: "+15555550100", Platform: PlatformIOS}); err != nil {
		t.Fatal(err)
	}
	result, err := placeholder.Sync(ctx, "p1", 0)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if result.AccountAddress != "+16095796202" {
		t.Fatalf("result address = %q, want the discovered number", result.AccountAddress)
	}
	got, err := repo.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Address != "+16095796202" {
		t.Fatalf("placeholder address not corrected: %+v", got)
	}
	if got.BindingID != "b1" || got.ProviderAccountID != "+15555550100" {
		t.Fatalf("address correction touched the binding: %+v", got)
	}

	// An account that already has a real number is not overwritten.
	real, _, repo2, _ := syncFixture(t, completedRelay(t, capturedReaderJSON), "node-minimouse")
	if err := repo2.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+12125551234", BindingID: "b1", Address: "+12125551234", Platform: PlatformIOS}); err != nil {
		t.Fatal(err)
	}
	result2, err := real.Sync(ctx, "p1", 0)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if result2.AccountAddress != "+12125551234" {
		t.Fatalf("real address was overwritten: %q", result2.AccountAddress)
	}
	got2, err := repo2.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got2.Address != "+12125551234" {
		t.Fatalf("real address changed: %+v", got2)
	}
}

// TestSyncServiceWithoutSelfNumberLeavesAddressAlone proves a reader that could
// not derive the device's number does not blank or guess the account address.
func TestSyncServiceWithoutSelfNumberLeavesAddressAlone(t *testing.T) {
	ctx := context.Background()
	const noSelf = `{
	  "diagnosis": {"reader_available": true, "messages_signed_in": true, "forwarding_enabled": true, "fda_granted": true, "last_message_unix_ms": 0, "detail": "ready"},
	  "messages": []
	}`
	svc, _, repo, _ := syncFixture(t, completedRelay(t, noSelf), "node-minimouse")
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+15555550100", BindingID: "b1", Address: "+15555550100", Platform: PlatformIOS}); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Sync(ctx, "p1", 0)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if result.AccountAddress != "+15555550100" {
		t.Fatalf("address changed without a self number: %q", result.AccountAddress)
	}
}

func TestAddressIsPlaceholder(t *testing.T) {
	cases := map[string]bool{
		"":             true,
		"  ":           true,
		"+15555550100": true,
		"+1555":        true,
		"+16095796202": false,
		"+12125551234": false,
		"6095796202":   false,
	}
	for in, want := range cases {
		if got := addressIsPlaceholder(in); got != want {
			t.Errorf("addressIsPlaceholder(%q) = %t, want %t", in, got, want)
		}
	}
}

// TestSyncedCodeIsReadableByWaitForPhoneCode proves the point of the wiring: a
// code that arrived by text is captured by the reader sync and can then be read
// on demand, without the code ever being stored as a credential.
func TestSyncedCodeIsReadableByWaitForPhoneCode(t *testing.T) {
	ctx := context.Background()
	// The fixture's timestamps are fixed, so pin "now" to the fixture's own
	// message time; the code window is 15 minutes.
	fixtureNow := time.UnixMilli(1798729028545)
	relay := completedRelay(t, capturedReaderJSON)
	svc, db, repo, store := syncFixture(t, relay, "node-minimouse")
	svc.Now = func() time.Time { return fixtureNow }
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}

	codes := PhoneCodeService{
		Messages: store,
		Accounts: repo,
		Allow:    PhoneCodePolicyFunc(func(context.Context) (bool, error) { return true, nil }),
		Now:      func() time.Time { return fixtureNow },
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "agent", Owner: "owner-a", Issuer: "issuer", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{PhoneReadScope}, ExpiresAt: fixtureNow.Add(time.Hour)}
	agentCtx := identity.WithPrincipal(ctx, agent)

	if _, err := svc.Sync(ctx, "p1", 0); err != nil {
		t.Fatalf("sync: %v", err)
	}

	match, err := codes.Wait(agentCtx, "p1", "", "verification", 0, 0, "")
	if err != nil {
		t.Fatalf("wait for code: %v", err)
	}
	if !match.Found || match.Code != "482913" || match.MessageID != "GUID-CODE" {
		t.Fatalf("captured code was not readable: %+v", match)
	}

	// The code is not stored anywhere as its own column: the captured body is
	// the only place it lives.
	var bodies int
	if err := db.QueryRow(`SELECT COUNT(*) FROM phone_messages WHERE body LIKE '%482913%'`).Scan(&bodies); err != nil {
		t.Fatal(err)
	}
	if bodies != 1 {
		t.Fatalf("expected the code only inside one captured body, got %d", bodies)
	}
}
