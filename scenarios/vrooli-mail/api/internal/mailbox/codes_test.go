package mailbox

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/settings"
)

type codeSettingsFixture struct{ policy settings.Policy }

func (f codeSettingsFixture) Read(context.Context) (settings.Policy, error) {
	return f.policy, nil
}
func (f codeSettingsFixture) Update(context.Context, settings.Policy, int64) (settings.Policy, error) {
	return f.policy, nil
}

func TestVerificationCodeRequiresSeparatePermissionAndExtractsRecentCode(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider-a','binding-a','a','a@example.test')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_account_bindings VALUES ('a','owner-a','connection-a','binding-a')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	captured := now.UnixMilli()
	body := base64.RawURLEncoding.EncodeToString([]byte("Your Google verification code is 482913. It expires in 10 minutes."))
	msg, _ := json.Marshal(gmail.Message{ID: "m1", ThreadID: "t1", Snippet: "verification code", InternalDate: strconv.FormatInt(captured, 10), Payload: &gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "From", Value: "Google <no-reply@accounts.google.com>"}, {Name: "Subject", Value: "Google verification code"}}, Body: gmail.PartBody{Data: body}}})
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('a','m1','t1','h',?,?,?)`, msg, captured, 1); err != nil {
		t.Fatal(err)
	}
	binding := &readBindingFixture{active: true}
	baseGrants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: binding, Settings: codeSettingsFixture{policy: settings.Policy{AllowOwnerAgentsRead: true, AllowOwnerAgentsReadCodes: false}}}
	service := VerificationCodeService{DB: db, Grants: baseGrants, Allow: CodePolicyFunc(baseGrants.CodesAllowed), Now: func() time.Time { return now }}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "agent", Owner: "owner-a", Issuer: "issuer", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), agent)
	if _, err = service.Wait(ctx, "a", "google", "", 0, 0, ""); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("code permission was not enforced: %v", err)
	}
	baseGrants.Settings = codeSettingsFixture{policy: settings.Policy{AllowOwnerAgentsRead: true, AllowOwnerAgentsReadCodes: true}}
	service.Grants = baseGrants
	match, err := service.Wait(ctx, "a", "google", "verification", 0, 0, "")
	if err != nil || !match.Found || match.Code != "482913" || match.Subject != "Google verification code" {
		t.Fatalf("code extraction: %+v %v", match, err)
	}
	service.Grants = accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: binding, Settings: codeSettingsFixture{policy: settings.Policy{AllowOwnerAgentsRead: true, AllowOwnerAgentsReadCodes: true, ReadCodesExpiresAtUnix: now.Add(-time.Minute).Unix()}}}
	service.Allow = CodePolicyFunc(service.Grants.(accounts.BindingAwareGrants).CodesAllowed)
	if _, err = service.Wait(ctx, "a", "google", "", 0, 0, ""); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("expired code permission accepted: %v", err)
	}
}

func TestExtractCodeRejectsStatementAccountNumbers(t *testing.T) {
	body := "Your statement is ready. Account number 4740963 appears on page 2 of this statement."
	if code := extractCodeFromParts(body, "Your Discover it Card statement is ready", ""); code != "" {
		t.Fatalf("statement account number accepted as verification code: %q", code)
	}
	if code := extractCodeFromParts("Your verification code is 482913. It expires in 10 minutes.", "Your verification code", ""); code != "482913" {
		t.Fatalf("real verification code rejected: %q", code)
	}
}
