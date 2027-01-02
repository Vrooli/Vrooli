package activity

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"compute-manager/internal/plain"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

var at = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// outbox takes notices as Notification Hub does: a key it knows is the same
// notice again, and is refused when anything else changed.
type outbox struct {
	sent []Notice
	err  error
	// loses takes the notice, and its answer never arrives.
	loses bool
	now   func() time.Time
}

func (o *outbox) Send(_ context.Context, n Notice) error {
	if o.err != nil {
		return o.err
	}
	if o.now != nil && (!o.now().Before(n.Expires) || n.Expires.Sub(o.now()) > 25*time.Hour) {
		return errors.New("expired, or lasts too long")
	}
	if i := slices.IndexFunc(o.sent, func(was Notice) bool { return was.Key == n.Key }); i < 0 {
		o.sent = append(o.sent, n)
	} else if was := o.sent[i]; !was.Expires.Equal(n.Expires) || was.Title != n.Title || was.Body != n.Body {
		return errors.New("the key already identifies different terms")
	}
	if o.loses {
		return errors.New("the answer was lost")
	}
	return nil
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
	s.Now = func() time.Time { return at.Add(2 * time.Hour) }
	open.open = was
	require.NoError(t, n.Check(ctx))
	assert.Len(t, out.sent, 2)
}

// clocked is a notifier with one source, a Hub and a clock to move.
func clocked(t *testing.T) (n *Notifier, open *facts, out *outbox, now *time.Time) {
	t.Helper()
	s := newStore(t)
	now = new(at)
	s.Now = func() time.Time { return *now }
	open, out = &facts{}, &outbox{now: s.Now}
	require.NoError(t, s.SaveSettings(context.Background(), Settings{NeedsYou: true, Recipient: "alice"}))
	return &Notifier{Store: s, Sources: []Source{open.source()}, Sender: out}, open, out, now
}

func TestANoticeWhoseAnswerWasLostIsTheSameNoticeAgain(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	n, open, out, now := clocked(t)
	risk := Entry{Kind: FilesAtRisk, SubjectID: "rental:1", Which: "failing", Detail: "The line broke."}
	open.open, out.loses = []Entry{risk}, true
	require.Error(t, n.Check(t.Context()))
	// It is told in other words by now, and the app has started again.
	risk.Detail = "Something went wrong."
	open.open, *now, out.loses = []Entry{risk}, now.Add(5*time.Minute), false
	again := &Notifier{Store: n.Store, Sources: n.Sources, Sender: out}
	require.NoError(t, again.Check(t.Context()))
	assert.Len(t, out.sent, 1)
	settings, err := n.Store.Settings(t.Context())
	require.NoError(t, err)
	assert.Empty(t, settings.Problem)
}

func TestTroubleThatComesAndGoesIsToldOnceUntilItWasGoneForAnHour(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	for name, trouble := range map[string]func(time.Time) Entry{
		"a refused key":     func(time.Time) Entry { return Entry{Kind: KeyRefused, SubjectID: "hetzner"} },
		"a failing copy":    func(time.Time) Entry { return Entry{Kind: FilesAtRisk, SubjectID: "rental:1", Which: "failing"} },
		"a silent computer": func(now time.Time) Entry { return Entry{Kind: NotAnswering, SubjectID: "rental:1", At: now} },
		"a month over limit": func(time.Time) Entry {
			return Entry{Kind: OverLimit, At: at, Limit: &sharedv1.Money{Currency: "EUR", Micros: 50}, Due: &sharedv1.Money{Currency: "EUR", Micros: 60}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			n, open, out, now := clocked(t)
			for minute := range 180 {
				*now = at.Add(time.Duration(minute) * time.Minute)
				open.open = nil
				if minute%2 == 0 {
					open.open = []Entry{trouble(*now)}
				}
				require.NoError(t, n.Check(t.Context()))
			}
			require.Len(t, out.sent, 1, "on and off every minute for three hours")

			open.open = nil
			*now = now.Add(time.Hour)
			require.NoError(t, n.Check(t.Context()))
			open.open = []Entry{trouble(*now)}
			require.NoError(t, n.Check(t.Context()))
			assert.Len(t, out.sent, 2, "it was gone for an hour and came back")
			rows, err := n.Store.sent(t.Context())
			require.NoError(t, err)
			assert.Len(t, rows, 1, "nothing is left of the first time")
		})
	}
}

func TestANoticeNobodyTookForADayIsReplaced(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	trouble := []Entry{{Kind: KeyRefused, SubjectID: "hetzner"}}
	for name, c := range map[string]struct {
		taken bool
		open  []Entry
		told  int
	}{
		"still there":             {false, trouble, 1},
		"over by then":            {false, nil, 0},
		"taken, and still there":  {true, trouble, 1},
		"taken, and over by then": {true, nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			n, open, out, now := clocked(t)
			open.open = trouble
			if !c.taken {
				out.err = errors.New("connection refused")
			}
			require.Equal(t, c.taken, n.Check(t.Context()) == nil)
			// The computer was off, or nothing answered.
			*now, out.err, open.open = now.Add(30*time.Hour), nil, c.open
			for range 3 {
				require.NoError(t, n.Check(t.Context()))
				*now = now.Add(time.Minute)
			}
			assert.Len(t, out.sent, c.told)
			*now = now.Add(2 * time.Hour)
			require.NoError(t, n.Check(t.Context()))
			require.NoError(t, n.Check(t.Context()))
			assert.Len(t, out.sent, c.told)
			rows, err := n.Store.sent(t.Context())
			require.NoError(t, err)
			assert.Len(t, rows, len(c.open), "nothing is left of a notice that is no longer waited for")
		})
	}
}

// The Hub was away for a day, and the trouble went and came back around the
// time the first notice expired.
func TestTroubleBackAsItsNoticeExpiresIsToldOnce(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	n, open, out, now := clocked(t)
	trouble := []Entry{{Kind: KeyRefused, SubjectID: "hetzner"}}
	open.open, out.err = trouble, errors.New("connection refused")
	require.Error(t, n.Check(t.Context()))
	*now, open.open = at.Add(recentEnd-time.Minute), nil
	require.NoError(t, n.Check(t.Context()))
	open.open, out.err = trouble, nil
	for minute := range 120 {
		*now = at.Add(recentEnd + time.Duration(minute)*time.Minute)
		require.NoError(t, n.Check(t.Context()))
	}
	assert.Len(t, out.sent, 1)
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
	check(2, 40, 67, 4, "over it again at once")
	check(2, 90, 67, 4, "under the limit")
	s.Now = func() time.Time { return at.Add(2 * time.Hour) }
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
