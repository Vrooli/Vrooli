package meter

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"compute-manager/internal/store"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	meterv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/meter"
	_ "modernc.org/sqlite"
)

func TestMeterFollowsAuthenticatedOwner(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
 INSERT INTO tenant_ceiling_holds VALUES ('pending','a',4,'2999-01-01T00:00:00Z'),('other','b',50,'2999-01-01T00:00:00Z');
 INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,created_at) VALUES ('intent-a','k1','a','fake',''),('intent-b','k2','b','fake','');
 INSERT INTO instances(id,provider,provider_instance_id,state,tenant,created_at,expires_at) VALUES ('i1','fake','1','running','a','','');
 INSERT INTO reservations(id,instance_id,intent_id,state,quantity,meter_key,held_at) VALUES
 ('legacy','i1','','held',12,'compute_minutes',''),('new','','intent-a','held',6,'compute_minutes',''),('other','','intent-b','held',30,'compute_minutes','');
 UPDATE reservations SET expires_at='2026-12-18T01:02:03.123456Z' WHERE id='new';
 INSERT INTO usage_records(id,instance_id,tenant,quantity,started_at) VALUES ('u1','i1','a',3,''),('u2','i2','b',7,'');`); err != nil {
		t.Fatal(err)
	}
	s := &service{db: db, limit: 90}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "a", Verified: true})
	for _, claim := range []string{"", "a", "b"} {
		ceiling, err := s.Ceiling(ctx, connect.NewRequest(&meterv1.CeilingRequest{Tenant: claim}))
		usage, uerr := s.Usage(ctx, connect.NewRequest(&meterv1.UsageRequest{Tenant: claim}))
		if claim == "b" {
			if connect.CodeOf(err) != connect.CodePermissionDenied || connect.CodeOf(uerr) != connect.CodePermissionDenied {
				t.Fatalf("foreign claim %v %v", err, uerr)
			}
			continue
		}
		if err != nil || ceiling.Msg.Used != 22 || ceiling.Msg.Limit != 90 {
			t.Fatalf("ceiling %v %v", ceiling, err)
		}
		if uerr != nil || len(usage.Msg.Usage) != 1 || usage.Msg.Usage[0].Tenant != "a" {
			t.Fatalf("usage %v %v", usage, uerr)
		}
	}
	req := connect.NewRequest(&meterv1.ReservationsRequest{State: "held"})
	if _, err := s.Reservations(context.Background(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous: %v", err)
	}
	rows, err := s.Reservations(ctx, req)
	if err != nil || len(rows.Msg.Reservations) != 2 {
		t.Fatalf("reservations %v %v", rows, err)
	}
	for _, r := range rows.Msg.Reservations {
		if r.Id == "new" && r.GetExpiresAt().AsTime().UTC().Format(time.RFC3339Nano) != "2026-12-18T01:02:03.123456Z" {
			t.Fatalf("missing exact deadline: %v", r)
		}
		if r.Id == "legacy" && r.GetExpiresAt() != nil {
			t.Fatal("invented a historical deadline")
		}
		if r.Id == "other" {
			t.Fatal("foreign reservation")
		}
	}
}
