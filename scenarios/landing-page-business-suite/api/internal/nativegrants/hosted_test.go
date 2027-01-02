package nativegrants

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/lpbsidentity"
)

// Multiple connections share a dedicated schema inside the disposable fixture.
func TestHostedApprovalPostgres(t *testing.T) {
	if os.Getenv("HOSTED_APPROVAL_FIXTURE") != "1" {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	db, err := sql.Open("postgres", "host=/var/run/postgresql user=postgres dbname=postgres sslmode=disable search_path=approval_fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(3)
	schema, err := os.ReadFile("../commerce/operations_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, ddl, ok := strings.Cut(string(schema), "CREATE TABLE IF NOT EXISTS hosted_account_approvals (")
	if !ok {
		t.Fatal("missing approval schema")
	}
	ddl, _, _ = strings.Cut(ddl, ");")
	_, sessions, ok := strings.Cut(string(schema), "CREATE TABLE IF NOT EXISTS user_sessions (")
	if !ok {
		t.Fatal("missing session schema")
	}
	sessions, _, _ = strings.Cut(sessions, ");")
	const session = "22222222-2222-2222-2222-222222222222"
	const user = "11111111-1111-1111-1111-111111111111"
	_, err = db.Exec("CREATE SCHEMA approval_fixture; CREATE TABLE users(id UUID PRIMARY KEY); INSERT INTO users VALUES ('" + user + "'); CREATE TABLE user_sessions (" + sessions + "); INSERT INTO user_sessions(id,user_id,refresh_token_hash,expires_at) VALUES ('" + session + "','" + user + "','fixture',now()+interval '1 hour'); CREATE TABLE handoffs(subject_id UUID, workspace TEXT); CREATE TABLE hosted_account_approvals (" + ddl + ");")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewRepository(db)
	b := HostedBinding{"web-console", "tenant", "installation", "local-user", "workspace", "account:read"}
	verifier := strings.Repeat("A", 43)
	digest := sha256.Sum256([]byte(verifier))
	begin := func() HostedRequest {
		req, err := repo.BeginHosted(ctx, b, base64.RawURLEncoding.EncodeToString(digest[:]))
		if err != nil {
			t.Fatal(err)
		}
		shown, err := repo.ReviewHosted(ctx, req.ID)
		if err != nil || shown.HostedBinding != b || shown.ExpiresAt.IsZero() {
			t.Fatalf("review: %v", err)
		}
		return shown
	}
	save := func(ctx context.Context, tx *sql.Tx, binding HostedBinding, subject, consent string) error {
		if binding != b || subject != user || consent != session {
			return errors.New("incorrect consent binding")
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO handoffs VALUES ($1,$2)", subject, binding.Workspace)
		return err
	}
	rejected := func(req HostedRequest, v string) {
		t.Helper()
		if _, err := repo.withHostedHandoff(ctx, req, v, false, save); err != ErrRejected {
			t.Fatalf("expected rejection: %v", err)
		}
	}
	req := begin()
	if state, err := repo.withHostedHandoff(ctx, req, verifier, false, save); err != nil || state != "pending" {
		t.Fatalf("pending: %v", err)
	}
	if _, err := repo.withHostedHandoff(ctx, req, verifier, false, save); err != ErrPollTooSoon {
		t.Fatalf("poll: %v", err)
	}
	if state, err := repo.withHostedHandoff(ctx, req, verifier, true, nil); err != nil || state != "canceled" {
		t.Fatalf("cancel: %v", err)
	}
	if repo.DecideHosted(ctx, req, user, session, true) != ErrRejected {
		t.Fatal("approved canceled request")
	}
	req = begin()
	if err := repo.DecideHosted(ctx, req, user, session, false); err != nil {
		t.Fatal(err)
	}
	if state, err := repo.withHostedHandoff(ctx, req, verifier, false, save); err != nil || state != "denied" {
		t.Fatalf("denial: %v", err)
	}
	req = begin()
	if _, err := db.Exec("UPDATE hosted_account_approvals SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	rejected(req, verifier)
	if repo.DecideHosted(ctx, req, user, session, true) != ErrRejected {
		t.Fatal("approved expired request")
	}
	req = begin()
	if err := repo.DecideHosted(ctx, req, user, session, true); err != nil {
		t.Fatal(err)
	}
	if repo.DecideHosted(ctx, req, user, session, false) != ErrRejected {
		t.Fatal("replaced decision")
	}
	if n, err := repo.PurgeExpiredHosted(ctx); err != nil || n != 3 {
		t.Fatalf("purge: %d %v", n, err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM hosted_account_approvals").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected only live approval after cleanup, count=%d err=%v", count, err)
	}
	other := req
	other.Principal = "another"
	rejected(other, verifier)
	rejected(req, strings.Repeat("B", 43))
	failure := errors.New("fixture failed after writing session")
	rollback := func(ctx context.Context, tx *sql.Tx, binding HostedBinding, subject, consent string) error {
		if err := save(ctx, tx, binding, subject, consent); err != nil {
			return err
		}
		return failure
	}
	if state, err := repo.withHostedHandoff(ctx, req, verifier, false, rollback); err != failure || state != "" {
		t.Fatalf("failed handoff: %v", err)
	}
	assertCount := func(want int) {
		t.Helper()
		var got int
		if err := db.QueryRow("SELECT count(*) FROM handoffs").Scan(&got); err != nil || got != want {
			t.Fatalf("expected %d committed handoffs, got %d: %v", want, got, err)
		}
	}
	assertCount(0)
	// Hold the winning transaction open until PostgreSQL sees a second
	// connection waiting for the same row.
	waiting := make(chan struct{})
	release := make(chan struct{})
	first := make(chan error, 1)
	go func() {
		state, err := repo.withHostedHandoff(ctx, req, verifier, false, func(ctx context.Context, tx *sql.Tx, binding HostedBinding, subject, consent string) error {
			close(waiting)
			<-release
			return save(ctx, tx, binding, subject, consent)
		})
		if err == nil && state != "consumed" {
			err = errors.New("unexpected handoff state")
		}
		first <- err
	}()
	select {
	case <-waiting:
	case err := <-first:
		t.Fatalf("first redemption did not reach handoff: %v", err)
	}
	second := make(chan error, 1)
	go func() {
		_, err := repo.withHostedHandoff(ctx, req, verifier, false, save)
		second <- err
	}()
	var blocked bool
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		err = db.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE 'UPDATE hosted_account_approvals%')").Scan(&blocked)
		if err != nil || blocked {
			break
		}
	}
	close(release)
	if err != nil || !blocked {
		t.Fatalf("concurrent redemption did not wait for lock: %v", err)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != ErrRejected {
		t.Fatalf("concurrent redemption: %v", err)
	}
	rejected(req, verifier)
	assertCount(1)

	issue := func() HostedSession {
		t.Helper()
		request := begin()
		if err := repo.DecideHosted(ctx, request, user, session, true); err != nil {
			t.Fatal(err)
		}
		status, grant, err := repo.ResumeHosted(ctx, request, verifier, false)
		if err != nil || status != "consumed" || len(grant.Secret) != 43 || !grant.ExpiresAt.After(time.Now()) {
			t.Fatalf("issue: %s %v", status, err)
		}
		return grant
	}
	grant := issue()
	console := b
	b.Client = "system-monitor"
	if _, err := repo.ResolveHostedAccount(ctx, b, grant.Secret); err != ErrRejected {
		t.Fatal("Vega accepted Web Console approval")
	}
	vega := issue()
	if subject, err := repo.ResolveHostedAccount(ctx, b, vega.Secret); err != nil || subject != user {
		t.Fatalf("Vega approval: %v", err)
	}
	var label string
	if err := db.QueryRow("SELECT user_agent FROM user_sessions WHERE refresh_token_hash=$1", hostedDigest(b, vega.Secret)).Scan(&label); err != nil || label != "Vega" {
		t.Fatalf("wrong app in device history %q: %v", label, err)
	}
	if _, err := repo.ResolveHostedAccount(ctx, console, vega.Secret); err != ErrRejected {
		t.Fatal("Web Console accepted Vega approval")
	}
	if err := repo.DisconnectHosted(ctx, b, vega.Secret); err != nil {
		t.Fatal(err)
	}
	b = console
	if subject, err := repo.ResolveHostedAccount(ctx, b, grant.Secret); err != nil || subject != user {
		t.Fatalf("resolve: %v", err)
	}
	for i := 0; i < 6; i++ {
		changed := b
		fields := []*string{&changed.Client, &changed.Tenant, &changed.Installation, &changed.Principal, &changed.Workspace, &changed.Scope}
		*fields[i] = "other"
		if _, err := repo.ResolveHostedAccount(ctx, changed, grant.Secret); err != ErrRejected {
			t.Fatalf("binding %d: %v", i, err)
		}
	}
	var exposed bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM user_sessions WHERE refresh_token_hash IN ($1,$2))", grant.Secret, hashCode(grant.Secret)).Scan(&exposed); err != nil || exposed {
		t.Fatal("hosted credential stored raw or usable as ordinary refresh")
	}
	if err := repo.DisconnectHosted(ctx, b, grant.Secret); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveHostedAccount(ctx, b, grant.Secret); err != ErrRejected {
		t.Fatal("disconnect failed")
	}
	grant = issue()
	if _, err := db.Exec("UPDATE user_sessions SET revoked=true WHERE auth_method='hosted_read'"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveHostedAccount(ctx, b, grant.Secret); err != ErrRejected {
		t.Fatal("website revocation ignored")
	}
	grant = issue()
	if _, err := db.Exec("UPDATE user_sessions SET absolute_expires_at=now() WHERE auth_method='hosted_read'"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveHostedAccount(ctx, b, grant.Secret); err != ErrRejected {
		t.Fatal("absolute expiry ignored")
	}
	// account:connect shares the approval protocol but issues an ordinary,
	// refreshable machine session. A read approval never redeems as connect.
	read := b
	b.Scope = lpbsidentity.HostedScopeConnect
	connect := begin()
	if err := repo.DecideHosted(ctx, connect, user, session, true); err != nil {
		t.Fatal(err)
	}
	asRead := connect
	asRead.Scope = lpbsidentity.HostedScopeRead
	rejected(asRead, verifier)
	status, machine, err := repo.ResumeHosted(ctx, connect, verifier, false)
	if err != nil || status != "consumed" || machine.Secret != "" || len(machine.RefreshToken) != 64 || !machine.ExpiresAt.After(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("connect: %s %v", status, err)
	}
	var method, machineLabel, machineSession string
	var inherited bool
	if err := db.QueryRow(`SELECT s.id,s.auth_method,s.user_agent,s.absolute_expires_at=c.authenticated_at+interval '90 days'
 FROM user_sessions s JOIN user_sessions c ON c.id=$2 WHERE s.refresh_token_hash=$1 AND s.user_id=$3 AND NOT s.revoked`, hashCode(machine.RefreshToken), session, user).Scan(&machineSession, &method, &machineLabel, &inherited); err != nil || method != "hosted_connect" || machineLabel != "Aquila · installation" || !inherited {
		t.Fatalf("machine session %q %q inherited=%v: %v", method, machineLabel, inherited, err)
	}
	if _, err := repo.ResolveHostedAccount(ctx, b, machine.RefreshToken[:43]); err != ErrRejected {
		t.Fatal("connect binding resolved as read-only access")
	}
	b = read
	pendingRead := begin()
	if err := repo.DecideHosted(ctx, pendingRead, user, machineSession, true); err != ErrRejected {
		t.Fatal("machine session approved another request")
	}
	if _, err := repo.withHostedHandoff(ctx, pendingRead, verifier, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE user_sessions SET authenticated_at=now()-interval '90 days' WHERE id=$1", session); err != nil {
		t.Fatal(err)
	}
	b.Scope = lpbsidentity.HostedScopeConnect
	stale := begin()
	if err := repo.DecideHosted(ctx, stale, user, session, true); err != nil {
		t.Fatal(err)
	}
	if _, late, err := repo.ResumeHosted(ctx, stale, verifier, false); err != ErrRejected || late.RefreshToken != "" {
		t.Fatal("approval extended an expired sign-in")
	}
	b = read
	if _, err := db.Exec("UPDATE user_sessions SET authenticated_at=now() WHERE id=$1", session); err != nil {
		t.Fatal(err)
	}
	req = begin()
	if err := repo.DecideHosted(ctx, req, session, session, true); err != ErrRejected {
		t.Fatal("accepted wrong customer")
	}
	if err := repo.DecideHosted(ctx, req, user, session, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE user_sessions SET revoked=true WHERE id=$1", session); err != nil {
		t.Fatal(err)
	}
	if _, grant, err := repo.ResumeHosted(ctx, req, verifier, false); err != ErrRejected || grant.Secret != "" {
		t.Fatal("revoked consent still issued a session")
	}
}
