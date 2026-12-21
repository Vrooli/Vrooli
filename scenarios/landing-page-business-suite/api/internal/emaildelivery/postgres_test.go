package emaildelivery

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

type fixtureAdapter func(Message) Outcome

func (a fixtureAdapter) Send(_ context.Context, _ Provider, m Message) Outcome { return a(m) }

func TestPostgresDelivery(t *testing.T) {
	if os.Getenv("MAIL_DELIVERY_FIXTURE") != "1" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := sql.Open("postgres", "host=/var/run/postgresql user=postgres dbname=postgres sslmode=disable search_path=mail_fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	schema, err := os.ReadFile("../administration/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(schema), "CREATE TABLE IF NOT EXISTS email_providers (")
	if !ok {
		t.Fatal("missing provider schema")
	}
	before, tail, ok := strings.Cut(rest, "CREATE TABLE IF NOT EXISTS email_provider_circuits (")
	if !ok {
		t.Fatal("missing circuit schema")
	}
	circuit, _, _ := strings.Cut(tail, ");")
	exec("CREATE SCHEMA mail_fixture; CREATE TABLE IF NOT EXISTS email_providers (" + before + "CREATE TABLE IF NOT EXISTS email_provider_circuits (" + circuit + ");")
	exec(`CREATE TABLE auth_tokens(id UUID PRIMARY KEY, used_at timestamp, expires_at timestamp DEFAULT 'infinity', delivery_status text, provider_status text, provider text, provider_message_id text,delivery_error text);
 INSERT INTO email_providers(id,transport,credential_ref,supported_purposes,enabled,published_limits)
 VALUES ('fixture','fake','none','["signin"]',TRUE,'{"day":10}')`)
	now := time.Now().UTC().Add(time.Minute)
	ctx := context.Background()
	sends := 0
	worker := Worker{DB: db, Now: func() time.Time { return now }, Adapters: map[string]Adapter{}}
	enqueue := func(key string) {
		exec(`INSERT INTO email_outbox(dedupe_key,purpose,recipient,sender,subject,text_body,expires_at)
 VALUES ($1,'signin','recipient@example.test','sender@example.test','Sign in','fixture',$2)`, key, now.Add(time.Minute))
	}
	check := func(key, status, outcome string, count int) {
		t.Helper()
		var actual, last string
		var attempts int
		err := db.QueryRow(`SELECT o.status,o.attempts,COALESCE(a.outcome,'') FROM email_outbox o LEFT JOIN email_attempts a ON a.outbox_id=o.id AND a.attempt_number=o.attempts WHERE o.dedupe_key=$1`, key).Scan(&actual, &attempts, &last)
		if err != nil || actual != status || last != outcome || count != attempts {
			t.Errorf("%s: status %q outcome %q attempts %d err %v", key, actual, last, attempts, err)
		}
	}
	run := func() {
		t.Helper()
		if _, err := worker.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	enqueue("uncertain")
	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome { sends++; return Outcome{Kind: OutcomeUnknown, Detail: "private diagnostic"} })
	run()
	now = now.Add(6 * time.Minute)
	run()
	check("uncertain", "unknown", "unknown", 1)
	if sends != 1 {
		t.Errorf("uncertain message sent %d times", sends)
	}
	enqueue("interrupted")
	exec(`UPDATE email_outbox SET status='claimed',attempts=1,provider_id='fixture',lease_expires_at=$1 WHERE dedupe_key='interrupted'`, now.Add(-time.Second))
	exec(`INSERT INTO email_attempts(outbox_id,provider_id,attempt_number,idempotency_key,outcome)
 SELECT id,'fixture',1,'interrupted','in_flight' FROM email_outbox WHERE dedupe_key='interrupted'`)
	run()
	check("interrupted", "unknown", "unknown", 1)

	var leaked bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT FROM email_outbox WHERE last_error LIKE '%private%') OR EXISTS (SELECT FROM email_attempts WHERE diagnostic_code LIKE '%private%')`).Scan(&leaked); err != nil || leaked {
		t.Fatal("raw transport detail reached storage")
	}
	enqueue("late")
	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome {
		sends++
		now = now.Add(6 * time.Minute)
		run()
		return Outcome{Kind: OutcomeAccepted, ProviderMessageID: "late-id"}
	})
	run()
	check("late", "unknown", "unknown", 1)
	if sends != 2 {
		t.Fatalf("unexpected sends: %d", sends)
	}

	// Simulate a failure in the dependent sign-in projection. None of the
	// preceding settlement writes may commit independently.
	enqueue("atomic")
	exec(`WITH token AS (INSERT INTO auth_tokens(id) VALUES (gen_random_uuid()) RETURNING id)
 UPDATE email_outbox SET template_ref='auth.sign-in',template_data=jsonb_build_object('auth_token_id',token.id)
 FROM token WHERE dedupe_key='atomic'`)
	exec(`ALTER TABLE auth_tokens ADD CONSTRAINT fixture_projection_failure CHECK (delivery_status IS NULL)`)
	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome { return Outcome{Kind: OutcomeAccepted} })
	if _, err := worker.ProcessOnce(ctx); err == nil {
		t.Fatal("expected projection failure")
	}
	check("atomic", "claimed", "in_flight", 1)
	exec("ALTER TABLE auth_tokens DROP CONSTRAINT fixture_projection_failure")
	now = now.Add(6 * time.Minute)
	run()
	check("atomic", "unknown", "unknown", 1)

	// A new UTC day must permit delivery even if yesterday was exhausted.
	exec(`UPDATE email_quota_windows SET used_count=ceiling`)
	now = now.Add(24 * time.Hour)
	enqueue("rollover")
	exec(`INSERT INTO auth_tokens(id) VALUES ('10000000-0000-0000-0000-000000000000');
 UPDATE email_outbox SET template_ref='auth.sign-in', template_data='{"auth_token_id":"10000000-0000-0000-0000-000000000000"}' WHERE dedupe_key='rollover'`)
	run()
	check("rollover", "accepted", "accepted", 1)
	var delivered bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT FROM auth_tokens WHERE delivery_status='sent' AND provider='fixture')`).Scan(&delivered); err != nil || !delivered {
		t.Error("missing sign-in delivery projection")
	}
	var used int
	if err := db.QueryRow(`SELECT used_count FROM email_quota_windows WHERE provider_id='fixture' AND window_key='day'`).Scan(&used); err != nil || used != 1 {
		t.Errorf("new day usage %d", used)
	}

	enqueue("early-event")
	exec(`UPDATE email_outbox SET template_ref='auth.sign-in',template_data='{"auth_token_id":"10000000-0000-0000-0000-000000000001"}' WHERE dedupe_key='early-event';
 INSERT INTO auth_tokens(id,provider_status,delivery_status) VALUES ('10000000-0000-0000-0000-000000000001','bounce','rejected')`)
	run()
	check("early-event", "accepted", "accepted", 1)
	var preserved bool
	if err := db.QueryRow(`SELECT delivery_status='rejected' FROM auth_tokens WHERE provider_status='bounce'`).Scan(&preserved); err != nil || !preserved {
		t.Error("acceptance overwrote earlier bounce")
	}

	enqueue("rate-limit")
	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome { return Outcome{Kind: OutcomeTemporary, RetryAt: now.Add(30 * time.Second)} })
	run()
	check("rate-limit", "retry", "temporary", 1)
	now = now.Add(10 * time.Second)
	run()
	check("rate-limit", "retry", "temporary", 1)
	exec(`INSERT INTO email_providers(id,transport,credential_ref,supported_purposes,enabled,cost_rank)
 VALUES ('other','fake','none','["signin"]',TRUE,1);
 UPDATE email_providers SET enabled=FALSE WHERE id='fixture'`)
	now = now.Add(21 * time.Second)
	run()
	check("rate-limit", "retry", "temporary", 1)
	exec("UPDATE email_providers SET enabled=TRUE WHERE id='fixture'")
	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome { return Outcome{Kind: OutcomeAccepted} })
	now = now.Add(6 * time.Second)
	run()
	check("rate-limit", "accepted", "accepted", 2)

	// Hold the first row as another worker would during claim. An aged
	// low-priority message must beat fresh sign-ins, while fresh sign-ins
	// still outrank equally recent notifications.
	exec("UPDATE email_providers SET enabled=FALSE WHERE id='other'")
	for _, key := range []string{"locked", "aged", "fresh", "urgent"} {
		enqueue(key)
	}
	exec(`UPDATE email_outbox SET
	    priority=CASE WHEN dedupe_key='urgent' THEN 100 ELSE 40 END,
	    available_at=$1::timestamp - CASE dedupe_key
	      WHEN 'locked' THEN interval '3 minutes'
	      WHEN 'aged' THEN interval '2 minutes'
	      ELSE interval '0 seconds' END
	    WHERE status='pending'`, now)
	lock, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.Exec("SELECT id FROM email_outbox WHERE dedupe_key='locked' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	run()
	check("aged", "accepted", "accepted", 1)
	check("locked", "pending", "", 0)
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	run()
	check("locked", "accepted", "accepted", 1)
	run()
	check("urgent", "accepted", "accepted", 1)
	check("fresh", "pending", "", 0)
	run()
	check("fresh", "accepted", "accepted", 1)

	worker.Adapters["fixture"] = fixtureAdapter(func(Message) Outcome { t.Fatal("sent a retired challenge"); return Outcome{} })
	for _, key := range []string{"already-used", "expired-token", "missing-token", "malformed-token"} {
		enqueue(key)
		exec(`WITH token AS (
         INSERT INTO auth_tokens(id,used_at,expires_at)
         VALUES (gen_random_uuid(),CASE WHEN $1='already-used' THEN NOW() END,
           CASE WHEN $1='expired-token' THEN NOW()-interval '1 minute' ELSE 'infinity'::timestamp END) RETURNING id)
         UPDATE email_outbox SET template_ref='auth.sign-in',
           template_data=jsonb_build_object('auth_token_id',CASE WHEN $1='missing-token' THEN gen_random_uuid()::text WHEN $1='malformed-token' THEN 'invalid' ELSE token.id::text END)
         FROM token WHERE dedupe_key=$1`, key)
		run()
		check(key, "expired", "", 0)
	}
	enqueue("expired-malformed")
	exec(`UPDATE email_outbox SET expires_at=$1,template_ref='auth.sign-in',template_data='{"auth_token_id":"invalid"}' WHERE dedupe_key='expired-malformed'`, now)
	run()
	check("expired-malformed", "expired", "", 0)
	exec("INSERT INTO email_suppressions(recipient,reason) VALUES ('recipient@example.test','bounce')")
	for _, state := range []string{"expired", "suppressed"} {
		enqueue(state)
		exec(`WITH token AS (INSERT INTO auth_tokens(id,delivery_status) VALUES (gen_random_uuid(),'queued') RETURNING id)
    UPDATE email_outbox SET template_ref='auth.sign-in', template_data=jsonb_build_object('auth_token_id',token.id),
    expires_at=CASE WHEN dedupe_key='expired' THEN $2 ELSE expires_at END FROM token WHERE dedupe_key=$1`, state, now)
		run()
		check(state, state, "", 0)
		var failed bool
		if err := db.QueryRow(`SELECT t.delivery_status='failed' AND t.delivery_error=o.last_error FROM email_outbox o JOIN auth_tokens t ON t.id=(o.template_data->>'auth_token_id')::uuid WHERE o.dedupe_key=$1`, state).Scan(&failed); err != nil || !failed {
			t.Errorf("%s projection: failed=%v err=%v", state, failed, err)
		}
	}

	// A sign-in code appears in the subject as well as both body formats.
	for _, state := range []string{"claimed", "pending", "retry", "failed", "accepted", "unknown"} {
		enqueue("retain-check-" + state)
		exec(`UPDATE email_outbox SET status=$2, subject='code', text_body='text', html_body='html', provider_message_id='keep' WHERE dedupe_key=$1`, "retain-check-"+state, state)
	}
	enqueue("contact")
	exec("UPDATE email_outbox SET purpose='contact_form',status='accepted' WHERE dedupe_key='contact'")
	enqueue("magic")
	exec("UPDATE email_outbox SET purpose='magic_link',status='accepted' WHERE dedupe_key='magic'")
	if n, err := PurgeAuthPayloads(ctx, db); err != nil || n == 0 {
		t.Fatalf("purge count=%d err=%v", n, err)
	}
	if n, err := PurgeAuthPayloads(ctx, db); err != nil || n != 0 {
		t.Fatalf("repeat purge count=%d err=%v", n, err)
	}
	var leakedPayload bool
	err = db.QueryRow(`SELECT EXISTS(SELECT FROM email_outbox WHERE
	  CASE WHEN purpose IN ('signin','magic_link') AND status NOT IN ('pending','claimed','retry')
	  THEN subject<>'' OR text_body<>'' OR html_body<>''
	  ELSE text_body='' OR subject='' OR (dedupe_key LIKE 'retain-check-%' AND html_body='') END
	  OR (dedupe_key LIKE 'retain-check-%' AND provider_message_id IS DISTINCT FROM 'keep'))`).Scan(&leakedPayload)
	if err != nil || leakedPayload {
		t.Fatalf("unexpected retained or erased mail fields: %v", err)
	}
	check("uncertain", "unknown", "unknown", 1)
	check("urgent", "accepted", "accepted", 1)
}
