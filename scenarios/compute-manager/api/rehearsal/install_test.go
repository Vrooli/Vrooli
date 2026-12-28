//go:build rehearsal && linux

package rehearsal

import (
	"compute-manager/internal/pretend"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
)

// installs stands in for one part of Bridge: putting Vrooli on a new server
// over SSH, which ships and builds this whole repository. A pretend server has
// nothing to put it on. Everything after it is real: the pairing, the agent, the
// queue, and System Monitor once a command starts it there. All else goes to Bridge itself.
//
// It also stands in for the disks: a server's files are a folder, an image is
// a copy of it from the moment the image is made, and a server made from that
// image has the copy.
type installs struct {
	onboardconnect.UnimplementedOnboardServiceHandler
	*town
	mu  sync.Mutex
	ops []*onboardv1.OnboardingOp
	// on is what runs on each server, by its address.
	on map[string][]*program
	// disk is the home of each server, by its address. images are the copies.
	disk, images map[string]string
	// works lets new servers be joined. Until then Bridge itself tries, and
	// finds no server there.
	works atomic.Bool
	// fails is how often System Monitor will not start on the next servers
	// that join. Below zero it never does.
	fails atomic.Int32
	// cannotSend is a Bridge that joins and cannot send a rented computer the
	// apps it is rented for.
	cannotSend atomic.Bool
}

// installer is where Compute Manager finds Bridge.
func (t *town) installer() string {
	if t.install == nil {
		t.install = &installs{town: t, on: map[string][]*program{}, disk: map[string]string{}, images: map[string]string{}}
		_, handler := onboardconnect.NewOnboardServiceHandler(t.install)
		bridge := httputil.NewSingleHostReverseProxy(must[*url.URL](t)(url.Parse(t.bridge)))
		mux := http.NewServeMux()
		mux.Handle("/", bridge)
		for _, path := range []string{onboardconnect.OnboardServiceStartOnboardingProcedure, onboardconnect.OnboardServiceGetOnboardingProcedure, onboardconnect.OnboardServiceListOnboardingsProcedure} {
			mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
				// Asked whether it would join, and nothing done. The box has no
				// installed vrooli and no checkout to join from, so the stand-in
				// says yes. The proof with a real machine asks Bridge itself.
				if path == onboardconnect.OnboardServiceStartOnboardingProcedure && r.Header.Get("X-Dry-Run") == "true" && os.Getenv(proofFolder) == "" {
					handler.ServeHTTP(w, r)
					return
				}
				if t.install.works.Load() {
					handler.ServeHTTP(w, r)
				} else {
					bridge.ServeHTTP(w, r)
				}
			})
		}
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		t.installs = server.URL
	}
	return t.installs
}

func (i *installs) StartOnboarding(_ context.Context, req *connect.Request[onboardv1.StartOnboardingRequest]) (_ *connect.Response[onboardv1.StartOnboardingResponse], failed error) {
	if i.cannotSend.Load() && req.Header().Get("X-Dry-Run") == "true" && req.Msg.GetSetupPreset() == "rental" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("this Bridge cannot send apps"))
	}
	defer func() {
		// The app takes it for a lost answer and waits, as it should.
		if failed != nil {
			i.Errorf("the pretend installation broke: %v", failed)
		}
	}()
	if req.Header().Get("X-Dry-Run") == "true" {
		return connect.NewResponse(&onboardv1.StartOnboardingResponse{DryRun: true}), nil
	}
	op := &onboardv1.OnboardingOp{Id: uuid.NewString(), Host: req.Msg.GetHost(), User: req.Msg.GetUser(), MachineId: req.Msg.GetMachineId(), State: onboardv1.OnboardingState_ONBOARDING_STATE_SUCCEEDED}
	at, err := i.boot(op.GetHost())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if n := i.fails.Load(); n != 0 {
		if err := os.WriteFile(filepath.Join(i.home(at), monitorFails), []byte(strconv.Itoa(int(n))), 0o600); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	queue := i.startQueue(at)
	node, comeOn := i.join(at, at)
	db := i.database("bridge")
	defer db.Close()
	// Bridge gives a computer that is known already to its new address.
	_, err = db.Exec(`UPDATE machine_node_lineage SET is_current=0,superseded_at=? WHERE node_id=? AND is_current=1`, time.Now().UTC().Format(time.RFC3339Nano), node)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	// The machine and its new node count the same enrollment, as Bridge's own
	// linking does. Without that it refuses to let go of the node later.
	_, err = db.Exec(`UPDATE machines SET enrollment_generation=enrollment_generation+1, version=version+1 WHERE id=?`, op.GetMachineId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	_, err = db.Exec(`INSERT INTO machine_node_lineage(id,machine_id,node_id,linked_at,source_correlation_id,enrollment_generation) SELECT ?,id,?,?,?,enrollment_generation FROM machines WHERE id=?`,
		uuid.NewString(), node, time.Now().UTC().Format(time.RFC3339Nano), op.GetId(), op.GetMachineId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	agent := comeOn()
	i.mu.Lock()
	defer i.mu.Unlock()
	i.on[op.GetHost()] = []*program{queue, agent}
	i.ops = append(i.ops, op)
	go i.monitorWhenAsked(op.GetHost(), at, agent)
	return connect.NewResponse(&onboardv1.StartOnboardingResponse{OpId: op.GetId()}), nil
}

// boot gives a new server its disk: an empty one, or what its image holds.
func (i *installs) boot(host string) (string, error) {
	from := ""
	for provider := range i.urls {
		state := i.cloud(provider)
		for _, a := range state.Addresses {
			if a.IP == host {
				from = state.Machines[slices.IndexFunc(state.Machines, func(m pretend.Machine) bool { return m.ID == a.On })].Image
			}
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.disk[host] = "server-" + host
	if home := i.images[from]; home != "" {
		// Its paths are the ones it had.
		i.disk[host] = home
		if err := os.RemoveAll(i.home(home)); err != nil {
			return "", err
		}
		if err := duplicate(i.home("image-"+from), i.home(home)); err != nil {
			return "", err
		}
	}
	return i.disk[host], os.MkdirAll(i.home(i.disk[host]), 0o700)
}

func duplicate(from, to string) error {
	if out, err := exec.Command("cp", "-a", from, to).CombinedOutput(); err != nil {
		return fmt.Errorf("copy a disk: %w: %s", err, out)
	}
	return nil
}

// save copies the disk of a server that an image is made of. What runs there
// stands still meanwhile, so the copy is of one moment.
func (i *installs) save(image, host string) {
	for _, order := range []syscall.Signal{syscall.SIGSTOP, syscall.SIGCONT} {
		if order == syscall.SIGCONT {
			check(i, duplicate(i.home(i.disk[host]), i.home("image-"+image)))
			i.images[image] = i.disk[host]
		}
		for _, pid := range i.inside(host) {
			_ = syscall.Kill(pid, order)
		}
	}
}

// inside is every process on a server, by the home it has.
func (i *installs) inside(host string) (pids []int) {
	home := i.home(i.disk[host])
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, proc := range all {
		env, _ := os.ReadFile(proc + "/environ")
		dir, _ := os.Readlink(proc + "/cwd")
		if slices.Contains(strings.Split(string(env), "\x00"), "HOME="+home) || strings.HasPrefix(dir+"/", home+"/") {
			pid, _ := strconv.Atoi(filepath.Base(proc))
			pids = append(pids, pid)
		}
	}
	return pids
}

const (
	// monitorWanted appears in a server's home when a command there starts
	// System Monitor, and monitorRuns once it answers.
	monitorWanted = "system-monitor-wanted"
	monitorRuns   = ".vrooli/peers/system-monitor.json"
	// monitorFails says how many more starts will not work there.
	monitorFails = "system-monitor-fails"
)

// monitorWhenAsked starts System Monitor on a server once a command there asks
// for it. Joining installs Vrooli and starts no app. A server made from an image
// has it again when it ran before.
func (i *installs) monitorWhenAsked(host, at string, agent *program) {
	for ; !agent.ended() && i.Context().Err() == nil; pause() {
		if _, err := os.Stat(filepath.Join(i.home(at), monitorWanted)); err != nil {
			continue
		}
		_, monitor := i.monitorOn(at)
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.on[host] == nil {
			monitor.kill() // Its server went meanwhile.
			return
		}
		i.on[host] = append(i.on[host], monitor)
		return
	}
}

// unstarted says so when a server joined and nothing there started System
// Monitor, without which it takes no task.
func (i *installs) unstarted() string {
	if i == nil {
		return ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	for host := range i.on {
		if _, err := os.Stat(filepath.Join(i.home(i.disk[host]), monitorWanted)); err != nil {
			return ". Nothing started System Monitor on the rented computer " + host
		}
	}
	return ""
}

// deleted keeps the servers' insides as the provider has them: it saves new
// images, and turns off what ran on servers that are gone.
func (i *installs) deleted() {
	if !i.works.Load() {
		return
	}
	there := map[string]bool{}
	i.mu.Lock()
	defer i.mu.Unlock()
	for provider := range i.urls {
		state := i.cloud(provider)
		for _, a := range state.Addresses {
			there[a.IP] = a.On != ""
			for _, image := range state.Images {
				if image.From == a.On && i.images[image.ID] == "" && i.disk[a.IP] != "" {
					i.save(image.ID, a.IP)
				}
			}
		}
	}
	for host, programs := range i.on {
		if !there[host] {
			for _, p := range programs {
				p.kill()
			}
			// What they started goes with them.
			for _, pid := range i.inside(host) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			delete(i.on, host)
		}
	}
}

func (i *installs) GetOnboarding(_ context.Context, req *connect.Request[onboardv1.GetOnboardingRequest]) (*connect.Response[onboardv1.GetOnboardingResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	at := slices.IndexFunc(i.ops, func(op *onboardv1.OnboardingOp) bool { return op.GetId() == req.Msg.GetId() })
	if at < 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such install"))
	}
	return connect.NewResponse(&onboardv1.GetOnboardingResponse{Op: i.ops[at]}), nil
}

func (i *installs) ListOnboardings(context.Context, *connect.Request[onboardv1.ListOnboardingsRequest]) (*connect.Response[onboardv1.ListOnboardingsResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return connect.NewResponse(&onboardv1.ListOnboardingsResponse{Ops: i.ops}), nil
}
