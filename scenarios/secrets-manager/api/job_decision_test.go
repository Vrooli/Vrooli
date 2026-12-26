package main

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

func sqliteJobManager(t *testing.T) *PasswordManager {
	t.Helper()
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "job.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, vault.Schema()); err != nil {
		t.Fatal(err)
	}
	manager := newPasswordManager(db)
	if _, err := manager.ensureVault(ctx, "local", "personal"); err != nil {
		t.Fatal(err)
	}
	if err := manager.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	return manager
}

// [REQ:SEC-JOB-001]
func TestJobDecisionIsAtomicAndResumesAfterRestart(t *testing.T) {
	ctx := context.Background()
	manager := sqliteJobManager(t)
	db := manager.db
	first, second := seedAskingItem(t, manager), seedAskingItem(t, manager)
	request, err := manager.createAccessRequest(ctx, "local", "agent", createAccessRequestInput{Places: []accessRequestPlace{{ItemID: first.ID, Operation: "inject"}, {ItemID: second.ID, Operation: "use"}}, Reason: "fictional release"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER stop_second BEFORE INSERT ON pm_grants WHEN (SELECT count(*) FROM pm_grants)>0 BEGIN SELECT RAISE(ABORT,'injected second write failure'); END`); err != nil {
		t.Fatal(err)
	}
	approve := func() (accessRequest, error) {
		return manager.decideJob(ctx, "local", "owner", request.ID, request.RequestDigest, "approved", "", "once")
	}
	if _, err := approve(); err == nil {
		t.Fatal("wanted injected failure")
	}
	if summary, err := manager.summarizeAccess(ctx, "local"); err != nil || summary.ActiveGrants != 0 || summary.PendingAsks != 1 {
		t.Fatalf("partial decision %#v, %v", summary, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER stop_second`); err != nil {
		t.Fatal(err)
	}
	decision, err := approve()
	if err != nil {
		t.Fatal(err)
	}
	restarted := newPasswordManager(db)
	got, timedOut, err := restarted.waitForAccessRequest(ctx, "local", request.ID, time.Second)
	if err != nil || timedOut || len(got.GrantIDs) != 2 || got.Status != "approved" {
		t.Fatalf("resume %+v %v", got, err)
	}
	for i, id := range got.GrantIDs {
		grant, err := restarted.getGrant(ctx, "local", id)
		if err != nil || grant.ID != decision.GrantIDs[i] || grant.Target != "https://github.com" || grant.ItemID != request.Places[i].ItemID || !grant.OneUse {
			t.Fatalf("grant %+v %v", grant, err)
		}
		if err := restarted.consumeGrantUse(ctx, "local", id); err != nil {
			t.Fatal(err)
		}
		if err := restarted.consumeGrantUse(ctx, "local", id); !errors.Is(err, errAccessDenied) {
			t.Fatalf("second use %v", err)
		}
	}
	if err := restarted.lock(ctx, "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	if result, err := restarted.exitEveryone(ctx, "local"); err != nil || result.RevokedGrants != 2 {
		t.Fatalf("exit %+v %v", result, err)
	}
}

// [REQ:SEC-JOB-002]
func TestJobRejectsStaleItemsAndPersistentSensitiveAccess(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)
	ask := func(operation string) accessRequest {
		req, err := manager.createAccessRequest(ctx, "local", "agent", createAccessRequestInput{ItemID: item.ID, Operation: operation})
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	req := ask("reveal")
	if req.AlwaysAllowed {
		t.Fatal("always offered for disclosure")
	}
	if _, err := manager.decideJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "always"); !errors.Is(err, errAccessDenied) {
		t.Fatalf("sensitive approval %v", err)
	}
	req = ask("inject")
	if _, err := manager.setItemWho(ctx, "local", "personal", "owner", item.ID, itemWhoOnlyMe); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.decideJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "job"); !errors.Is(err, errAccessDenied) {
		t.Fatalf("stale sharing %v", err)
	}
}

// [REQ:SEC-JOB-002]
func TestJobGrowthRetiresPriorApproval(t *testing.T) {
	for _, mode := range []string{"memory", "sqlite"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			manager := newPasswordManager(nil)
			if mode == "sqlite" {
				manager = sqliteJobManager(t)
			}
			a, b := seedAskingItem(t, manager), seedAskingItem(t, manager)
			first, err := manager.createAccessRequest(ctx, "local", "worker", createAccessRequestInput{ItemID: a.ID, Operation: "use"})
			if err != nil {
				t.Fatal(err)
			}
			approved, err := manager.decideJob(ctx, "local", "owner", first.ID, first.RequestDigest, "approved", "", "job")
			if err != nil {
				t.Fatal(err)
			}
			change := createAccessRequestInput{ReplacesID: first.ID, IdempotencyKey: "revision", Places: []accessRequestPlace{{ItemID: a.ID, Operation: "use"}, {ItemID: b.ID, Operation: "inject"}}}
			if _, err := manager.createAccessRequest(ctx, "local", "other", change); !errors.Is(err, errDecisionConflict) {
				t.Fatalf("other worker superseded job: %v", err)
			}
			next, err := manager.createAccessRequest(ctx, "local", "worker", change)
			if err != nil {
				t.Fatal(err)
			}
			retry, err := manager.createAccessRequest(ctx, "local", "worker", change)
			if err != nil || retry.ID != next.ID || retry.ReplacesID != first.ID {
				t.Fatalf("retry %+v %v", retry, err)
			}
			if grant, err := manager.getGrant(ctx, "local", approved.GrantID); err != nil || grant.Status != "revoked" {
				t.Fatalf("old grant %+v %v", grant, err)
			}
			if _, err := manager.decideJob(ctx, "local", "owner", next.ID, first.RequestDigest, "approved", "", "job"); !errors.Is(err, errItemConflict) {
				t.Fatalf("old proof accepted %v", err)
			}
			list, err := manager.listAccessRequests(ctx, "local")
			if err != nil || len(list) != 2 {
				t.Fatalf("wrong job history %+v %v", list, err)
			}
			if prior, err := manager.getAccessRequest(ctx, "local", first.ID); err != nil || prior.Status != "superseded" {
				t.Fatalf("original job %+v %v", prior, err)
			}
		})
	}
}

// [REQ:SEC-JOB-002]
func TestJobApprovalRechecksPersistedPlacesAndDeadline(t *testing.T) {
	manager := sqliteJobManager(t)
	ctx := context.Background()
	a, b := seedAskingItem(t, manager), seedAskingItem(t, manager)
	for _, change := range []string{
		`DELETE FROM pm_access_request_items WHERE request_id=$1 AND position=1`,
		`UPDATE pm_access_requests SET expires_at='2099-01-01 00:00:00' WHERE id=$1`,
	} {
		req, err := manager.createAccessRequest(ctx, "local", "worker", createAccessRequestInput{Places: []accessRequestPlace{{ItemID: a.ID, Operation: "inject"}, {ItemID: b.ID, Operation: "use"}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.db.ExecContext(ctx, change, req.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.decideJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "job"); !errors.Is(err, errItemConflict) {
			t.Fatalf("altered job was not refused: %v", err)
		}
	}
}
