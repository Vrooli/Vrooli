package portfolioread

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestStorePersistsSnapshotAndPreservesAcceptedWorkAcrossRefreshes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "portfolio-read.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","targetDate":"2026-12-10","uncertainty":"unknown"}]}`
	store := NewStore(db)
	if _, changes, err := store.Reconcile(ctx, []byte(first), now); err != nil || len(changes) != 1 || changes[0].Kind != "added" {
		t.Fatalf("initial reconcile changes=%+v err=%v", changes, err)
	}
	if err := store.SetAccepted(ctx, "step:O10:M3", true); err != nil {
		t.Fatal(err)
	}
	// Closing and reopening this disposable on-disk workspace exercises recovery
	// within one process; the child-process test below covers actual process exits.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewStore(db)
	current, err := restarted.Current(ctx)
	if err != nil || len(current.Items) != 1 || !current.Items[0].Accepted || current.Producer != "portfolio" || current.Version != Version || current.FreshUntil.IsZero() || current.DateSemantics != "date-only" {
		t.Fatalf("reloaded snapshot=%+v err=%v", current, err)
	}
	changed := strings.Replace(first, `"revision":"r1"`, `"revision":"r2"`, 1)
	changed = strings.Replace(changed, `11:00:00Z`, `11:30:00Z`, 1)
	changed = strings.Replace(changed, `"revision":"m1"`, `"revision":"m2"`, 1)
	changed = strings.Replace(changed, `2026-12-10`, `2026-12-12`, 1)
	updated, changes, err := restarted.Reconcile(ctx, []byte(changed), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" || !updated.Items[0].Accepted {
		t.Fatalf("changed accepted item=%+v changes=%+v err=%v", updated, changes, err)
	}
	// The delta remains visible on a repeated read until Planner records a new
	// accepted source fact after the owner resolves the scheduling change.
	_, changes, err = restarted.Reconcile(ctx, []byte(changed), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "unchanged" || changes[0].ScheduleImpact != "review_required" {
		t.Fatalf("unresolved review disappeared on repeat: changes=%+v err=%v", changes, err)
	}
	current, err = restarted.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changes = CurrentChanges(current)
	if len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" || changes[0].Before.TargetDate != "2026-12-10" || changes[0].After.TargetDate != "2026-12-12" {
		t.Fatalf("persisted comparison unavailable after restart: %+v", changes)
	}
	if err := restarted.SetAccepted(ctx, "step:O10:M3", true); err != nil {
		t.Fatal(err)
	}
	_, changes, err = restarted.Reconcile(ctx, []byte(changed), now)
	if err != nil || len(changes) != 1 || changes[0].ScheduleImpact != "none" {
		t.Fatalf("resolved review remained open: changes=%+v err=%v", changes, err)
	}
	if _, _, err := restarted.Reconcile(ctx, []byte(first), now); err == nil {
		t.Fatal("out-of-order observation accepted")
	}
	partial := strings.Replace(changed, `"completeness":"complete"`, `"completeness":"partial"`, 1)
	if _, _, err := restarted.Reconcile(ctx, []byte(partial), now); err == nil {
		t.Fatal("partial projection accepted")
	}
	stale := strings.Replace(changed, `2026-12-08T11:00:00Z`, `2026-12-07T11:30:00Z`, 1)
	if _, _, err := restarted.Reconcile(ctx, []byte(stale), now); err == nil {
		t.Fatal("stale projection accepted")
	}
	afterReject, err := restarted.Current(ctx)
	if err != nil || afterReject.Revision != "r2" || afterReject.Items[0].Item.TargetDate != "2026-12-12" || !afterReject.Items[0].Accepted {
		t.Fatalf("invalid refresh changed stored state: %+v err=%v", afterReject, err)
	}
}

func TestStoreSurvivesChildProcessRestartWithAcceptedReview(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "portfolio-read-process-restart.db")

	for _, phase := range []string{"seed", "revise", "verify"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPortfolioStoreProcessRestartHelper$")
		cmd.Env = append(os.Environ(),
			"PP9_PORTFOLIO_RESTART_HELPER=1",
			"PP9_PORTFOLIO_RESTART_PHASE="+phase,
			"PP9_PORTFOLIO_RESTART_DB="+dbPath,
		)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("helper process phase %q failed: %v\n%s", phase, err, output)
		}
	}
}

func TestStoreSurvivesForcedChildProcessKillWithAcceptedSchedule(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "portfolio-read-forced-kill.db")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPortfolioStoreProcessRestartHelper$")
	cmd.Env = append(os.Environ(),
		"PP9_PORTFOLIO_CRASH_HELPER=1",
		"PP9_PORTFOLIO_RESTART_DB="+dbPath,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || ready != "commit-confirmed\n" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("child did not confirm committed snapshot before termination: ready=%q err=%v stderr=%s", ready, err, stderr.String())
	}
	if err := cmd.Process.Kill(); err != nil {
		_ = cmd.Wait()
		t.Fatalf("force-stop child after commit: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child unexpectedly exited cleanly instead of being force-stopped")
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewStore(db)
	current, err := store.Current(context.Background())
	if err != nil || current.Revision != "restart-r1" || len(current.Items) != 1 || !current.Items[0].Accepted {
		t.Fatalf("committed accepted schedule did not survive forced process loss: snapshot=%+v err=%v", current, err)
	}

	corrected := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"restart-r2","observedAt":"2026-12-10T11:30:00Z","freshUntil":"2026-12-11T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"restart-m2","title":"Synthetic milestone","status":"active","targetDate":"2026-12-14","uncertainty":"unknown"}]}`
	updated, changes, err := store.Reconcile(context.Background(), []byte(corrected), time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" || !updated.Items[0].Accepted {
		t.Fatalf("corrected source revision after recovery did not preserve accepted schedule for review: snapshot=%+v changes=%+v err=%v", updated, changes, err)
	}
}

// TestPortfolioStoreProcessRestartHelper is invoked only by
// TestStoreSurvivesChildProcessRestartWithAcceptedReview. Each phase runs in a
// separate Go test process, so the on-disk SQLite state crosses real process
// exits rather than only Store or database connection replacement.
func TestPortfolioStoreProcessRestartHelper(t *testing.T) {
	crashHelper := os.Getenv("PP9_PORTFOLIO_CRASH_HELPER") == "1"
	if !crashHelper && os.Getenv("PP9_PORTFOLIO_RESTART_HELPER") != "1" {
		return
	}
	dbPath := os.Getenv("PP9_PORTFOLIO_RESTART_DB")
	if dbPath == "" {
		t.Fatal("helper database path is required")
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"restart-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-11T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"restart-m1","title":"Synthetic milestone","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"}]}`
	corrected := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"restart-r2","observedAt":"2026-12-10T11:30:00Z","freshUntil":"2026-12-11T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"restart-m2","title":"Synthetic milestone","status":"active","targetDate":"2026-12-14","uncertainty":"unknown"}]}`
	store := NewStore(db)
	if crashHelper {
		if _, err := db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		if _, changes, err := store.Reconcile(ctx, []byte(first), now); err != nil || len(changes) != 1 || changes[0].Kind != "added" {
			t.Fatalf("crash helper seed reconcile changes=%+v err=%v", changes, err)
		}
		if err := store.SetAccepted(ctx, "step:O10:M3", true); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stdout.WriteString("commit-confirmed\n"); err != nil {
			t.Fatal(err)
		}
		select {}
	}

	switch os.Getenv("PP9_PORTFOLIO_RESTART_PHASE") {
	case "seed":
		if _, err := db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		if _, changes, err := store.Reconcile(ctx, []byte(first), now); err != nil || len(changes) != 1 || changes[0].Kind != "added" {
			t.Fatalf("seed reconcile changes=%+v err=%v", changes, err)
		}
		if err := store.SetAccepted(ctx, "step:O10:M3", true); err != nil {
			t.Fatal(err)
		}
	case "revise":
		current, err := store.Current(ctx)
		if err != nil || current.Revision != "restart-r1" || len(current.Items) != 1 || !current.Items[0].Accepted {
			t.Fatalf("accepted last-good state did not survive first process exit: snapshot=%+v err=%v", current, err)
		}
		updated, changes, err := store.Reconcile(ctx, []byte(corrected), now)
		if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" || updated.Revision != "restart-r2" || !updated.Items[0].Accepted {
			t.Fatalf("corrected revision did not preserve accepted state pending review: snapshot=%+v changes=%+v err=%v", updated, changes, err)
		}
	case "verify":
		current, err := store.Current(ctx)
		if err != nil || current.Revision != "restart-r2" || len(current.Items) != 1 || !current.Items[0].Accepted || current.Items[0].Item.TargetDate != "2026-12-14" {
			t.Fatalf("corrected last-good state did not survive second process exit: snapshot=%+v err=%v", current, err)
		}
		changes := CurrentChanges(current)
		if len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" || changes[0].Before.TargetDate != "2026-12-12" || changes[0].After.TargetDate != "2026-12-14" {
			t.Fatalf("accepted review did not survive second process exit: changes=%+v", changes)
		}
		// Replaying the same source revision after restart must keep the review
		// pending without changing the accepted baseline or duplicating a delta.
		replayed, replayChanges, err := store.Reconcile(ctx, []byte(corrected), now.Add(time.Minute))
		if err != nil || replayed.Revision != current.Revision || len(replayChanges) != 1 ||
			replayChanges[0].Kind != "unchanged" || !replayChanges[0].Accepted || replayChanges[0].ScheduleImpact != "review_required" {
			t.Fatalf("same-revision replay changed accepted review: snapshot=%+v changes=%+v err=%v", replayed, replayChanges, err)
		}
		replayedReview := CurrentChanges(replayed)
		if len(replayedReview) != 1 || replayedReview[0].ScheduleImpact != "review_required" ||
			replayedReview[0].Before.TargetDate != "2026-12-12" || replayedReview[0].After.TargetDate != "2026-12-14" {
			t.Fatalf("same-revision replay cleared or altered persisted review: changes=%+v", replayedReview)
		}
	default:
		t.Fatalf("unknown helper phase %q", os.Getenv("PP9_PORTFOLIO_RESTART_PHASE"))
	}
}

func TestStoreCannotAcceptWithdrawnOrOmittedPortfolioFacts(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-read-unacceptable-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := NewStore(db)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	active := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","uncertainty":"unknown"}]}`
	if _, _, err := store.Reconcile(ctx, []byte(active), now); err != nil {
		t.Fatal(err)
	}
	withdrawn := strings.Replace(active, `"revision":"r1"`, `"revision":"r2"`, 1)
	withdrawn = strings.Replace(withdrawn, `"revision":"m1","title":"Milestone","status":"active","uncertainty":"unknown"`, `"revision":"m2","change":"withdrawn"`, 1)
	withdrawn = strings.Replace(withdrawn, `11:00:00Z`, `11:30:00Z`, 1)
	withdrawn = strings.Replace(withdrawn, `08T11:00:00Z`, `08T11:30:00Z`, 1)
	if _, _, err := store.Reconcile(ctx, []byte(withdrawn), now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAccepted(ctx, "step:O10:M3", true); !errors.Is(err, ErrCannotAccept) {
		t.Fatalf("withdrawn fact acceptance error=%v", err)
	}
	empty := strings.Replace(withdrawn, `"revision":"r2"`, `"revision":"r3"`, 1)
	empty = strings.Replace(empty, `"items":[{"ref":"step:O10:M3","revision":"m2","change":"withdrawn"}]`, `"items":[]`, 1)
	empty = strings.Replace(empty, `11:30:00Z`, `12:00:00Z`, 1)
	empty = strings.Replace(empty, `08T11:30:00Z`, `08T12:00:00Z`, 1)
	if _, _, err := store.Reconcile(ctx, []byte(empty), now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAccepted(ctx, "step:O10:M3", true); !errors.Is(err, ErrCannotAccept) {
		t.Fatalf("omitted fact acceptance error=%v", err)
	}
}
