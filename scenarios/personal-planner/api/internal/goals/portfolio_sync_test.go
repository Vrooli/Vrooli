package goals

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func portfolioSyncDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:goals-portfolio-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(plannerSchema(t)); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPortfolioSyncProjectsLinesAndMilestonesIdempotently(t *testing.T) {
	db := portfolioSyncDB(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := []PortfolioLine{{
		Ref: "O3", Title: "Books and classroom licenses",
		Milestones: []PortfolioMilestone{
			{Ref: "O3:M1", Title: "First sale", DueDate: "2026-12-19"},
			{Ref: "O3:M2", Title: "Bundle ready", DueDate: "2027-01-09"},
		},
	}, {
		Ref: "O7", Title: "No dated step yet", // skipped: no milestones
	}}
	if err := SyncPortfolio(ctx, tx, "owner-a", 100, lines); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var goalTitle, method string
	var revision int64
	if err := db.QueryRow(`SELECT g.title,g.progress_method,g.revision FROM goals g JOIN goal_owners o ON o.goal_id=g.id WHERE g.id='portfolio:O3' AND o.owner_subject='owner-a'`).Scan(&goalTitle, &method, &revision); err != nil {
		t.Fatal(err)
	}
	if goalTitle != "Books and classroom licenses" || method != ProgressMilestones || revision != 1 {
		t.Fatalf("goal=(%q,%q,%d)", goalTitle, method, revision)
	}
	var skipped int
	if err := db.QueryRow(`SELECT count(*) FROM goals WHERE id='portfolio:O7'`).Scan(&skipped); err != nil || skipped != 0 {
		t.Fatalf("a line with no milestones must not become a goal (err=%v count=%d)", err, skipped)
	}

	// A repeated, unchanged pass must not churn revisions.
	tx, _ = db.BeginTx(ctx, nil)
	if err := SyncPortfolio(ctx, tx, "owner-a", 200, lines); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT revision FROM goals WHERE id='portfolio:O3'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if revision != 1 {
		t.Fatalf("unchanged projection bumped the goal revision to %d", revision)
	}

	// A completed milestone is never reopened; an open one follows Portfolio.
	tx, _ = db.BeginTx(ctx, nil)
	if _, err := tx.Exec(`UPDATE milestones SET status='complete' WHERE id='portfolio:O3:M1'`); err != nil {
		t.Fatal(err)
	}
	moved := []PortfolioLine{{
		Ref: "O3", Title: "Books and classroom licenses",
		Milestones: []PortfolioMilestone{
			{Ref: "O3:M1", Title: "First sale", DueDate: "2026-12-25"},
			{Ref: "O3:M2", Title: "Bundle and licenses ready", DueDate: "2027-01-16"},
		},
	}}
	if err := SyncPortfolio(ctx, tx, "owner-a", 300, moved); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var status, due string
	if err := db.QueryRow(`SELECT status,due_date FROM milestones WHERE id='portfolio:O3:M1'`).Scan(&status, &due); err != nil {
		t.Fatal(err)
	}
	if status != MilestoneDone || due != "2026-12-19" {
		t.Fatalf("completed milestone changed: status=%q due=%q", status, due)
	}
	var m2title, m2due string
	if err := db.QueryRow(`SELECT title,due_date FROM milestones WHERE id='portfolio:O3:M2'`).Scan(&m2title, &m2due); err != nil {
		t.Fatal(err)
	}
	if m2title != "Bundle and licenses ready" || m2due != "2027-01-16" {
		t.Fatalf("open milestone did not follow Portfolio: title=%q due=%q", m2title, m2due)
	}
}

func TestPortfolioSyncRequiresAnOwner(t *testing.T) {
	db := portfolioSyncDB(t)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := SyncPortfolio(context.Background(), tx, "  ", time.Now().Unix(),
		[]PortfolioLine{{Ref: "O1", Title: "Line", Milestones: []PortfolioMilestone{{Ref: "O1:M1"}}}}); err == nil {
		t.Fatal("expected an unverified principal to be refused")
	}
}
