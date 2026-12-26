package activity

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"compute-manager/internal/plain"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

var at = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

type outbox struct {
	sent []Notice
	err  error
}

func (o *outbox) Send(_ context.Context, n Notice) error {
	if o.err == nil {
		o.sent = append(o.sent, n)
	}
	return o.err
}

type facts struct {
	open []Entry
	err  error
}

func (f *facts) source() Source {
	return Source{Name: "facts", Open: func(context.Context) ([]Entry, []Problem, error) { return f.open, nil, f.err }}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	return &Store{DB: db, Now: func() time.Time { return at }}
}

func TestTheRecordIsNewestFirstPagedAndRecordsAnEventOnce(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	for i, id := range []string{"a", "b", "c"} {
		require.NoError(t, s.Record(ctx, Entry{ID: id, Kind: "rented", At: at.Add(time.Duration(i) * time.Minute)}))
	}
	require.NoError(t, s.Record(ctx, Entry{ID: "a", Kind: "rented", At: at.Add(time.Hour)}))
	first, err := s.Happened(ctx, 2, "")
	require.NoError(t, err)
	require.Len(t, first, 2)
	assert.Equal(t, []string{"c", "b"}, []string{first[0].ID, first[1].ID})
	rest, err := s.Happened(ctx, 2, "b")
	require.NoError(t, err)
	require.Len(t, rest, 1)
	assert.Equal(t, "a", rest[0].ID)
}

func TestEachFactIsToldOnceAndAgainOnlyIfItComesBack(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	s, ctx := newStore(t), context.Background()
	open := &facts{open: []Entry{{Kind: StillCharging, SubjectID: "rental:1", SubjectName: "Render box", At: at}}}
	out := &outbox{}
	n := &Notifier{Store: s, Sources: []Source{open.source()}, Sender: out}

	require.NoError(t, n.Check(ctx))
	assert.Empty(t, out.sent, "nobody is set to receive notices")

	require.NoError(t, s.SaveSettings(ctx, Settings{NeedsYou: true, RentalEnded: true, Recipient: "alice"}))
	require.NoError(t, n.Check(ctx))
	require.NoError(t, n.Check(ctx))
	require.Len(t, out.sent, 1)
	assert.Equal(t, "Render box is still charging", out.sent[0].Title)

	// A source that cannot be read forgets nothing.
	open.err = errors.New("down")
	require.NoError(t, n.Check(ctx))
	open.err = nil
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 1)

	was := open.open
	open.open = nil
	require.NoError(t, n.Check(ctx))
	open.open = was
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 2)
}

func TestARiskWhoseTimeAndWordsMoveIsToldOncePerKind(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	s, ctx := newStore(t), context.Background()
	risk := Entry{Kind: FilesAtRisk, SubjectID: "rental:1", SubjectName: "Voice model", Which: "failing", At: at, Detail: "The line broke."}
	open := &facts{open: []Entry{risk}}
	out := &outbox{}
	n := &Notifier{Store: s, Sources: []Source{open.source()}, Sender: out}
	require.NoError(t, s.SaveSettings(ctx, Settings{NeedsYou: true, Recipient: "alice"}))
	require.NoError(t, n.Check(ctx))

	risk.At, risk.Detail = at.Add(time.Hour), "Something went wrong."
	open.open = []Entry{risk}
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 1)

	risk.Which = "cannot"
	open.open = []Entry{risk}
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 2)
}

func TestAMonthOverTheLimitIsToldOnceAndAgainOnlyForMore(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	s, ctx := newStore(t), context.Background()
	open := &facts{}
	out := &outbox{}
	n := &Notifier{Store: s, Sources: []Source{open.source()}, Sender: out}
	require.NoError(t, s.SaveSettings(ctx, Settings{NeedsYou: true, Recipient: "alice"}))
	money := func(amount int64) *sharedv1.Money {
		return &sharedv1.Money{Currency: "EUR", Micros: amount * 1_000_000}
	}
	check := func(month time.Month, limit, due int64, told int, why string) {
		t.Helper()
		open.open = nil
		if due > limit {
			open.open = []Entry{{Kind: OverLimit, At: time.Date(2030, month, 1, 0, 0, 0, 0, time.UTC), Limit: money(limit), Due: money(due)}}
		}
		require.NoError(t, n.Check(ctx))
		require.Len(t, out.sent, told, why)
	}
	check(1, 50, 60, 1, "over the limit")
	check(1, 50, 60, 1, "the next look")
	check(1, 50, 65, 1, "a little more, as an exchange rate moves it")
	check(1, 50, 67, 2, "clearly more")
	check(1, 55, 67, 2, "the person raised the limit, and it is still over")
	check(1, 40, 67, 3, "the person lowered the limit")
	check(2, 40, 67, 4, "a new month")
	check(2, 90, 67, 4, "under the limit")
	check(2, 40, 67, 5, "over it again")
}

func TestEndedRentalsAndSavingsFollowTheirOwnChoices(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	open := &facts{open: []Entry{{Kind: Saving, SubjectID: "s1"}}}
	out := &outbox{}
	n := &Notifier{Store: s, Sources: []Source{open.source()}, Sender: out}
	require.NoError(t, s.Record(ctx, Entry{Kind: Ended, SubjectName: "Old box", At: at.Add(-time.Hour)}))
	require.NoError(t, s.Record(ctx, Entry{Kind: Ended, SubjectName: "Last week", At: at.Add(-7 * 24 * time.Hour)}))

	require.NoError(t, s.SaveSettings(ctx, Settings{NeedsYou: true, Recipient: "alice"}))
	require.NoError(t, n.Check(ctx))
	assert.Empty(t, out.sent)

	require.NoError(t, s.SaveSettings(ctx, Settings{RentalEnded: true, Recipient: "alice"}))
	require.NoError(t, n.Check(ctx))
	require.Len(t, out.sent, 1)
	assert.Equal(t, "Old box has ended", out.sent[0].Title)
}

func TestARefusedNoticeIsSaidAndTriedAgain(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	s, ctx := newStore(t), context.Background()
	out := &outbox{err: plain.New("the recipient is another one")}
	n := &Notifier{Store: s, Sources: []Source{(&facts{open: []Entry{{Kind: OverLimit}}}).source()}, Sender: out}
	require.NoError(t, s.SaveSettings(ctx, Settings{NeedsYou: true, Recipient: "alice"}))
	require.Error(t, n.Check(ctx))
	settings, err := s.Settings(ctx)
	require.NoError(t, err)
	assert.Contains(t, settings.Problem, "the recipient is another one")

	out.err = errors.New("dial tcp 127.0.0.1:15700: connection refused")
	require.Error(t, n.Check(ctx))
	settings, err = s.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Notification Hub did not accept the last notice: it is not answering", settings.Problem)

	out.err = nil
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 1)
	settings, err = s.Settings(ctx)
	require.NoError(t, err)
	assert.Empty(t, settings.Problem)
}
