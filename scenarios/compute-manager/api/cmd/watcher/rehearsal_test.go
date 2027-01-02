package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"

	"compute-manager/internal/enroll"
	"compute-manager/internal/limit"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/hetzner"
	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/rental"
	"compute-manager/internal/store"
	"compute-manager/internal/watch"
	"compute-manager/internal/watch/keeper"
)

// The rehearsal runs three programs that share nothing but the network: a
// pretend provider, the computer that rents, and the real watcher. This test
// binary plays the renting computer when controllerEnv is set, with the real
// rental engine, provider adapters and controller side of the watch.
const controllerEnv = "WATCHER_REHEARSAL_CONTROLLER"

// With watcherEnv set, this binary is the watcher program itself. Only the way
// into its store differs: it opens the file named here with a passphrase. The
// usual way also keeps the opened key in the person's login session, and would
// replace the one that belongs to their real store.
const watcherEnv = "WATCHER_REHEARSAL_STORE"

const passphrase = "rehearsal"

func TestMain(m *testing.M) {
	if file := os.Getenv(watcherEnv); file != "" {
		openStore = func() (*credentialauthority.Authority, error) {
			return credentialauthority.OpenEncryptedFile(file, passphrase)
		}
		main()
		return
	}
	if raw := os.Getenv(controllerEnv); raw != "" {
		var setup controllerSetup
		if err := json.Unmarshal([]byte(raw), &setup); err != nil {
			log.Fatal(err)
		}
		if err := controller(setup); err != nil {
			log.Fatal(err)
		}
		return
	}
	os.Exit(m.Run())
}

type controllerSetup struct {
	Database, Socket, Control string
	Providers                 map[string]string
}

// ask is one line to the controller, and answer one line back.
type ask struct {
	Choose bool
	// Rent this offer for a while, or end this rental after a while from now.
	Rent, End string
	For       time.Duration
}
type answer struct {
	Error   string
	Rental  string
	Watch   string
	Reason  string
	Sure    int64
	Sent    int64
	Rentals map[string]record
	Results map[string]string
}
type record struct {
	State, Server string
	EndsAt        time.Time
	// Each part, and who confirmed that it is gone.
	Parts map[string]string
	Cost  string
	Ended int
}

func controller(setup controllerSetup) error {
	ctx := context.Background()
	db, err := sql.Open("sqlite", setup.Database+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return err
	}
	for _, schema := range []string{store.Schema(), limit.Schema(), rental.Schema(), watch.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			return err
		}
	}
	registry := provider.NewRegistry()
	for _, row := range rentable.All() {
		if base := setup.Providers[row.ID]; base != "" {
			rents := row.New(rentable.Parts{BaseURL: base, Token: func(context.Context) (string, error) { return pretend.FullKey, nil }})
			if h, ok := rents.(*hetzner.Provider); ok {
				rents = withDisk{h, stage{control: setup.Control}}
			}
			if err := registry.Register(rents); err != nil {
				return err
			}
		}
	}
	engine := &rental.Engine{DB: db, Providers: registry, Limit: &limit.Gate{DB: db, Rates: mine{}}, Accounts: mine{}, Effects: mine{}, Bridge: mine{}}
	if err := engine.Limit.SetLimit(ctx, limit.Money("USD", 1_000_000_000), "me"); err != nil {
		return err
	}
	watcher := watch.New(watch.Options{DB: db, Rentals: watch.From(engine), Reach: cable{setup.Socket},
		Programs:  cable{},
		Key:       func(_ context.Context, field string) (string, error) { return keysAtHome[field], nil },
		Connected: func(context.Context) ([]string, error) { return []string{"digitalocean", "hetzner"}, nil },
		Places:    func(context.Context) (map[string]watch.Place, error) { return nil, nil },
		Pretend:   setup.Providers,
	})
	engine.Watch = watcher
	go func() {
		for {
			watcher.CatchUp(ctx)
			if err := errors.Join(engine.Tick(ctx), watcher.Step(ctx)); err != nil {
				log.Printf("controller: %v", err)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}()
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		var q ask
		if err := json.Unmarshal(lines.Bytes(), &q); err != nil {
			return err
		}
		a, err := reply(ctx, db, engine, watcher, q)
		if err != nil {
			a.Error = err.Error()
		}
		if err := json.NewEncoder(os.Stdout).Encode(a); err != nil {
			return err
		}
	}
	return lines.Err()
}

var me = rental.Actor{Owner: "me", Everything: true}

func reply(ctx context.Context, db *sql.DB, engine *rental.Engine, watcher *watch.Service, q ask) (answer, error) {
	a := answer{Rentals: map[string]record{}, Results: map[string]string{}}
	if q.Choose {
		if _, err := watcher.Choose(ctx, watch.ComputerID("attic")); err != nil {
			return a, err
		}
	}
	change := &rentalv1.Change{}
	switch {
	case q.Rent != "":
		change.Action = &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: q.Rent, Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(q.For)}}}
	case q.End != "":
		change.ComputerId = rental.ComputerID(q.End)
		change.Action = &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(time.Now().Add(q.For))}}
	}
	if change.Action != nil {
		review, err := engine.Review(ctx, me, change)
		if err != nil {
			return a, err
		}
		op, err := engine.Apply(ctx, me, review.GetDigest(), uuid.NewString())
		if err != nil {
			return a, fmt.Errorf("%w: %s", err, review.GetGateReason())
		}
		a.Rental = op.RentalID
	}
	state, err := watcher.Watcher(ctx)
	if err != nil {
		return a, err
	}
	a.Watch, a.Reason, a.Sure, a.Sent = state.GetState().String(), state.GetReason(), state.GetConfirmedVersion(), state.GetSentVersion()
	rows, err := db.QueryContext(ctx, `SELECT id FROM rentals`)
	if err != nil {
		return a, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return a, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return a, err
	}
	for _, id := range ids {
		r, err := engine.Rental(ctx, me, id)
		if err != nil {
			return a, err
		}
		one := record{State: string(r.State), Server: r.ServerID, EndsAt: r.EndsAt, Parts: map[string]string{}}
		for _, part := range r.Resources {
			by := part.ConfirmedBy
			if part.GoneAt.IsZero() {
				by = ""
			}
			one.Parts[string(part.Kind)] = by
		}
		kept, err := engine.Limit.Of(ctx, db, id)
		if err != nil {
			return a, err
		}
		one.Cost = fmt.Sprintf("%+v", kept)
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM watch_results WHERE rental_id=? AND taken_at<>'' AND json_extract(result_json,'$.outcome')=?`, id, keeper.Gone).Scan(&one.Ended); err != nil {
			return a, err
		}
		a.Rentals[id] = one
	}
	found, err := db.QueryContext(ctx, `SELECT rental_id,json_extract(result_json,'$.outcome') FROM watch_results ORDER BY rowid`)
	if err != nil {
		return a, err
	}
	defer found.Close()
	for found.Next() {
		var id, outcome string
		if err := found.Scan(&id, &outcome); err != nil {
			return a, err
		}
		a.Results[id] = outcome
	}
	return a, found.Err()
}

var keysAtHome = map[string]string{"digitalocean-watch-token": pretend.WatchKey, "hetzner-watch-token": pretend.FullKey}

// mine answers for the parts of the renting computer this rehearsal is not about.
type mine struct{}

func (mine) Account(_ context.Context, id string) (rental.Account, error) {
	return rental.Account{Name: id, Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_OWN_ACCOUNT}, nil
}
func (mine) Convert(_ context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
	return limit.Money(currency, m.GetMicros()), nil
}
func (mine) AllowsMutation(string) bool                { return true }
func (mine) FirstBoot(context.Context) (string, error) { return "#!/bin/sh\n", nil }
func (mine) OnboardingKey(context.Context) (string, error) {
	return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBRIDGEFIRSTBOOTKEY", nil
}
func (mine) Delivery(context.Context, string, string) (rental.Delivery, error) {
	return rental.Delivery{}, nil
}
func (mine) RegisterRental(_ context.Context, host string, _ int, _ time.Time) (string, error) {
	return "machine-" + host, nil
}
func (mine) FindOnboarding(_ context.Context, host, machine string) (rental.Onboarding, bool, error) {
	return rental.Onboarding{OperationID: "join-" + host, Host: host, MachineID: machine, State: "ONBOARDING_STATE_SUCCEEDED"}, true, nil
}
func (mine) StartOnboarding(_ context.Context, computer enroll.Computer) (string, error) {
	return "join-" + computer.Host, nil
}
func (mine) Leave(context.Context, string) error { return nil }
func (mine) JoinsRented(context.Context) bool    { return true }
func (mine) GetOnboarding(_ context.Context, id string) (rental.Onboarding, error) {
	host := strings.TrimPrefix(id, "join-")
	return rental.Onboarding{OperationID: id, Host: host, MachineID: "machine-" + host, State: "ONBOARDING_STATE_SUCCEEDED"}, nil
}

// withDisk is a provider that makes a disk with every server and leaves it
// behind, so all three kinds of thing have to be ended.
type withDisk struct {
	*hetzner.Provider
	stage stage
}

func (p withDisk) ResourcesOf(ctx context.Context, server string) ([]provider.Resource, error) {
	out, err := p.Provider.ResourcesOf(ctx, server)
	if err != nil {
		return nil, err
	}
	for range 2 {
		state, err := p.stage.read("hetzner")
		if err != nil {
			return nil, err
		}
		for _, disk := range state.Disks {
			if disk.On == server {
				return append(out, provider.Resource{Kind: provider.ResourceDisk, ID: disk.ID}), nil
			}
		}
		if err := p.stage.send(map[string]any{"provider": "hetzner", "plant_disk": pretend.Disk{Name: "came with it", Region: "nbg1", On: server, GB: 20}}); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("the disk was not made")
}

// cable stands where Bridge is: it carries the typed call to the watcher's
// own socket. The watcher is already installed and holds its keys.
type cable struct{ socket string }

func (cable) Computers(context.Context) ([]watch.Computer, error) {
	return []watch.Computer{{Node: "attic", Name: "Attic", OS: "linux", Arch: "amd64", Answering: true}}, nil
}
func (cable) Has(string, string) bool { return true }
func (cable) Program(context.Context, string, string) (watch.Program, error) {
	return watch.Program{SHA256: "already there"}, nil
}
func (cable) Install(context.Context, string, watch.Program) error { return nil }
func (cable) Condition(context.Context, string) (watch.Condition, error) {
	return watch.Condition{}, nil
}
func (cable) Remove(context.Context, string) error { return nil }
func (cable) Lend(_ context.Context, _, _, field string) (string, error) {
	return field, nil
}
func (cable) TakeBack(context.Context, string) error { return nil }
func (c cable) Exchange(ctx context.Context, _ string, list *watchv1.WatchList) (*watchv1.WatchReport, error) {
	return exchange(ctx, c.socket, list)
}

func exchange(ctx context.Context, socket string, list *watchv1.WatchList) (*watchv1.WatchReport, error) {
	client := watchconnect.NewWatchKeeperServiceClient(&http.Client{Transport: localhttp.NewTransport(socket, false)}, localhttp.BaseURL)
	report, err := client.Exchange(ctx, connect.NewRequest(list))
	if err != nil {
		return nil, err
	}
	return report.Msg, nil
}

// process is one running program that can be killed the way a power cut does.
type process struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	log *tail
}

type tail struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *tail) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.text.Write(p) }
func (l *tail) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.text.String() }

func start(t *testing.T, env []string, name string, args ...string) *process {
	t.Helper()
	p := &process{cmd: exec.Command(name, args...), log: &tail{}}
	p.cmd.Env, p.cmd.Stderr = append(os.Environ(), env...), p.log
	var err error
	p.in, err = p.cmd.StdinPipe()
	require.NoError(t, err)
	out, err := p.cmd.StdoutPipe()
	require.NoError(t, err)
	p.out = bufio.NewReader(out)
	require.NoError(t, p.cmd.Start())
	t.Cleanup(func() {
		p.kill()
		if t.Failed() {
			t.Logf("%s said:\n%s", filepath.Base(name), p.log)
		}
	})
	return p
}

func (p *process) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

func (p *process) ask(t *testing.T, q ask) answer {
	t.Helper()
	raw, err := json.Marshal(q)
	require.NoError(t, err)
	_, err = p.in.Write(append(raw, '\n'))
	require.NoError(t, err)
	var a answer
	line, err := p.out.ReadBytes('\n')
	require.NoError(t, err, p.log)
	require.NoError(t, json.Unmarshal(line, &a))
	require.Empty(t, a.Error)
	return a
}

type stage struct {
	*testing.T
	dir, socket, control string
	urls                 map[string]string
	watcherEnv           []string
}

func (s *stage) build(name string) string {
	s.Helper()
	path := filepath.Join(s.dir, name)
	out, err := exec.Command("go", "build", "-o", path, "../"+name).CombinedOutput()
	require.NoError(s, err, string(out))
	return path
}

func newStage(t *testing.T) *stage {
	if testing.Short() {
		t.Skip("starts real programs")
	}
	// Not t.TempDir: a socket's path has to be short.
	dir, err := os.MkdirTemp("", "watch-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := &stage{T: t, dir: dir, socket: "vrooli.compute_manager.rehearsal." + uuid.NewString()[:8]}
	pretender := start(t, ownFolders(filepath.Join(dir, "cloud")), s.build("pretend-provider"))
	line, err := pretender.out.ReadBytes('\n')
	require.NoError(t, err, pretender.log)
	var ready struct {
		BaseURLs map[string]string `json:"base_urls"`
		Control  string            `json:"control"`
	}
	require.NoError(t, json.Unmarshal(line, &ready))
	s.urls, s.control = ready.BaseURLs, ready.Control

	// The other computer has its own home, and its own store with only the
	// watcher's keys in it.
	home := filepath.Join(s.dir, "attic")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".vrooli"), 0o700))
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(home, ".vrooli", "secrets.enc.json"), passphrase)
	require.NoError(t, err)
	identity, err := credentialauthority.ParseIdentity(rentable.KeyIdentity)
	require.NoError(t, err)
	for field, value := range keysAtHome {
		require.NoError(t, authority.Put(identity, field, value))
	}
	data := s.watcherData()
	require.NoError(t, os.MkdirAll(data, 0o700))
	raw, err := json.Marshal(s.pretend())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(data, "providers.json"), raw, 0o600))
	s.watcherEnv = append(ownFolders(home), watcherEnv+"="+filepath.Join(home, ".vrooli", "secrets.enc.json"))
	return s
}

// ownFolders keeps a program built from this tree away from the live folders,
// and from the internet.
func ownFolders(home string) []string {
	return []string{"HOME=" + home, "VROOLI_HOME=" + filepath.Join(home, ".vrooli"), "VROOLI_STORAGE_ROOT=" + filepath.Join(home, "storage"),
		// Loopback is never proxied, so only a call to a real provider ends here.
		"HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1"}
}

// pretend is the setting both computers have.
func (s *stage) pretend() map[string]string {
	return map[string]string{"digitalocean": s.urls["digitalocean"], "hetzner": s.urls["hetzner"]}
}

func (s *stage) watcherData() string {
	return filepath.Join(s.dir, "attic", ".vrooli", "compute-watcher")
}

func (s *stage) watcher() *process {
	s.Helper()
	p := start(s.T, s.watcherEnv, os.Args[0], "-socket", s.socket, "-every", "1s", "-grace", "2s")
	s.until("the watcher to start", 20*time.Second, func() bool { return strings.Contains(p.log.String(), "ready") })
	return p
}

func (s *stage) controller() *process {
	s.Helper()
	raw, err := json.Marshal(controllerSetup{Database: filepath.Join(s.dir, "home.db"), Socket: s.socket, Control: s.control, Providers: s.pretend()})
	require.NoError(s, err)
	return start(s.T, append(ownFolders(filepath.Join(s.dir, "home")), controllerEnv+"="+string(raw)), os.Args[0])
}

func (s *stage) until(what string, within time.Duration, done func() bool) {
	s.Helper()
	for end := time.Now().Add(within); !done(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			s.Fatalf("waited %s for %s", within, what)
		}
	}
}

func (s *stage) send(c map[string]any) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	answer, err := http.Post(s.control, "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the pretend provider said %s", answer.Status)
	}
	return nil
}

func (s *stage) read(provider string) (state pretend.State, err error) {
	answer, err := http.Get(s.control + "/" + provider)
	if err != nil {
		return state, err
	}
	defer answer.Body.Close()
	return state, json.NewDecoder(answer.Body).Decode(&state)
}

func (s *stage) order(c map[string]any) {
	s.Helper()
	require.NoError(s, s.send(c))
}

func (s *stage) at(provider string) pretend.State {
	s.Helper()
	state, err := s.read(provider)
	require.NoError(s, err)
	return state
}

func (s *stage) has(provider, server string) bool {
	return slices.ContainsFunc(s.at(provider).Machines, func(m pretend.Machine) bool { return m.ID == server })
}

// on waits until a rental runs and the watcher holds it.
func (s *stage) on(p *process, id string) record {
	s.Helper()
	var last answer
	s.until("the rental to be on the watcher's list", 30*time.Second, func() bool {
		last = p.ask(s.T, ask{})
		return last.Rentals[id].State == string(rental.On) && last.Sent == last.Sure && last.Watch == watchv1.WatchState_WATCH_STATE_WATCHING.String()
	})
	return last.Rentals[id]
}

func (s *stage) offer(provider string) string {
	return map[string]string{"hetzner": "hetzner/nbg1/cx23", "digitalocean": "digitalocean/nyc3/s-1vcpu-1gb"}[provider]
}

func TestARentalEndsOnTimeWhileTheComputerThatRentedItIsOff(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	s := newStage(t)
	watcher, home := s.watcher(), s.controller()
	// Things nobody rented through this app. They must outlive everything here.
	s.order(map[string]any{"provider": "digitalocean", "plant": pretend.Machine{Name: "their shop", Region: "nyc3", Size: "s-1vcpu-1gb"}, "plant_disk": pretend.Disk{Name: "their files", Region: "nyc3", GB: 10}})
	home.ask(t, ask{Choose: true})
	s.until("the watcher to keep watch", 30*time.Second, func() bool {
		return home.ask(t, ask{}).Watch == watchv1.WatchState_WATCH_STATE_WATCHING.String()
	})

	ending := home.ask(t, ask{Rent: s.offer("hetzner"), For: time.Hour}).Rental
	unmarked := home.ask(t, ask{Rent: s.offer("digitalocean"), For: time.Hour}).Rental
	s.on(home, ending)
	s.on(home, unmarked)
	for _, id := range []string{ending, unmarked} {
		home.ask(t, ask{End: id, For: 15 * time.Second})
	}
	rented, bare := s.on(home, ending), s.on(home, unmarked)
	require.Subset(t, []string{"server", "disk", "address"}, keysOf(rented.Parts))
	require.Len(t, rented.Parts, 3, "a server, its disk and its address")

	home.kill()
	require.True(t, s.has("hetzner", rented.Server), "it must still be running when the computer goes off")
	s.order(map[string]any{"provider": "digitalocean", "unmark": bare.Server})
	watcher.kill()
	watcher = s.watcher()

	s.until("the server, its disk and its address to be gone", time.Until(rented.EndsAt)+40*time.Second, func() bool {
		now := s.at("hetzner")
		return len(now.Machines)+len(now.Disks)+len(now.Addresses) == 0
	})
	require.True(t, time.Now().After(rented.EndsAt), "it ended before its end time")
	s.until("the unmarked server to be refused", 30*time.Second, func() bool { return strings.Contains(watcher.log.String(), keeper.RefusedUnmarked) })
	require.True(t, s.has("digitalocean", bare.Server))

	report, err := exchange(context.Background(), s.socket, &watchv1.WatchList{SenderId: "someone else", Version: 1_000_000})
	require.NoError(t, err)
	require.Equal(t, keeper.OtherSender, report.GetRefused())
	require.Empty(t, report.GetResults(), "a stranger is told nothing")

	home = s.controller()
	var back answer
	s.until("the record to complete", 30*time.Second, func() bool {
		back = home.ask(t, ask{})
		return back.Rentals[ending].State == string(rental.Ended) && back.Rentals[ending].Ended > 0 && back.Results[unmarked] != ""
	})
	for part, by := range back.Rentals[ending].Parts {
		require.Equal(t, rental.ByWatcher, by, part)
	}
	require.Equal(t, 1, back.Rentals[ending].Ended)
	require.Equal(t, keeper.RefusedUnmarked, back.Results[unmarked])
	time.Sleep(3 * time.Second)
	later := home.ask(t, ask{})
	require.Equal(t, back.Rentals[ending], later.Rentals[ending], "a second round changed a finished record")
	require.True(t, s.has("digitalocean", bare.Server), "a server without our mark is never ended")
	theirs := s.at("digitalocean")
	require.Len(t, theirs.Disks, 1)
	require.Len(t, theirs.Machines, 2)
}

// Losing the one file that makes it a rehearsal must not turn the program into
// one that takes pretend keys to a real provider.
func TestAWatcherWithoutPretendAddressesRefusesARehearsal(t *testing.T) {
	s := newStage(t)
	ask := func(pretend ...string) string {
		report, err := exchange(context.Background(), s.socket, &watchv1.WatchList{SenderId: "home", Version: 1, ProviderIds: []string{"digitalocean"}, RehearsalProviderIds: pretend})
		require.NoError(t, err)
		return report.GetRefused()
	}
	watcher := s.watcher()
	require.Equal(t, keeper.RehearsalOnly, ask())
	require.Empty(t, ask("digitalocean", "hetzner"))
	watcher.kill()

	require.NoError(t, os.Remove(filepath.Join(s.watcherData(), "providers.json")))
	s.watcher()
	require.Equal(t, keeper.NotRehearsing, ask("digitalocean", "hetzner"))
}

func keysOf(m map[string]string) []string {
	var out []string
	for key := range m {
		out = append(out, key)
	}
	return out
}
