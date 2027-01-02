package phone

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return db
}

func TestSchemaAppliesIdempotently(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatalf("schema is not idempotent: %v", err)
	}
}

func TestAccountRepositoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := NewSQLRepository(newTestDB(t))
	acct := Account{ID: "p1", Provider: "phone", ProviderAccountID: "+15550000000", BindingID: "b1", DisplayName: "Phone", Address: "+15550000000", Platform: PlatformIOS}
	if err := repo.Create(ctx, acct); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Platform != PlatformIOS || got.Address != "+15550000000" {
		t.Fatalf("unexpected account: %+v", got)
	}
	all, err := repo.List(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("list: %v %+v", err, all)
	}
	if err := repo.Create(ctx, Account{ID: "p2", Provider: "phone", ProviderAccountID: "+1555", DisplayName: "x"}); !errors.Is(err, ErrInvalidAccount) {
		t.Fatalf("missing binding accepted: %v", err)
	}
}

func TestAccountRepositorySetAddress(t *testing.T) {
	ctx := context.Background()
	repo := NewSQLRepository(newTestDB(t))
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+15555550100", BindingID: "b1", Address: "+15555550100", Platform: PlatformIOS}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := repo.SetAddress(ctx, "p1", "+16095796202"); err != nil {
		t.Fatalf("set address: %v", err)
	}
	got, err := repo.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	// Only the address changes: identity and binding are untouched.
	if got.Address != "+16095796202" {
		t.Fatalf("address not corrected: %+v", got)
	}
	if got.ProviderAccountID != "+15555550100" || got.BindingID != "b1" || got.ID != "p1" {
		t.Fatalf("set address altered account identity: %+v", got)
	}
	if err := repo.SetAddress(ctx, "p1", "  "); !errors.Is(err, ErrInvalidAddress) {
		t.Fatalf("empty address accepted: %v", err)
	}
}

func TestMessageIngestDeduplicatesByMessageID(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	store := MessageStore{DB: db, Now: time.Now}
	msg := Message{AccountID: "p1", MessageID: "g1", Sender: "+15551234567", Body: "Your code is 482913", ReceivedUnixMS: 1_000}
	if err := store.Ingest(ctx, msg); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if err := store.Ingest(ctx, msg); err != nil {
		t.Fatalf("re-ingest: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM phone_messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("dedupe failed, got %d rows", count)
	}
}

func TestIngestServiceAuthorizesAndNormalizes(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	svc := IngestService{Accounts: repo, Messages: MessageStore{DB: db, Now: time.Now}, Auth: BearerAuthorizer{Token: "secret"}, Now: time.Now}

	if _, err := svc.Ingest(ctx, "wrong", IngestRequest{Sender: "+1", Body: "hi"}); !errors.Is(err, ErrIngestUnauthorized) {
		t.Fatalf("bad token accepted: %v", err)
	}
	msg, err := svc.Ingest(ctx, "secret", IngestRequest{Platform: "ios", Sender: "+15551234567", Body: "Your verification code is 482913", ReceivedAt: "2026-12-30T10:00:00Z"})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if msg.Source != SourceWebhookIOS || msg.AccountID != "p1" || msg.MessageID == "" {
		t.Fatalf("unexpected normalized message: %+v", msg)
	}
	if msg.ReceivedUnixMS != time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("received_at not honored: %d", msg.ReceivedUnixMS)
	}
}

func TestPhoneCodeServiceRequiresPermissionAndExtracts(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewSQLRepository(db)
	if err := repo.Create(ctx, Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	store := MessageStore{DB: db, Now: func() time.Time { return now }}
	if err := store.Ingest(ctx, Message{AccountID: "p1", MessageID: "g1", Sender: "22395", Body: "Your Google verification code is 482913. Do not share it.", ReceivedUnixMS: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	allowed := false
	svc := PhoneCodeService{
		Messages: store,
		Accounts: repo,
		Allow:    PhoneCodePolicyFunc(func(context.Context) (bool, error) { return allowed, nil }),
		Now:      func() time.Time { return now },
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "agent", Owner: "owner-a", Issuer: "issuer", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{PhoneReadScope}, ExpiresAt: now.Add(time.Hour)}
	agentCtx := identity.WithPrincipal(ctx, agent)

	if _, err := svc.Wait(agentCtx, "p1", "", "", 0, 0, ""); !errors.Is(err, ErrPhoneCodeDenied) {
		t.Fatalf("code permission not enforced: %v", err)
	}
	allowed = true
	match, err := svc.Wait(agentCtx, "p1", "", "verification", 0, 0, "")
	if err != nil || !match.Found || match.Code != "482913" || match.Sender != "22395" {
		t.Fatalf("code extraction failed: %+v %v", match, err)
	}
	if _, err := svc.Wait(agentCtx, "p1", "", "", 0, 0, "482913"); err != nil {
		t.Fatalf("exclude handling errored: %v", err)
	}
}

func TestExtractPhoneCodeAnchorsOnKeywords(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{"Your verification code is 482913", "482913"},
		{"4821 is your one-time passcode", "4821"},
		{"Your order 1234567 has shipped", ""},
		{"Statement balance 4839201 due", ""},
		{"No code here at all", ""},
	}
	for _, tc := range cases {
		if got := extractPhoneCode(tc.body, ""); got != tc.want {
			t.Errorf("extractPhoneCode(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
	if got := redactCodes("code is 482913 now"); strings.Contains(got, "482913") {
		t.Fatalf("redaction leaked the code: %q", got)
	}
}

func TestSetupStatusIOSRequiresReaderEvidence(t *testing.T) {
	now := time.Now()
	blocked := BuildSetupStatus(SetupInputs{Platform: "ios", AccountRegistered: true, IngestConfigured: true, Now: now})
	if blocked.Ready {
		t.Fatal("ios setup reported ready without reader evidence")
	}
	if stepStatus(blocked, StepFullDiskAccess) != StepBlocked {
		t.Fatalf("full_disk_access step should be blocked without a reader report: %+v", blocked.Steps)
	}
	reader := &ReaderStatus{Platform: PlatformIOS, ReaderAvailable: true, MessagesSignedIn: true, ForwardingEnabled: true, FDAGranted: true, LastMessageUnixMS: now.UnixMilli()}
	ready := BuildSetupStatus(SetupInputs{Platform: "ios", AccountRegistered: true, IngestConfigured: true, Reader: reader, LastMessageAtMS: now.UnixMilli(), Now: now})
	if !ready.Ready {
		t.Fatalf("ios setup should be ready: %+v", ready.Steps)
	}
	if !ready.MessagesSignedIn || !ready.ForwardingEnabled || !ready.FDAGranted || ready.LastMessageAt == 0 {
		t.Fatalf("ios readiness flags missing: %+v", ready)
	}
	if stepStatus(ready, StepMacSignedIn) != StepDone || stepStatus(ready, StepForwarding) != StepDone || stepStatus(ready, StepCodeReceived) != StepDone {
		t.Fatalf("ios steps not done: %+v", ready.Steps)
	}
}

func TestSetupStatusAndroidUsesForwarder(t *testing.T) {
	now := time.Now()
	status := BuildSetupStatus(SetupInputs{Platform: "android", AccountRegistered: true, IngestConfigured: true, LastMessageAtMS: now.UnixMilli(), Now: now})
	if !status.Ready {
		t.Fatalf("android setup should be ready with a configured webhook: %+v", status.Steps)
	}
	if stepStatus(status, StepMacSignedIn) != "" {
		t.Fatal("android setup must not require the macOS reader")
	}
	if status.Platform != PlatformAndroid {
		t.Fatalf("platform not normalized: %q", status.Platform)
	}
}

func stepStatus(s SetupStatus, id string) string {
	for _, step := range s.Steps {
		if step.ID == id {
			return step.Status
		}
	}
	return ""
}
