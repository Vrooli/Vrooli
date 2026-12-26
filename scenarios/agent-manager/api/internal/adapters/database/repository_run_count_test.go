package database

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
)

// Count describes the same population as List, with paging ignored.
func TestRunCountMatchesListFiltersIgnoringPaging(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	repos := NewRepositories(db, logrus.New())
	tasks := map[string]*domain.Task{}
	for _, scope := range []string{"scenarios/agent-manager", "scenarios/other"} {
		task := &domain.Task{ID: uuid.New(), Title: scope, ScopePath: scope, Status: domain.TaskStatusQueued}
		if err := repos.Tasks.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
		tasks[scope] = task
	}
	for i, seed := range []struct {
		scope  string
		status domain.RunStatus
		tag    string
	}{
		{"scenarios/agent-manager", domain.RunStatusRunning, "eco-1"},
		{"scenarios/agent-manager", domain.RunStatusRunning, "eco-2"},
		{"scenarios/other", domain.RunStatusRunning, "other-1"},
		{"scenarios/agent-manager", domain.RunStatusComplete, "eco-3"},
	} {
		run := &domain.Run{ID: uuid.New(), TaskID: tasks[seed.scope].ID, Tag: seed.tag + "-" + string(rune('a'+i)), Status: seed.status, Phase: domain.RunPhaseExecuting, ApprovalState: domain.ApprovalStateNone}
		if err := repos.Runs.Create(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	running := domain.RunStatusRunning
	for _, tc := range []struct {
		name   string
		filter repository.RunListFilter
		want   int
	}{
		{"all", repository.RunListFilter{}, 4},
		{"status ignores paging", repository.RunListFilter{Status: &running, ListFilter: repository.ListFilter{Limit: 1, Offset: 1}}, 3},
		{"tag prefix", repository.RunListFilter{TagPrefix: "eco-"}, 3},
		{"scope prefix joins tasks", repository.RunListFilter{Status: &running, ScopePrefix: "scenarios/agent-manager"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repos.Runs.Count(ctx, tc.filter)
			if err != nil || got != tc.want {
				t.Fatalf("count=%d err=%v want %d", got, err, tc.want)
			}
			paged, err := repos.Runs.List(ctx, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			unpaged := tc.filter
			unpaged.ListFilter = repository.ListFilter{}
			listed, err := repos.Runs.List(ctx, unpaged)
			if err != nil || len(listed) != got {
				t.Fatalf("list=%d err=%v, count=%d must describe the same population", len(listed), err, got)
			}
			listedWithTotal, snapshotTotal, err := repos.Runs.ListWithTotal(ctx, tc.filter)
			if err != nil || len(listedWithTotal) != len(paged) || snapshotTotal != got {
				t.Fatalf("snapshot list=%d total=%d err=%v; want list=%d total=%d",
					len(listedWithTotal), snapshotTotal, err, len(paged), got)
			}
		})
	}

	// The snapshot operation must still report the filtered total when paging
	// beyond the final row, where the returned page itself is empty.
	page, total, err := repos.Runs.ListWithTotal(ctx, repository.RunListFilter{
		Status: &running, ListFilter: repository.ListFilter{Limit: 1, Offset: 20},
	})
	if err != nil || len(page) != 0 || total != 3 {
		t.Fatalf("empty snapshot page=%d total=%d err=%v, want page=0 total=3", len(page), total, err)
	}

	if _, err := repos.Runs.Count(ctx, repository.RunListFilter{RunnerPIDs: []int{1}}); err == nil {
		t.Fatal("invalid runner PID filter must be refused by Count like List")
	}
}

func TestRunListPageAndTotalShareOneSQLiteSnapshot(t *testing.T) {
	ctx := context.Background()
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)",
		filepath.Join(t.TempDir(), "snapshot.sqlite"))
	primarySQL, err := sqlx.Connect("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	primarySQL.SetMaxOpenConns(4)
	primary := &DB{DB: primarySQL, log: logrus.New()}
	t.Cleanup(func() { _ = primarySQL.Close() })
	if err := primary.initSchema(); err != nil {
		t.Fatal(err)
	}
	if _, err := primarySQL.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	writerSQL, err := sqlx.Connect("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	writerSQL.SetMaxOpenConns(2)
	writer := &DB{DB: writerSQL, log: logrus.New()}
	t.Cleanup(func() { _ = writerSQL.Close() })

	repos := NewRepositories(primary, logrus.New())
	task := &domain.Task{ID: uuid.New(), Title: "snapshot", ScopePath: "scenarios/snapshot", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Tag: "snapshot-run", Status: domain.RunStatusRunning,
		Phase: domain.RunPhaseExecuting, ApprovalState: domain.ApprovalStateNone}
	if err := repos.Runs.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	status := domain.RunStatusRunning
	filter := repository.RunListFilter{Status: &status}
	listQuery, listArgs, err := runListQuery(filter)
	if err != nil {
		t.Fatal(err)
	}
	countQuery, countArgs, err := runCountQuery(filter)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := primary.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	listed, err := readRunListPage(ctx, tx, primary.mapper, listQuery, listArgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("snapshot page has %d rows, want 1", len(listed))
	}
	if _, err := writer.ExecContext(ctx, "UPDATE runs SET status = ? WHERE id = ?", string(domain.RunStatusComplete), run.ID); err != nil {
		t.Fatal(err)
	}
	total, err := readRunListTotal(ctx, tx, countQuery, countArgs)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("transaction total=%d after concurrent status update, want its original snapshot total 1", total)
	}
	current, err := repos.Runs.Count(ctx, filter)
	if err != nil || current != 0 {
		t.Fatalf("current total=%d err=%v after status update, want 0", current, err)
	}
}
