//go:build rehearsal && linux

package rehearsal

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"compute-manager/internal/pretend"
	"compute-manager/internal/provider/rentable"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/operatorsession"
	"github.com/vrooli/platform-go/credentialunlock"
	nodestate "github.com/vrooli/platform-go/nodestate"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	_ "modernc.org/sqlite"
)

func pause() { time.Sleep(100 * time.Millisecond) }

// town is one person's two computers and the pretend providers. "home" rents,
// and "attic" keeps watch.
type town struct {
	*testing.T
	dir     string
	urls    map[string]string
	control string
	apiPort int
	api     string
	bridge  string
	session string
	// bearer is set when the apps run the way the lifecycle starts them, where
	// a person signs in. Without it they are the packaged app, whose session is
	// the proof.
	bearer  string
	signIn  authconnect.AccountsServiceClient
	manager *program
	agent   *program
	// queue runs the tasks on the computer the person sits at.
	queue *program
	// comeOn starts Attic's agent again after it was killed.
	comeOn  func()
	install *installs
	// installs is where Bridge answers, with the stand-in for installing.
	installs string
	monitor  string

	accounts  accountsconnect.AccountsServiceClient
	activity  activityconnect.ActivityServiceClient
	computers computersconnect.ComputersServiceClient
	costs     costsconnect.CostsServiceClient
	rentals   rentalconnect.RentalServiceClient
	watch     watchconnect.WatchServiceClient
	tasks     tasksconnect.TaskServiceClient
}

func (t *town) home(name string) string { return filepath.Join(t.dir, name) }

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// newTown starts everything but the watcher, which a person chooses.
func newTown(real *testing.T) *town { real.Helper(); return buildTown(real, false) }

func buildTown(real *testing.T, signsIn bool) *town {
	real.Helper()
	for said := false; ; time.Sleep(time.Second) {
		why, err := os.ReadFile(hold)
		if err != nil {
			break
		}
		if !said {
			real.Logf("waits for memory: %s", why)
			said = true
		}
	}
	dir := must[string](real)(os.MkdirTemp(box, "town-"))
	real.Cleanup(func() { os.RemoveAll(dir) })
	t := &town{T: real, dir: dir, session: "the-person-at-this-computer"}
	real.Cleanup(t.noted)

	// The first line says where everything is.
	clouds := t.start("pretend providers", t.home("clouds"), t.common("clouds", 1), bin+"/pretend-provider")
	var ready struct {
		BaseURLs map[string]string `json:"base_urls"`
		Control  string            `json:"control"`
	}
	t.until("the pretend providers to answer", 10*time.Second, func() bool {
		return json.Unmarshal([]byte(clouds.log.String()), &ready) == nil
	})
	t.urls, t.control = ready.BaseURLs, ready.Control
	check(t, everyProviderIsPretend(t.urls))

	t.apiPort = freePort(t)
	t.api = fmt.Sprintf("http://127.0.0.1:%d", t.apiPort)
	check(t, os.MkdirAll(t.home("home"), 0o700))
	check(t, os.WriteFile(filepath.Join(t.home("home"), "session"), []byte(t.session), 0o600))
	t.keys("home", map[string]string{
		"digitalocean-look-token": pretend.LookKey, "digitalocean-api-token": pretend.FullKey, "digitalocean-watch-token": pretend.WatchKey,
		"hetzner-look-token": pretend.LookKey, "hetzner-api-token": pretend.FullKey, "hetzner-watch-token": pretend.FullKey,
	})
	t.unlock(t.home("home"))
	t.startBridge()
	if signsIn {
		t.startSignIn()
	}
	// The watcher for this kind of computer is ready, as in an installed app.
	ready4 := filepath.Join(t.home("home"), "app", "watchers", runtime.GOOS+"-"+runtime.GOARCH)
	check(t, os.MkdirAll(ready4, 0o700))
	copyFile(t, bin+"/watcher", filepath.Join(ready4, "vrooli-compute-watcher"))
	t.startManager()
	if signsIn {
		t.rates()
	}

	as := t.signedIn()
	t.accounts = accountsconnect.NewAccountsServiceClient(http.DefaultClient, t.api, as)
	t.activity = activityconnect.NewActivityServiceClient(http.DefaultClient, t.api, as)
	t.computers = computersconnect.NewComputersServiceClient(http.DefaultClient, t.api, as)
	t.costs = costsconnect.NewCostsServiceClient(http.DefaultClient, t.api, as)
	t.rentals = rentalconnect.NewRentalServiceClient(http.DefaultClient, t.api, as)
	t.watch = watchconnect.NewWatchServiceClient(http.DefaultClient, t.api, as)
	return t
}

// signedIn is the person at this computer.
func (t *town) signedIn() connect.Option {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if t.bearer != "" {
				req.Header().Set("Authorization", "Bearer "+t.bearer)
			} else {
				req.Header().Set("X-Vrooli-Local-Session", t.session)
			}
			return next(ctx, req)
		}
	}))
}

// publish writes down where an app answers, as the lifecycle does.
func (t *town) publish(home, app string, pid int, ports map[string]int) {
	t.Helper()
	dir := filepath.Join(t.home(home), ".vrooli", "peers")
	check(t, os.MkdirAll(dir, 0o700))
	raw := must[[]byte](t)(json.Marshal(map[string]any{"schema_version": 1, "scenario": app, "owner_pid": pid, "ports": ports}))
	check(t, os.WriteFile(filepath.Join(dir, app+".json"), raw, 0o600))
}

// startMonitor adds System Monitor to the computer the person sits at.
func (t *town) startMonitor() {
	t.Helper()
	_, err := registryconnect.NewNodeRegistryServiceClient(http.DefaultClient, t.bridge, t.owner()).RegisterNode(t.Context(), connect.NewRequest(&registryv1.RegisterNodeRequest{
		Name: "Studio PC", Os: runtime.GOOS, Arch: runtime.GOARCH, Kind: registryv1.NodeKind_NODE_KIND_CONTROL_PLANE}))
	check(t, err)
	t.monitor = t.monitorAt("home")
	t.queue = t.startQueue("home")
	t.tasks = tasksconnect.NewTaskServiceClient(http.DefaultClient, t.monitor, t.signedIn())
}

// monitorAt starts one computer's own System Monitor.
func (t *town) monitorAt(home string) string {
	t.Helper()
	base, _ := t.monitorOn(home)
	return base
}

func (t *town) monitorOn(home string) (string, *program) {
	t.Helper()
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	dir := t.home(home)
	env := t.common(home, port)
	if home == "home" {
		env = append(env, t.packaged()...)
	}
	p := t.start("System Monitor in "+home, filepath.Join(dir, "monitor"), env, bin+"/system-monitor-api")
	t.healthy(p, base)
	t.publish(home, "system-monitor", p.cmd.Process.Pid, map[string]int{"api": port})
	return base, p
}

// startQueue starts one computer's queue process.
func (t *town) startQueue(home string) *program {
	t.Helper()
	dir := t.home(home)
	return t.start("the queue in "+home, filepath.Join(dir, "queue"), append(t.common(home, 1), "TASKS_TEST_QUEUE_HOME="+dir), bin+"/queue")
}

// fileStore keeps every program away from the computer's own key store, which
// a private home alone does not.
const fileStore = "VROOLI_CREDENTIAL_BACKEND=encrypted-file"

// common is what the lifecycle would tell every app on one computer.
func (t *town) common(name string, port int) []string {
	home := t.home(name)
	return []string{
		"HOME=" + home, "XDG_RUNTIME_DIR=" + home + "/run", "PATH=" + home + "/bin:/usr/bin:/bin", "LANG=C.UTF-8", "TZ=America/New_York",
		"VROOLI_ROOT=" + os.Getenv("VROOLI_ROOT"), "VROOLI_HOME=" + home + "/.vrooli", "VROOLI_STORAGE_ROOT=" + home + "/storage",
		"VROOLI_LIFECYCLE_MANAGED=true", fileStore,
		// A program that finds its source newer would build itself again, and
		// something else would run than what was built for this.
		"VROOLI_API_SKIP_STALE_CHECK=true",
		// Unset, each of these means the live one.
		"VROOLI_API_PORT=1", "VROOLI_AUTH_SOCKET=" + home + "/run/auth.sock",
		fmt.Sprintf("API_PORT=%d", port), "API_BIND_ADDRESS=127.0.0.1",
	}
}

// packaged is the session that only the desktop app gives its programs.
func (t *town) packaged() []string {
	if t.bearer != "" {
		return []string{"VROOLI_AUTH_MODE=personal_local"}
	}
	return []string{"VROOLI_AUTH_LOCAL_TOKEN_FILE=" + filepath.Join(t.home("home"), "session")}
}

func (t *town) startManager() {
	t.Helper()
	env := append(append(t.common("home", t.apiPort), t.packaged()...),
		"COMPUTE_MANAGER_BRIDGE_BASE_URL="+t.installer(),
		"COMPUTE_MANAGER_PRETEND_PROVIDERS="+string(must[[]byte](t)(json.Marshal(t.urls))),
		"COMPUTE_MANAGER_EXPIRY_INTERVAL=1s", "COMPUTE_MANAGER_RECONCILE_INTERVAL=3s")
	t.manager = t.start("compute manager", filepath.Join(t.home("home"), "app"), env, bin+"/compute-manager-api")
	t.healthy(t.manager, t.api)
	t.publish("home", "compute-manager", t.manager.cmd.Process.Pid, map[string]int{"api": t.apiPort})
}

func (t *town) healthy(p *program, base string) {
	t.Helper()
	t.until(p.name+" to answer", 60*time.Second, func() bool {
		if p.ended() {
			t.Fatalf("%s ended by itself", p.name)
		}
		answer, err := http.Get(base + "/health")
		if err != nil {
			return false
		}
		answer.Body.Close()
		return answer.StatusCode == http.StatusOK
	})
}

// startBridge runs Bridge as itself. Only the enrolment of this computer's
// owner is written for it: signing up needs the account server.
func (t *town) startBridge() {
	t.Helper()
	port := freePort(t)
	t.bridge = fmt.Sprintf("http://127.0.0.1:%d", port)
	root := filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios", "vrooli-bridge")
	env := append(t.common("home", port), "BRIDGE_CONTROL_PLANE_URL="+t.bridge, "BRIDGE_MDNS_ADVERTISE=false",
		"BRIDGE_BOOTSTRAP_SCRIPT="+root+"/bootstrap/bootstrap.sh", "VROOLI_SCENARIO_DIR="+root)
	env = append(env, proofBridge()...)
	p := t.start("bridge", t.home("home"), env, bin+"/vrooli-bridge-api")
	t.healthy(p, t.bridge)
	proofKeep(p, env, port)
	t.publish("home", "vrooli-bridge", p.cmd.Process.Pid, map[string]int{"api": port})

	public, private, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	owner := operatorsession.Enrollment{OperatorID: "me", IdentityProvider: "rehearsal", Mode: operatorsession.ModePersonal, Reference: "rehearsal", EnrolledAt: time.Now().Add(-time.Minute)}
	store := must[*operatorsession.FileStore](t)(operatorsession.NewFileStore(filepath.Join(t.home("home"), ".config", "vrooli", "operator-session")))
	check(t, store.Save(private, owner))
	db := t.database("bridge")
	defer db.Close()
	_, err = db.Exec(`INSERT INTO operator_session_enrollments(reference,operator_id,mode,public_key,scopes_json,enrolled_at) VALUES(?,?,?,?,'[]',?)`,
		owner.Reference, owner.OperatorID, string(owner.Mode), []byte(public), owner.EnrolledAt.UTC().Format(time.RFC3339Nano))
	check(t, err)
}

// database opens what one app at home keeps, for what the box cannot bring in
// any other way.
func (t *town) database(app string) *sql.DB {
	t.Helper()
	var file string
	check(t, filepath.WalkDir(t.home("home"), func(path string, _ os.DirEntry, err error) error {
		if filepath.Ext(path) == ".db" && strings.Contains(path, app) {
			file = path
		}
		return err
	}))
	return must[*sql.DB](t)(sql.Open("sqlite", file+"?_pragma=busy_timeout(10000)"))
}

// dollarsPerEuro is an invented rate. The bank that publishes the real one is
// out of reach here.
const dollarsPerEuro = 1.25

func (t *town) rates() {
	t.Helper()
	db := t.database("compute-manager")
	defer db.Close()
	// Yesterday's, as on every morning. Today's in UTC is tomorrow's here at night.
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	_, err := db.Exec(`INSERT INTO exchange_rates(day,currency,per_euro) VALUES(?,'USD',?)`, yesterday, strconv.FormatFloat(dollarsPerEuro, 'f', -1, 64))
	check(t, err)
}

// owner is the person at this computer, as Bridge knows them.
func (t *town) owner() connect.Option {
	t.Helper()
	store := must[*operatorsession.FileStore](t)(operatorsession.NewFileStore(filepath.Join(t.home("home"), ".config", "vrooli", "operator-session")))
	proof := must[operatorsession.LocalResolution](t)((operatorsession.LocalResolver{Store: store}).Resolve())
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", operatorsession.LocalSessionScheme+" "+proof.Token)
			return next(ctx, req)
		}
	}))
}

func (t *town) joinAttic() string {
	t.Helper()
	node, comeOn := t.join("attic", "Attic")
	t.comeOn = func() { t.agent = comeOn() }
	t.comeOn()
	return node
}

// join pairs one more computer the way its installer does. What it returns
// starts the part of Bridge that runs there.
func (t *town) join(at, name string) (string, func() *program) {
	t.Helper()
	home := t.home(at)
	state := nodestate.DefaultStateDir(runtime.GOOS, home, func(string) string { return "" })
	// A computer that comes back from an image has all of this on its disk.
	if _, err := os.Stat(home + "/unlock"); os.IsNotExist(err) {
		check(t, os.MkdirAll(home+"/bin", 0o700))
		for program := range standIns {
			check(t, os.Symlink(box+"/rehearsal", home+"/bin/"+program))
		}
		t.keys(at, nil)
		t.unlock(home + "/unlock")
		check(t, os.Symlink(home+"/.vrooli/secrets.enc.json", home+"/unlock/.vrooli/secrets.enc.json"))
		check(t, os.MkdirAll(home+"/.vrooli/compute-watcher", 0o700))
		check(t, os.WriteFile(home+"/.vrooli/compute-watcher/providers.json", must[[]byte](t)(json.Marshal(t.urls)), 0o600))
	}

	env := t.common(at, 1)
	print := exec.Command(bin+"/vrooli-bridge-agent", "--state-dir", state, "--print-public-key")
	print.Env = env
	key := must[[]byte](t)(print.Output())
	pairing := pairingconnect.NewPairingServiceClient(http.DefaultClient, t.bridge, t.owner())
	code := must[*connect.Response[pairingv1.IssuePairingCodeResponse]](t)(pairing.IssuePairingCode(t.Context(), connect.NewRequest(&pairingv1.IssuePairingCodeRequest{Name: name})))
	joined := must[*connect.Response[pairingv1.RedeemPairingCodeResponse]](t)(pairing.RedeemPairingCode(t.Context(), connect.NewRequest(&pairingv1.RedeemPairingCodeRequest{
		Code: code.Msg.GetCode(), NodePublicKey: strings.TrimSpace(string(key)), Os: runtime.GOOS, Arch: runtime.GOARCH})))
	check(t, os.WriteFile(nodestate.NodeIDPath(state), []byte(joined.Msg.GetNodeId()), 0o600))
	check(t, os.WriteFile(nodestate.ControlPlaneKeyPath(state), []byte(joined.Msg.GetControlPlanePublicKey()), 0o600))
	t.Cleanup(func() {
		// Its service manager outlives a story, and all watchers in here share
		// one address, so the next story's could not start.
		running, _ := filepath.Glob(home + "/.config/systemd/user/*.pid")
		for _, file := range running {
			raw, _ := os.ReadFile(file)
			if pid, _ := strconv.Atoi(string(raw)); pid > 1 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		logs, _ := filepath.Glob(home + "/.config/systemd/user/*.log")
		for _, file := range logs {
			if raw, _ := os.ReadFile(file); t.Failed() {
				t.Logf("---- the watcher said\n%s", raw)
			}
		}
	})
	return joined.Msg.GetNodeId(), func() *program {
		return t.start(at+"'s agent", home, env, bin+"/vrooli-bridge-agent", "--state-dir", state, "--control-plane-url", t.bridge, "--discover=false", "--vrooli-bin", home+"/bin/vrooli", "--heartbeat-interval", "2s")
	}
}

// watched joins the second computer and has it keep watch.
func (t *town) watched() {
	t.Helper()
	node := t.joinAttic()
	var id string
	t.until("Attic to be able to keep watch", 60*time.Second, func() bool {
		for _, c := range must[*connect.Response[watchv1.ListCandidatesResponse]](t)(t.watch.ListCandidates(t.Context(), connect.NewRequest(&watchv1.ListCandidatesRequest{}))).Msg.GetCandidates() {
			if strings.Contains(c.GetComputerId(), node) && c.GetUsable() {
				id = c.GetComputerId()
			}
		}
		return id != ""
	})
	_, err := t.watch.ChooseWatcher(t.Context(), connect.NewRequest(&watchv1.ChooseWatcherRequest{ComputerId: id}))
	check(t, err)
	said := ""
	t.until("Attic to keep watch", 200*time.Second, func() bool {
		w := t.watcher()
		if now := fmt.Sprint(w); now != said {
			said = now
			t.Logf("%s %s", time.Now().Format("05.0"), now)
		}
		return w.GetState() == watchv1.WatchState_WATCH_STATE_WATCHING
	})
}

func (t *town) watcher() *watchv1.Watcher {
	t.Helper()
	return must[*connect.Response[watchv1.GetWatcherResponse]](t)(t.watch.GetWatcher(t.Context(), connect.NewRequest(&watchv1.GetWatcherRequest{}))).Msg.GetWatcher()
}

// listed waits until the watcher has confirmed the newest list.
func (t *town) listed() {
	t.Helper()
	t.until("the watcher to have the list", 30*time.Second, func() bool {
		w := t.watcher()
		return w.GetConfirmedVersion() > 0 && w.GetConfirmedVersion() == w.GetSentVersion()
	})
}

// restartWatcher is what a service manager does after a crash or at boot.
func (t *town) restartWatcher() {
	t.Helper()
	units := must[[]string](t)(filepath.Glob(filepath.Join(t.home("attic"), ".config/systemd/user/*.pid")))
	if len(units) != 1 {
		t.Fatalf("not one watcher on Attic: %v", units)
	}
	pid := must[int](t)(strconv.Atoi(string(must[[]byte](t)(os.ReadFile(units[0])))))
	check(t, syscall.Kill(pid, syscall.SIGKILL))
	again := exec.Command(t.home("attic")+"/bin/systemctl", "--user", "restart", strings.TrimSuffix(filepath.Base(units[0]), ".pid"))
	again.Env = t.common("attic", 1)
	if out, err := again.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// keys fills one computer's own credential store.
func (t *town) keys(name string, fields map[string]string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Join(t.home(name), ".vrooli"), 0o700))
	store := must[*credentialauthority.Authority](t)(storeAt(t.home(name)))
	identity := must[credentialauthority.Identity](t)(credentialauthority.ParseIdentity(rentable.KeyIdentity))
	check(t, store.Put(identity, "rehearsal", "1"))
	for field, value := range fields {
		check(t, store.Put(identity, field, value))
	}
}

// forget removes one key.
func (t *town) forget(name, field string) {
	t.Helper()
	store := must[*credentialauthority.Authority](t)(storeAt(t.home(name)))
	check(t, store.Delete(must[credentialauthority.Identity](t)(credentialauthority.ParseIdentity(rentable.KeyIdentity)), field))
}

// unlock hands the store's passphrase to programs of this user, which a
// computer's Bridge agent does for a real one.
func (t *town) unlock(home string) {
	t.Helper()
	socket := must[string](t)(credentialunlock.SocketPath(home))
	check(t, os.MkdirAll(filepath.Dir(socket), 0o700))
	listener := must[net.Listener](t)(credentialunlock.Listen(socket))
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go func() {
		_ = credentialunlock.Serve(ctx, listener, func() ([]byte, bool) { return []byte(passphrase), true })
	}()
}

// cli runs the command line as the person at this computer.
func (t *town) cli(args ...string) (string, error) {
	t.Helper()
	run := exec.Command(bin+"/compute-manager", args...)
	run.Env = append(t.common("home", t.apiPort), "API_BASE_URL="+t.api, "COMPUTE_MANAGER_API_TOKEN="+t.session)
	var out, failure bytes.Buffer
	run.Stdout, run.Stderr = &out, &failure
	err := run.Run()
	if err != nil {
		err = fmt.Errorf("compute-manager %s: %w: %s", strings.Join(args, " "), err, failure.String())
	}
	return out.String(), err
}

func (t *town) until(what string, within time.Duration, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(within); !holds(); pause() {
		if t.install != nil {
			t.install.deleted()
		}
		if time.Now().After(end) {
			t.Fatalf("waited %s for %s%s", within, what, t.install.unstarted())
		}
	}
}

// joins waits for a rental to join, and names the step that is in its way.
func (t *town) joins(id string) {
	t.Helper()
	for end := time.Now().Add(90 * time.Second); t.computer(id).GetNodeId() == ""; pause() {
		if time.Now().Before(end) {
			continue
		}
		made := must[*connect.Response[rentalv1.ListOperationsResponse]](t)(t.rentals.ListOperations(t.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: id}))).Msg.GetOperations()
		at := ""
		for _, op := range made {
			at += fmt.Sprintf(" %v %q %v", op.GetState(), op.GetReason(), op.GetSteps())
		}
		t.Fatalf("a rental did not join in 90 seconds:%s", at)
	}
}

func freePort(t testing.TB) int {
	t.Helper()
	l := must[net.Listener](t)(net.Listen("tcp", "127.0.0.1:0"))
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func copyFile(t testing.TB, from, to string) {
	t.Helper()
	in := must[*os.File](t)(os.Open(from))
	defer in.Close()
	out := must[*os.File](t)(os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o700))
	_, err := io.Copy(out, in)
	check(t, errors.Join(err, out.Close()))
}

// program is one running process and what it said.
type program struct {
	name string
	cmd  *exec.Cmd
	log  *lines
	done chan struct{}
	// told is set before the story itself ends it.
	told atomic.Bool
}

type lines struct {
	mu sync.Mutex
	b  []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b = append(l.b, p...)
	return len(p), nil
}

func (l *lines) String() string { l.mu.Lock(); defer l.mu.Unlock(); return string(l.b) }

// requests are lines about calls that went well.
var requests = regexp.MustCompile(`\[(GET|POST)\] /|status=200 |/health|^\{"base_urls`)

func (p *program) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// kill is a power cut: the program gets no chance to tidy up.
func (p *program) kill() { p.told.Store(true); _ = p.cmd.Process.Kill(); <-p.done }

func (t *town) start(name, dir string, env []string, command string, args ...string) *program {
	t.Helper()
	if !slices.Contains(env, fileStore) {
		t.Fatalf("%s could open this computer's own key store", name)
	}
	check(t, os.MkdirAll(dir, 0o700))
	for _, set := range env {
		if at, ok := strings.CutPrefix(set, "XDG_RUNTIME_DIR="); ok {
			check(t, os.MkdirAll(at, 0o700))
		}
	}
	p := &program{name: name, cmd: exec.Command(command, args...), log: &lines{}, done: make(chan struct{})}
	p.cmd.Dir, p.cmd.Env, p.cmd.Stdout, p.cmd.Stderr = dir, env, p.log, p.log
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	// The queue process ends when nobody holds the other end of its input.
	must[io.WriteCloser](t)(p.cmd.StdinPipe())
	check(t, p.cmd.Start())
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		if p.ended() && !p.told.Load() {
			t.Errorf("%s ended by itself: %v", name, p.cmd.ProcessState)
		}
		p.kill()
		if t.Failed() {
			var said strings.Builder
			for line := range strings.Lines(p.log.String()) {
				if !requests.MatchString(line) {
					said.WriteString(line)
				}
			}
			t.Logf("---- %s said\n%s", name, said.String()[max(0, said.Len()-5000):])
		}
	})
	return p
}
