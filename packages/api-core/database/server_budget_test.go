package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

// fakeServer is a Postgres that counts who is connected and refuses too many.
type fakeServer struct {
	mu                 sync.Mutex
	limit              int
	takes              time.Duration
	now, most, refused int
}

func (s *fakeServer) Open(string) (driver.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now >= s.limit {
		s.refused++
		return nil, errors.New("sorry, too many clients already")
	}
	s.now++
	s.most = max(s.most, s.now)
	return &fakeConn{server: s}, nil
}

type fakeConn struct{ server *fakeServer }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }
func (c *fakeConn) Close() error {
	c.server.mu.Lock()
	defer c.server.mu.Unlock()
	c.server.now--
	return nil
}

func (c *fakeConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &oneNumber{value: int64(c.server.limit)}, nil
}

type oneNumber struct {
	value int64
	done  bool
}

func (*oneNumber) Columns() []string { return []string{"n"} }
func (*oneNumber) Close() error      { return nil }
func (r *oneNumber) Next(row []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done, row[0] = true, r.value
	return nil
}

func (c *fakeConn) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(c.server.takes):
		return driver.RowsAffected(0), nil
	}
}

func (s *fakeServer) Connect(context.Context) (driver.Conn, error) { return s.Open("") }
func (s *fakeServer) Driver() driver.Driver                        { return s }

// program is one app: its own budget on the shared folder, as in a process of
// its own, and its own pool of 25.
func program(t *testing.T, server *fakeServer, folder string) (*sql.DB, *poolShare) {
	t.Helper()
	budget := newServerBudget("test", folder)
	budget.limit, budget.wait = server.limit, 100*time.Millisecond
	share, err := budget.newShare(t.Context(), 25, 5)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(server)
	t.Cleanup(func() { _ = db.Close() })
	share.resize(db)
	return db, share
}

func burst(t *testing.T, db *sql.DB, requests int) *sync.WaitGroup {
	var work sync.WaitGroup
	for range requests {
		work.Go(func() {
			if _, err := db.ExecContext(t.Context(), "work"); err != nil {
				t.Error(err)
			}
		})
	}
	return &work
}

func TestManyAppsTogetherStayUnderTheServersLimit(t *testing.T) {
	server, folder := &fakeServer{limit: 30, takes: 5 * time.Millisecond}, t.TempDir()
	var all sync.WaitGroup
	for range 6 { // six pools of 25 want 150 connections
		db, share := program(t, server, folder)
		share.budget.limit = assumedServerLimit // it asks the server when it starts
		share.govern(t.Context(), db)
		all.Go(func() {
			for range 8 {
				burst(t, db, 40).Wait()
				time.Sleep(50 * time.Millisecond) // the idle connections stay open
			}
		})
	}
	all.Wait()
	if server.refused != 0 || server.most > 27 {
		t.Fatalf("the server saw %d at once and refused %d; the apps may share 27 of its 30", server.most, server.refused)
	}
}

func TestAPoolGrowsWhenRequestsWaitAndShrinksWhenTheyStop(t *testing.T) {
	server := &fakeServer{limit: 100, takes: time.Second}
	db, share := program(t, server, t.TempDir())
	if share.set != firstConnections {
		t.Fatalf("a new pool may have %d connections, want %d", share.set, firstConnections)
	}
	work := burst(t, db, 40) // and no request comes after these
	for deadline := time.Now().Add(800 * time.Millisecond); share.set < 25 || db.Stats().InUse < 25; {
		if time.Now().After(deadline) {
			work.Wait()
			t.Fatalf("it stays at %d connections, %d in use, while requests wait", share.set, db.Stats().InUse)
		}
		time.Sleep(20 * time.Millisecond)
		share.look(db)
	}
	work.Wait()
	for range 4 * quietLooks {
		share.look(db)
	}
	if share.set != firstConnections || len(share.places) != firstConnections || server.now > firstConnections {
		t.Fatalf("after it was quiet it may have %d, holds %d places and %d connections", share.set, len(share.places), server.now)
	}
}

func TestABusyAppLeavesRoomForAnotherOne(t *testing.T) {
	server, folder := &fakeServer{limit: 20, takes: 300 * time.Millisecond}, t.TempDir()
	busy, share := program(t, server, folder) // 18 are shared, 14 of them open to all
	work := burst(t, busy, 60)
	for range 6 {
		time.Sleep(20 * time.Millisecond)
		share.look(busy)
	}
	if share.set != 14 {
		t.Fatalf("the busy app may have %d connections, want the 14 that are open to all", share.set)
	}
	if share.budget.warnedAt.IsZero() {
		t.Error("nobody was warned that the server is getting full")
	}
	other, _ := program(t, server, folder)
	if _, err := other.ExecContext(t.Context(), "work"); err != nil {
		t.Fatalf("another app was shut out: %v", err)
	}
	work.Wait() // nothing failed: requests waited in their own pool
}

func TestAFullServerSaysSoAndAPoolThatClosesMakesRoom(t *testing.T) {
	server, folder := &fakeServer{limit: 3}, t.TempDir() // two places
	first, share := program(t, server, folder)
	share.govern(t.Context(), first)
	budget := newServerBudget("test", folder)
	budget.limit, budget.wait = 3, 50*time.Millisecond
	if _, err := budget.newShare(t.Context(), 25, 5); !errors.Is(err, ErrServerFull) {
		t.Fatalf("a full server = %v, want ErrServerFull", err)
	}
	_ = first.Close()
	budget.wait = 5 * time.Second
	if _, err := budget.newShare(t.Context(), 25, 5); err != nil {
		t.Fatalf("after the first pool closed: %v", err)
	}
}

func TestASizeTheAppSetsItselfIsWhatItWantsAtMost(t *testing.T) {
	db, share := program(t, &fakeServer{limit: 100}, t.TempDir())
	db.SetMaxOpenConns(4)
	share.look(db)
	if share.most != 4 || db.Stats().MaxOpenConnections != firstConnections {
		t.Fatalf("at most %d, now %d", share.most, db.Stats().MaxOpenConnections)
	}
	db.SetMaxOpenConns(0) // no limit
	share.look(db)
	if db.Stats().MaxOpenConnections != firstConnections {
		t.Fatal("a pool without a limit takes no part in sharing")
	}
}

func TestTheServerSaysHowManyItAllows(t *testing.T) {
	db, share := program(t, &fakeServer{limit: 200}, t.TempDir())
	share.budget.limit = assumedServerLimit
	share.budget.askServer(t.Context(), db)
	if all, open := share.budget.sizes(); all != 180 || open != 144 {
		t.Fatalf("shared = %d, open to all = %d", all, open)
	}
}

func TestOneServerIsOneBudgetHoweverItIsWritten(t *testing.T) {
	for dsn, want := range map[string]string{
		"postgres://me:secret@localhost:5433/notes?sslmode=disable":  "localhost:5433",
		"postgresql://me@127.0.0.1/notes":                            "localhost:5432",
		"postgres://me@[::1]:5433/notes":                             "localhost:5433",
		"host=localhost port=5433 user=me dbname=notes password='x'": "localhost:5433",
		"host=db.example.org user=me":                                "db.example.org:5432",
		"user=me dbname=notes":                                       "",
		"postgres://%zz":                                             "",
	} {
		if got := serverAddress(dsn); got != want {
			t.Errorf("serverAddress(%s) = %q, want %q", dsn, got, want)
		}
	}
}
