package meter

import (
	"context"
	"testing"
	"time"

	"compute-manager/internal/rental/rentaltest"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	meterv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/meter"
)

func TestMeterFollowsAuthenticatedOwner(t *testing.T) {
	w := rentaltest.New(t)
	w.CreditCeiling = 90
	if _, err := w.DB.Exec(`
 INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,created_at) VALUES ('intent-a','k1','a','fake',''),('intent-b','k2','b','fake','');
 INSERT INTO rentals(id,request_key,purpose,starts_at,ends_at,owner,provider,payer,state,detail_json,created_at,updated_at) VALUES ('i1','r1','person','x','x','a','fake',2,'on','{"credit_minutes":12}','',''),('i2','r2','person','x','x','b','fake',2,'on','{"credit_minutes":50}','',''),('i3','r3','person','x','x','a','fake',1,'on','{}','','');
 INSERT INTO reservations(id,instance_id,intent_id,state,quantity,meter_key,held_at) VALUES
 ('legacy','i1','','held',12,'compute_minutes',''),('new','','intent-a','held',6,'compute_minutes',''),('other','','intent-b','held',30,'compute_minutes','');
 UPDATE reservations SET expires_at='2026-12-18T01:02:03.123456Z' WHERE id='new';
 INSERT INTO usage_records(id,instance_id,tenant,quantity,started_at) VALUES ('u1','i1','a',3,''),('u2','i2','b',7,'');`); err != nil {
		t.Fatal(err)
	}
	s := &service{db: w.DB, credit: w.Engine}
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
		if err != nil || ceiling.Msg.Used != 12 || ceiling.Msg.Limit != 90 {
			t.Fatalf("ceiling %v %v", ceiling, err)
		}
		if uerr != nil || len(usage.Msg.Usage) != 1 || usage.Msg.Usage[0].Tenant != "a" {
			t.Fatalf("usage %v %v", usage, uerr)
		}
	}
	req := connect.NewRequest(&meterv1.ReservationsRequest{State: "held"})
	if _, err := s.Reservations(context.Background(), req); connect.CodeOf(err) != connect.CodeUnauthenticated {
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
