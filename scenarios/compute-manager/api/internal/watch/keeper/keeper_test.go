package keeper

import (
	"context"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/provider/rentable"
)

var start = time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)

// world is a pretend provider with its own clock, and a watcher's computer
// whose clock can be set apart from it.
type world struct {
	t        *testing.T
	cloud    *pretend.Cloud
	url, dir string
	key      string
	mu       sync.Mutex
	at       time.Time
	skew     time.Duration
	keeper   *Keeper
	// The pretend providers this computer has, and those the list names.
	pretend, says []string
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, dir: t.TempDir(), at: start, key: pretend.WatchKey, pretend: []string{"digitalocean"}, says: []string{"digitalocean"}}
	var err error
	w.cloud, err = pretend.New("digitalocean", w.true)
	require.NoError(t, err)
	api := w.cloud.Handler()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Date", w.true().UTC().Format(http.TimeFormat))
		api.ServeHTTP(rw, r)
	}))
	t.Cleanup(server.Close)
	w.url = server.URL + pretend.BasePath("digitalocean")
	w.boot()
	return w
}

func (w *world) true() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.at
}
func (w *world) local() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.at.Add(w.skew)
}
func (w *world) pass(d time.Duration) { w.mu.Lock(); w.at = w.at.Add(d); w.mu.Unlock() }

// boot starts the watcher from what is on disk, as after a power cut.
func (w *world) boot() {
	dates := &DateReader{}
	adapter := &digitalocean.Provider{BaseURL: w.url, HTTPClient: &http.Client{Transport: dates}, Now: w.local, Token: func(context.Context) (string, error) {
		if w.key == "" {
			return "", ErrNoKey
		}
		return w.key, nil
	}}
	var err error
	w.keeper, err = New(Options{Dir: w.dir, Pretend: w.pretend, Now: w.local, Settle: 50 * time.Millisecond, Log: log.New(io.Discard, "", 0),
		Sources: []Source{{Provider: adapter, Name: "DigitalOcean", Dates: dates}}})
	require.NoError(w.t, err)
}

// rent makes a server, a disk and an address the way the rental engine does.
func (w *world) rent(id string, end time.Time) *watchv1.WatchEntry {
	renter := &digitalocean.Provider{BaseURL: w.url, Now: w.true, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }}
	made, err := renter.Create(context.Background(), provider.Spec{Region: "nyc3", Size: "s-1vcpu-1gb", Image: "ubuntu-24-04-x64", IPv4: true,
		Tags: map[string]string{provider.MarkIntent: id, "vrooli-tenant": "owner", "vrooli-request": "request-" + id}})
	require.NoError(w.t, err)
	mark, err := renter.Mark(context.Background(), made.ID)
	require.NoError(w.t, err)
	return &watchv1.WatchEntry{RentalId: id, ProviderId: "digitalocean", Mark: mark, EndAt: timestamppb.New(end), Resources: []*watchv1.Resource{
		{Kind: "server", Id: made.ID},
	}}
}

func (w *world) send(version int64, entries ...*watchv1.WatchEntry) *watchv1.WatchReport {
	return w.exchange(&watchv1.WatchList{SenderId: "home", Version: version, Entries: entries, SentAt: timestamppb.New(w.true())})
}

func (w *world) exchange(list *watchv1.WatchList) *watchv1.WatchReport {
	w.t.Helper()
	list.RehearsalProviderIds = w.says
	report, err := w.keeper.Exchange(context.Background(), list)
	require.NoError(w.t, err)
	return report
}

func (w *world) check() { w.keeper.Check(context.Background()) }

func (w *world) result(version int64, entries ...*watchv1.WatchEntry) *watchv1.WatchResult {
	w.t.Helper()
	report := w.send(version, entries...)
	require.Len(w.t, report.GetResults(), 1)
	return report.GetResults()[0]
}

func TestARentalEndsAMinuteAfterItsTimeAndNotBefore(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	require.EqualValues(t, 1, w.send(1, entry).GetConfirmedVersion())
	w.check()

	w.pass(time.Hour + 59*time.Second)
	w.check()
	require.Len(t, w.cloud.Machines(), 1, "the computer that rented it still has its minute")

	w.pass(time.Second)
	w.check()
	require.Empty(t, w.cloud.Machines())
	got := w.result(1, entry)
	require.Equal(t, Gone, got.GetOutcome())
	require.NotNil(t, got.GetResources()[0].GetConfirmedGoneAt())
}

func TestARestartKeepsTheListAndTheResults(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(4, entry)
	w.check()
	w.boot()
	w.pass(2 * time.Hour)
	w.check()
	require.Empty(t, w.cloud.Machines())
	w.boot()
	require.Equal(t, Gone, w.result(4, entry).GetOutcome())
}

func TestDisksAndAddressesGoByTheirIDAfterTheServer(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	server := entry.GetResources()[0].GetId()
	disk := w.cloud.PlantDisk(pretend.Disk{Name: "ours", Region: "nyc3", On: server, GB: 10})
	someoneElses := w.cloud.PlantDisk(pretend.Disk{Name: "theirs", Region: "nyc3", GB: 10})
	require.NotEmpty(t, someoneElses)
	entry.Resources = append(entry.Resources, &watchv1.Resource{Kind: string(provider.ResourceDisk), Id: disk})
	w.send(1, entry)
	w.pass(2 * time.Hour)
	w.check()
	require.Equal(t, Gone, w.result(1, entry).GetOutcome())
	require.Empty(t, w.cloud.Machines())
	left := w.cloud.Disks()
	require.Len(t, left, 1, "only what the list names is ended")
	require.Equal(t, "theirs", left[0].Name)
}

func TestAServerWithoutOurMarkIsNeverEnded(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	ours := w.rent("r1", start.Add(time.Hour))
	stranger := w.cloud.Plant(pretend.Machine{Name: "someone's website", Region: "nyc3", Size: "s-1vcpu-1gb"})
	disk := w.cloud.PlantDisk(pretend.Disk{Name: "theirs", Region: "nyc3", GB: 10})
	require.NotEmpty(t, disk)
	ours.Resources[0].Id = stranger
	w.send(1, ours)
	w.pass(2 * time.Hour)
	w.check()
	got := w.result(1, ours)
	require.Equal(t, RefusedUnmarked, got.GetOutcome())
	require.Len(t, w.cloud.Machines(), 2)
	require.Len(t, w.cloud.Writes(), 1, "only the rental itself was ever written")
}

func TestAMarkFromAnotherRentalIsNotOurs(t *testing.T) {
	w := newWorld(t)
	one, two := w.rent("r1", start.Add(time.Hour)), w.rent("r2", start.Add(9*time.Hour))
	one.Resources = two.GetResources()
	w.send(1, one)
	w.pass(2 * time.Hour)
	w.check()
	require.Equal(t, RefusedUnmarked, w.result(1, one).GetOutcome())
	require.Len(t, w.cloud.Machines(), 2)
}

func TestOnlyTheFirstSenderIsServed(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(1, entry)
	answer := w.exchange(&watchv1.WatchList{SenderId: "stranger", Version: 99, SentAt: timestamppb.New(start)})
	require.Equal(t, OtherSender, answer.GetRefused())
	require.Zero(t, answer.GetConfirmedVersion())
	require.Empty(t, answer.GetKeys())
	require.EqualValues(t, 1, w.send(1, entry).GetConfirmedVersion())
}

func TestAnEmptyListBeforeAnythingWasRentedIsKept(t *testing.T) {
	w := newWorld(t)
	require.Empty(t, w.send(0).GetRefused())
	w.boot()
	answer := w.exchange(&watchv1.WatchList{SenderId: "stranger", Version: 5})
	require.Equal(t, OtherSender, answer.GetRefused())
	require.EqualValues(t, 1, w.send(1, w.rent("r1", start.Add(time.Hour))).GetConfirmedVersion())
}

func TestAnOlderListChangesNothing(t *testing.T) {
	w := newWorld(t)
	early, late := w.rent("r1", start.Add(time.Hour)), w.rent("r2", start.Add(time.Hour))
	late.EndAt = timestamppb.New(start.Add(5 * time.Hour))
	w.send(7, late)
	require.EqualValues(t, 7, w.send(6, early).GetConfirmedVersion())
	require.Equal(t, Conflict, w.send(7, early).GetRefused())
	w.pass(2 * time.Hour)
	w.check()
	require.Len(t, w.cloud.Machines(), 2)
}

func TestAListWithoutAnEndIsRefusedWhole(t *testing.T) {
	w := newWorld(t)
	good := w.rent("r1", start.Add(time.Hour))
	w.send(1, good)
	bad := w.rent("r2", start.Add(time.Hour))
	bad.EndAt = nil
	answer := w.send(2, good, bad)
	require.Equal(t, Invalid, answer.GetRefused())
	require.EqualValues(t, 1, answer.GetConfirmedVersion())
}

func TestALaterEndCountsOnceConfirmed(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(1, entry)
	entry.EndAt = timestamppb.New(start.Add(3 * time.Hour))
	require.EqualValues(t, 2, w.send(2, entry).GetConfirmedVersion())
	w.pass(2 * time.Hour)
	w.check()
	require.Len(t, w.cloud.Machines(), 1)
	w.pass(2 * time.Hour)
	w.check()
	require.Empty(t, w.cloud.Machines())
}

func TestTheEndCannotMoveWhileItIsHappening(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	other := w.rent("r2", start.Add(9*time.Hour))
	w.send(1, entry)
	w.keeper.ending = "r1"
	later := &watchv1.WatchEntry{RentalId: "r1", ProviderId: entry.GetProviderId(), Mark: entry.GetMark(), Resources: entry.GetResources(), EndAt: timestamppb.New(start.Add(5 * time.Hour))}
	answer := w.send(2, later)
	require.Equal(t, Ending, answer.GetRefused())
	require.EqualValues(t, 1, answer.GetConfirmedVersion())
	require.EqualValues(t, 2, w.send(2, entry, other).GetConfirmedVersion(), "other rentals can still change")
}

func TestTroubleIsReportedAndNeverReadAsGone(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(*world)
		want   string
	}{
		"key refused":           {func(w *world) { w.cloud.SetKey(pretend.WatchKey, pretend.Key{}) }, KeyRefused},
		"no key stored":         {func(w *world) { w.key = "" }, KeyRefused},
		"provider silent":       {func(w *world) { w.cloud.AddFault(pretend.Fault{Status: 503}) }, Unreachable},
		"delete not allowed":    {func(w *world) { w.cloud.SetKey(pretend.WatchKey, pretend.Key{Look: true, Account: "account-1"}) }, KeyRefused},
		"delete breaks halfway": {func(w *world) { w.cloud.AddFault(pretend.Fault{Method: "DELETE", Status: 500}) }, Unreachable},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			entry := w.rent("r1", start.Add(time.Hour))
			w.send(1, entry)
			w.check()
			c.break_(w)
			w.pass(2 * time.Hour)
			w.check()
			w.check()
			got := w.result(1, entry)
			require.Equal(t, c.want, got.GetOutcome(), got.GetReason())
			require.EqualValues(t, 2, got.GetTries())
			require.Nil(t, got.GetResources()[0].GetConfirmedGoneAt())
			require.Len(t, w.cloud.Machines(), 1)

			w.cloud.ClearFaults()
			w.key = pretend.WatchKey
			w.cloud.SetKey(pretend.WatchKey, pretend.Key{Look: true, Delete: true, Account: "account-1"})
			w.check()
			require.Empty(t, w.cloud.Machines(), "it tries again until it works")
			require.NotEqual(t, got.GetId(), w.result(1, entry).GetId(), "news has an ID of its own")
		})
	}
}

func TestAKeyForAnotherAccountNeverMeansGone(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	entry.Account = "account-1"
	w.cloud.SetKey(pretend.WatchKey, pretend.Key{Look: true, Delete: true, Account: "account-2"})
	w.send(1, entry)
	w.pass(2 * time.Hour)
	w.check()
	require.Equal(t, KeyRefused, w.result(1, entry).GetOutcome())

	// With no account named, only a server this key has seen can be gone.
	never := newWorld(t)
	entry = never.rent("r1", start.Add(time.Hour))
	entry.Resources[0].Id = "424242"
	never.send(1, entry)
	never.check()
	never.pass(2 * time.Hour)
	never.check()
	require.Equal(t, KeyRefused, never.result(1, entry).GetOutcome())
}

func TestAlreadyGoneCountsOnceTheProviderSaysSo(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(1, entry)
	w.check()
	renter := &digitalocean.Provider{BaseURL: w.url, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }}
	require.NoError(t, renter.Destroy(context.Background(), entry.GetResources()[0].GetId()))
	writes := len(w.cloud.Writes())
	w.pass(2 * time.Hour)
	w.check()
	require.Equal(t, Gone, w.result(1, entry).GetOutcome())
	require.Len(t, w.cloud.Writes(), writes, "nothing is deleted twice")
}

func TestAFastClockEndsNothingEarlyAndASlowOneNothingLate(t *testing.T) {
	for name, skew := range map[string]time.Duration{"fast": 5 * time.Hour, "slow": -5 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.skew = skew
			entry := w.rent("r1", start.Add(time.Hour))
			w.send(1, entry)
			w.check()
			require.Len(t, w.cloud.Machines(), 1)
			report := w.send(1, entry)
			require.NotNil(t, report.ClockAheadSeconds)
			require.InDelta(t, skew.Seconds(), float64(report.GetClockAheadSeconds()), 2)
			w.pass(time.Hour + time.Minute)
			w.check()
			require.Empty(t, w.cloud.Machines())
		})
	}
}

func TestResultsStayUntilTheSenderHasThem(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(1, entry)
	w.pass(2 * time.Hour)
	w.check()
	got := w.result(1, entry)
	require.Equal(t, got.GetId(), w.result(1, entry).GetId())
	// The rental leaves the list before the result was taken: still kept.
	require.Equal(t, got.GetId(), w.result(2).GetId())
	taken := &watchv1.WatchList{SenderId: "home", Version: 2, SentAt: timestamppb.New(w.true()), TakenResultIds: []string{got.GetId()}}
	require.Empty(t, w.exchange(taken).GetResults())
	w.boot()
	require.Empty(t, w.send(2).GetResults())
}

func TestADamagedCopyFallsBackToTheConfirmedList(t *testing.T) {
	for _, damaged := range copies {
		for how, damage := range map[string]func([]byte) []byte{
			"cut short": func(raw []byte) []byte { return raw[:len(raw)/2] },
			"empty":     func([]byte) []byte { return nil },
			"one byte":  func(raw []byte) []byte { raw[len(raw)-20] ^= 1; return raw },
		} {
			t.Run(damaged+" "+how, func(t *testing.T) {
				w := newWorld(t)
				entry := w.rent("r1", start.Add(time.Hour))
				w.send(3, entry)
				path := filepath.Join(w.dir, damaged)
				raw, err := os.ReadFile(path)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(path, damage(raw), 0o600))
				w.boot()
				require.EqualValues(t, 3, w.send(1).GetConfirmedVersion())
				w.pass(2 * time.Hour)
				w.check()
				require.Empty(t, w.cloud.Machines())
			})
		}
	}
}

func TestAQuietlyChangedEndIsNotBelieved(t *testing.T) {
	for _, damaged := range copies {
		w := newWorld(t)
		entry := w.rent("r1", start.Add(time.Hour))
		w.send(3, entry)
		path := filepath.Join(w.dir, damaged)
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		changed := strings.Replace(string(raw), "2026-12-24T21", "2025-12-24T21", 1)
		require.NotEqual(t, string(raw), changed)
		require.NoError(t, os.WriteFile(path, []byte(changed), 0o600))
		w.boot()
		w.check()
		require.Len(t, w.cloud.Machines(), 1, damaged)
	}
}

func TestAListThatCannotBeSavedIsNotConfirmed(t *testing.T) {
	w := newWorld(t)
	entry := w.rent("r1", start.Add(time.Hour))
	w.send(1, entry)
	require.NoError(t, os.RemoveAll(w.dir))
	_, err := w.keeper.Exchange(context.Background(), &watchv1.WatchList{SenderId: "home", Version: 2, SentAt: timestamppb.New(start), RehearsalProviderIds: w.says})
	require.Error(t, err)
	require.EqualValues(t, 1, w.keeper.report().GetConfirmedVersion())
}

// everywhere answers for the real provider and the pretend one, and remembers
// who was called. Nothing leaves this computer.
type everywhere struct {
	w     *world
	mu    sync.Mutex
	hosts map[string]bool
}

func (e *everywhere) RoundTrip(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	e.hosts[r.URL.Hostname()] = true
	e.mu.Unlock()
	answer := httptest.NewRecorder()
	e.w.cloud.Handler().ServeHTTP(answer, r)
	answer.Header().Set("Date", e.w.true().UTC().Format(http.TimeFormat))
	return answer.Result(), nil
}

func (e *everywhere) called() []string { return slices.Sorted(maps.Keys(e.hosts)) }

// settle starts the watcher the way the program does, with or without a
// pretend address and with the key that belongs to it.
func (w *world) settle(pretending bool) *everywhere {
	seen := &everywhere{w: w, hosts: map[string]bool{}}
	parts := rentable.Parts{Now: w.local, HTTPClient: &http.Client{Transport: seen}, Token: func(context.Context) (string, error) { return "dop_v1_real", nil }}
	w.pretend = nil
	if pretending {
		w.pretend = []string{"digitalocean"}
		parts.BaseURL = "http://127.0.0.1" + pretend.BasePath("digitalocean")
		parts.Token = func(context.Context) (string, error) { return pretend.WatchKey, nil }
	}
	w.cloud.SetKey("dop_v1_real", pretend.Key{Look: true, Delete: true, Account: "account-1"})
	row, _ := rentable.Get("digitalocean")
	var err error
	w.keeper, err = New(Options{Dir: w.dir, Pretend: w.pretend, Now: w.local, Settle: 50 * time.Millisecond, Log: log.New(io.Discard, "", 0),
		Sources: []Source{{Provider: row.New(parts), Name: row.Name}}})
	require.NoError(w.t, err)
	return seen
}

func TestARehearsalAndTheRealThingNeverMix(t *testing.T) {
	const real, stand = "api.digitalocean.com", "127.0.0.1"
	for name, c := range map[string]struct {
		pretending bool
		says       []string
		refused    string
		calls      []string
	}{
		"real list, real watcher":           {false, nil, "", []string{real}},
		"rehearsal, pretend addresses":      {true, []string{"digitalocean"}, "", []string{stand}},
		"rehearsal, no pretend addresses":   {false, []string{"digitalocean"}, NotRehearsing, nil},
		"real list, pretend addresses":      {true, nil, RehearsalOnly, nil},
		"rehearsal of another provider too": {true, []string{"digitalocean", "hetzner"}, NotRehearsing, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.says = c.says
			entry := w.rent("r1", start.Add(time.Minute))
			seen := w.settle(c.pretending)
			require.Equal(t, c.refused, w.send(1, entry).GetRefused())
			w.check()
			w.pass(5 * time.Minute)
			w.check()
			require.Equal(t, c.calls, seen.called())
			require.Len(t, w.cloud.Machines(), map[bool]int{true: 0, false: 1}[c.refused == ""])
		})
	}
	t.Run("one provider in a rehearsal is real", func(t *testing.T) {
		w := newWorld(t)
		entry := w.rent("r1", start.Add(time.Minute))
		other := w.rent("r2", start.Add(time.Minute))
		other.ProviderId = "hetzner"
		seen := w.settle(true)
		require.Equal(t, NotRehearsing, w.send(1, entry, other).GetRefused())
		w.check()
		require.Empty(t, seen.called())
	})
}

// The file with the pretend addresses can go, or appear, while a list is held.
func TestAHeldListIsNotActedOnInTheOtherWorld(t *testing.T) {
	for name, first := range map[string]bool{"the addresses went": true, "addresses appeared": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.says = nil
			if first {
				w.says = []string{"digitalocean"}
			}
			entry := w.rent("r1", start.Add(time.Minute))
			w.settle(first)
			require.Empty(t, w.send(1, entry).GetRefused())
			seen := w.settle(!first)
			w.pass(5 * time.Minute)
			w.check()
			require.Empty(t, seen.called())
			require.Len(t, w.cloud.Machines(), 1)
			require.NotEmpty(t, w.send(1, entry).GetRefused())
		})
	}
}
