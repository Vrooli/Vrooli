package main

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

// [REQ:SEC-FINISH-001]
func TestFinishedJobClosesItsOwnAccessAndRecordsWorkerReport(t *testing.T) {
	for _, duration := range []string{"job", "always"} {
		t.Run(duration, func(t *testing.T) {
			manager := sqliteJobManager(t)
			ctx := t.Context()
			item := seedAskingItem(t, manager)
			job, err := manager.createAccessRequest(ctx, "local", "worker", createAccessRequestInput{ItemID: item.ID, Operation: "use"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = manager.finishJob(ctx, "local", "worker", job.ID, ""); !errors.Is(err, errDecisionConflict) {
				t.Fatal("finished without approval")
			}
			job, err = manager.decideJob(ctx, "local", "owner", job.ID, job.RequestDigest, "approved", "", duration)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = manager.finishJob(ctx, "local", "other", job.ID, ""); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("wrong principal reported completion")
			}
			if _, err = manager.db.ExecContext(ctx, `CREATE TRIGGER fail_report BEFORE INSERT ON pm_audit_events WHEN NEW.action='job.finished' BEGIN SELECT RAISE(ABORT,'receipt failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err = manager.finishJob(ctx, "local", "worker", job.ID, ""); err == nil {
				t.Fatal("finished without receipt")
			}
			if stored, err := manager.getAccessRequest(ctx, "local", job.ID); err != nil || stored.Status != "approved" {
				t.Fatal("failed finish changed decision")
			}
			if _, err = manager.db.ExecContext(ctx, "DROP TRIGGER fail_report"); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				result, err := manager.finishJob(ctx, "local", "worker", job.ID, "checked the report")
				if err != nil || result.Status != "finished" {
					t.Fatalf("finish %s: %v", result.Status, err)
				}
			}
			manager = newPasswordManager(manager.db)
			grant, err := manager.getGrant(ctx, "local", job.GrantID)
			if err != nil || (grant.Status == "active") != (duration == "always") {
				t.Fatalf("grant status %s: %v", grant.Status, err)
			}
			agents := []planetRecord{{PrincipalID: "worker"}}
			if err = manager.addPlanetActivity(ctx, "local", agents); err != nil || agents[0].FinishedJobs != 1 {
				t.Fatalf("finish count %v: %v", agents, err)
			}
			events, err := manager.listAudit(ctx, "local")
			if err != nil {
				t.Fatal(err)
			}
			matches := 0
			for _, event := range events {
				if event.Action == "job.finished" && event.Outcome == "reported" && event.IntegrityStatus == "verified" && event.Detail == "checked the report" {
					matches++
				}
			}
			if matches != 1 {
				t.Fatal("wanted exactly one verified worker report")
			}
		})
	}
}

// [REQ:SEC-LIVE-001]
func TestLiveAccessDistinguishesWorkersFromHandles(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := t.Context()
	grant, _ := seedEveryoneOut(t, manager)
	manager.browsers["expired"] = browserSession{Workspace: "local", Status: "active", Actor: "other", Expires: time.Now().Add(-time.Second)}
	manager.brokers["spent"] = brokerSession{Workspace: "local", Actor: "spent", OneUse: true, UseCount: 1, Status: "active", Expires: time.Now().Add(time.Hour)}
	summary, err := manager.summarizeAccess(ctx, "local")
	if err != nil || summary.InsideAgents != 1 || summary.OpenSessions != 3 {
		t.Fatalf("counts %#v: %v", summary, err)
	}
	agents := []planetRecord{{PrincipalID: "agent-echo"}}
	if err := manager.addPlanetActivity(ctx, "local", agents); err != nil || len(agents[0].InsideItemIDs) != 1 || agents[0].InsideItemIDs[0] != grant.ItemID {
		t.Fatalf("live doors %#v: %v", agents, err)
	}
	if _, err := manager.exitEveryone(ctx, "local"); err != nil {
		t.Fatal(err)
	}
	summary, err = manager.summarizeAccess(ctx, "local")
	if err != nil || summary.InsideAgents != 0 || summary.OpenSessions != 0 {
		t.Fatal("still inside after everyone out")
	}
}

func TestLiveSessionCountsExcludeOwnersAndRevokedHandles(t *testing.T) {
	p := newPasswordManager(nil)
	expires := time.Now().Add(time.Hour)
	for _, g := range []grantRecord{
		{ID: "owner", WorkspaceID: "local", PrincipalType: "user", Status: "active", ExpiresAt: expires},
		{ID: "worker", WorkspaceID: "local", PrincipalType: "agent", Status: "revoked", ExpiresAt: expires},
	} {
		p.grants[g.ID] = g
		p.browsers[g.ID] = browserSession{GrantID: g.ID, Actor: g.ID, Workspace: "local", Status: "active", Expires: expires}
	}
	summary, err := p.summarizeAccess(t.Context(), "local")
	if err != nil || summary.InsideAgents != 0 || summary.OpenSessions != 1 {
		t.Fatalf("unexpected live counts %#v %v", summary, err)
	}
}
