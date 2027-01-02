//go:build rehearsal && linux

// The one story that lets Bridge install over SSH for real, onto a virtual
// machine that stands for the rented server. It runs only when started by
// .vrooli/work/compute-manager-redesign/ssh-proof/prove.py, which owns that
// machine and the forward that leads to it. Nothing leads back: the machine
// reaches Bridge only over Bridge's own SSH connection.
package rehearsal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/enroll"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	relayv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay/relayv1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	// proofFolder is what the box and the virtual machine's keeper share. Set,
	// it asks for this story.
	proofFolder = "SSHPROOF_DIR"
	proofShared = box + "/vm"
)

const proofSource = "SSHPROOF_SOURCE"

// proofBinds lets Bridge in the box read the whole checkout and build from it,
// with the Go that is installed here and no network.
func proofBinds(root string) ([]string, error) {
	folder := os.Getenv(proofFolder)
	if folder == "" {
		return nil, nil
	}
	args := []string{"--ro-bind", root, root, "--bind", folder, proofShared, "--setenv", proofFolder, proofShared}
	for name, variable := range map[string]string{"goroot": "SSHPROOF_GOROOT", "gomod": "SSHPROOF_GOMODCACHE"} {
		args = append(args, "--ro-bind", os.Getenv(variable), box+"/"+name)
	}
	// Bridge packages System Monitor as it would outside, and tries the package
	// with the Node that is already here.
	args = append(args, "--ro-bind", os.Getenv("SSHPROOF_NODES"), box+"/home/.vrooli/opt/node")
	if source := os.Getenv(proofSource); source != "" {
		args = append(args, "--ro-bind", source, source, "--setenv", proofSource, source)
	}
	// A package is tried in a sandbox of its own, and Linux gives that one a
	// /proc only while some /proc here has nothing laid over it.
	args = append(args, "--dir", box+"/whole-proc", "--proc", box+"/whole-proc")
	return append(args, "--bind", os.Getenv("SSHPROOF_GOCACHE"), box+"/gocache"), nil
}

// proofSSH is where the box takes what Bridge sends to a server's SSH port.
const proofSSH = "127.0.0.1:2222"

// proofRoute leads the pretend provider's addresses to proofSSH. They must not
// be addresses of the box itself: Bridge refuses to install onto its own computer.
func proofRoute() error {
	if os.Getenv(proofFolder) == "" {
		return nil
	}
	for _, command := range [][]string{
		{"/usr/sbin/ip", "route", "add", "203.0.113.0/24", "dev", "lo", "src", "127.0.0.1"},
		{"/usr/sbin/nft", "add table ip proof; add chain ip proof out { type nat hook output priority -100; }; add rule ip proof out ip daddr 203.0.113.0/24 tcp dport 22 dnat to " + proofSSH},
	} {
		if said, err := exec.Command(command[0], command[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", command, err, said)
		}
	}
	return nil
}

// proofPrograms holds what Bridge finds as `vrooli` on this computer: where the
// real Vrooli Onboarding answers, and the CLI of this tree for making packages.
const proofPrograms = "/tmp/proof-bin"

// startOnboarding runs the real Vrooli Onboarding, which Bridge asks what to set
// up on a computer that joined.
func (t *town) startOnboarding() {
	t.Helper()
	port := freePort(t)
	// The lifecycle starts it in this mode, which its manifest names.
	p := t.start("Vrooli Onboarding", t.home("home"), append(t.common("home", port), "VROOLI_AUTH_MODE=personal_local"), proofShared+"/vrooli-onboarding-api")
	t.healthy(p, "http://127.0.0.1:"+strconv.Itoa(port))
	check(t, os.MkdirAll(proofPrograms, 0o700))
	check(t, os.WriteFile(proofPrograms+"/vrooli", []byte(fmt.Sprintf(`#!/bin/sh
case "$1 $2" in
"scenario port") [ "$3" = vrooli-onboarding ] && echo %d ;;
"scenario package") HOME=%s/home VROOLI_HOME=%s/home/.vrooli exec %s/vrooli-tree "$@" ;;
*) exit 1 ;;
esac
`, port, box, box, proofShared)), 0o700))
}

// proofBridge is what Bridge is told besides, to install for real. It is told
// no address the virtual machine could dial: the only way back is the one
// Bridge's SSH connection to it carries.
func proofBridge() []string {
	if os.Getenv(proofFolder) == "" {
		return nil
	}
	return []string{
		// The lifecycle starts Bridge inside the checkout, where this is found.
		// SSHPROOF_SOURCE names a copy to ship instead.
		"BRIDGE_CP_REPO_DIR=" + cmp.Or(os.Getenv(proofSource), os.Getenv("VROOLI_ROOT")),
		// Named last because `vrooli` otherwise puts it first, old or not.
		"PATH=" + proofPrograms + ":" + box + "/goroot/bin:/usr/bin:/bin:/usr/local/go/bin", "GOROOT=" + box + "/goroot", "GOMODCACHE=" + box + "/gomod",
		"GOCACHE=" + box + "/gocache", "GOCACHEPROG=", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOTELEMETRY=off", "GOFLAGS=-p=4",
	}
}

// keptBridge is how this story restarts the Bridge it started.
var keptBridge struct {
	program *program
	env     []string
	port    int
}

func proofKeep(p *program, env []string, port int) {
	keptBridge.program, keptBridge.env, keptBridge.port = p, env, port
}

// restartBridge stops Bridge without warning and starts it again as it was.
func (t *town) restartBridge() { t.Helper(); t.swapBridge("bridge again", bin+"/vrooli-bridge-api") }

// swapBridge stops Bridge and starts the given program where it stood.
func (t *town) swapBridge(name, program string) {
	t.Helper()
	keptBridge.program.kill()
	p := t.start(name, t.home("home"), keptBridge.env, program)
	t.healthy(p, t.bridge)
	t.publish("home", "vrooli-bridge", p.cmd.Process.Pid, map[string]int{"api": keptBridge.port})
	keptBridge.program = p
}

func forward(t testing.TB, network, address, toNetwork, to string) {
	t.Helper()
	listener, err := net.Listen(network, address)
	check(t, err)
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				out, err := net.Dial(toNetwork, to)
				if err != nil {
					in.Close()
					return
				}
				go func() { _, _ = io.Copy(out, in); out.(interface{ CloseWrite() error }).CloseWrite() }()
				_, _ = io.Copy(in, out)
				in.Close()
				out.Close()
			}()
		}
	}()
}

func share(t testing.TB, name, content string) {
	t.Helper()
	file := filepath.Join(proofShared, name)
	check(t, os.WriteFile(file+".new", []byte(content), 0o600))
	check(t, os.Rename(file+".new", file))
}

// A Bridge from before rented computers could join is asked for real: nothing
// is bought while it runs. Put a copy of that program in the shared folder.
func TestNothingIsBoughtWithABridgeFromBefore(real *testing.T) { // [REQ:COMPUTEM-P0-002]
	before := proofShared + "/vrooli-bridge-old"
	if _, err := os.Stat(before); os.Getenv(proofFolder) == "" || err != nil {
		real.Skip("needs a copy of an older Bridge program in the shared folder")
	}
	p := ready(real)
	p.swapBridge("the older bridge", before)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Proof", 8*time.Hour)))
	p.Logf("with the older Bridge the review says %v %q", seen.GetGate(), seen.GetGateReason())
	if seen.GetGate() != rentalv1.Gate_GATE_CANNOT || !strings.Contains(seen.GetGateReason(), "cannot be joined yet") {
		p.Errorf("a server that cannot join is for sale: %v %q", seen.GetGate(), seen.GetGateReason())
	}
	if _, err := p.apply(seen.GetDigest(), "older-bridge"); err == nil {
		p.Error("the button was taken")
	}
	if n := len(p.cloud("hetzner").Machines); n != 0 {
		p.Errorf("%d servers were bought", n)
	}
	p.restartBridge()
	now := must[*rentalv1.Review](p)(p.review(rent(small, "Proof", 8*time.Hour)))
	p.Logf("with the Bridge of this tree the review says %v %q", now.GetGate(), now.GetGateReason())
	if now.GetGate() == rentalv1.Gate_GATE_CANNOT {
		p.Errorf("this tree's Bridge is not taken for one that joins: %q", now.GetGateReason())
	}
}

// anyJoinSaid looks for a step among those saysJoins has logged.
func anyJoinSaid(seen map[string]bool, step string) bool {
	for key := range seen {
		if strings.Contains(key, step) {
			return true
		}
	}
	return false
}

// saysJoins logs each new step of Bridge's joins since then, and returns the
// latest join.
func saysJoins(p person, onboards onboardconnect.OnboardServiceClient, all []*onboardv1.OnboardingOp, since time.Time, seen map[string]bool, shipping *time.Time, last *onboardv1.OnboardingOp) *onboardv1.OnboardingOp {
	// Newest first, so read backwards to end on the latest.
	for at := len(all) - 1; at >= 0; at-- {
		got, err := onboards.GetOnboarding(p.Context(), connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: all[at].GetId()}))
		if err != nil || got.Msg.GetOp().GetCreatedAt().AsTime().Before(since) {
			continue
		}
		last = got.Msg.GetOp()
		short := last.GetId()[:8]
		for _, e := range got.Msg.GetEvents() {
			if e.GetStepId() == "sync-tree" && shipping.IsZero() {
				*shipping = time.Now()
			}
			if key := short + e.GetStepId() + e.GetStatus().String() + e.GetDetail(); !seen[key] {
				seen[key] = true
				p.Logf("%s op %s %s %s: %s", e.GetEmittedAt().AsTime().Local().Format(time.TimeOnly), short, e.GetStepId(), e.GetStatus(), e.GetDetail())
			}
		}
		if key := short + last.GetState().String(); !seen[key] {
			seen[key] = true
			p.Logf("%s op %s is %s %s node=%s mode=%s rev=%s\n%s", time.Now().Format(time.TimeOnly), short, last.GetState(), last.GetFailureReason(), last.GetNodeId(), last.GetSourceMode(), last.GetTargetRevision(), last.GetFailureDetail())
		}
	}
	return last
}

func TestInstallOverSSH(real *testing.T) {
	if os.Getenv(proofFolder) == "" {
		real.Skip("needs the virtual machine of .vrooli/work/compute-manager-redesign/ssh-proof/prove.py")
	}
	p := ready(real)
	p.startOnboarding()
	owner := p.owner()
	onboards := onboardconnect.NewOnboardServiceClient(http.DefaultClient, p.bridge, owner)
	// Bridge to the machine. Nothing leads the other way.
	forward(p, "tcp", proofSSH, "unix", proofShared+"/ssh.sock")

	// What would refuse the real request refuses this one, which changes nothing,
	// and says why.
	try := connect.NewRequest(enroll.JoinRequest(enroll.Computer{Host: "203.0.113.2", User: "root", MachineID: "a-try", Rented: true}))
	try.Header().Set("X-Dry-Run", "true")
	if _, err := onboards.StartOnboarding(p.Context(), try); err != nil {
		p.Fatalf("Bridge would refuse to join a rented computer: %v", err)
	}

	// With an "interrupt" file, the line to the server is dropped while the
	// files are on their way, and the story goes on to the end all the same.
	_, err := os.Stat(proofShared + "/interrupt")
	interrupt := err == nil
	id := p.rented(small, "Proof", 8*time.Hour)
	machines := p.cloud("hetzner").Machines
	share(p, "userdata", machines[len(machines)-1].UserData)
	p.Logf("%s rented", time.Now().Format(time.TimeOnly))

	seen := map[string]bool{}
	said, cut := "", false
	var shipping time.Time
	var last *onboardv1.OnboardingOp
	for deadline := time.Now().Add(80 * time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Second) {
		ops, err := onboards.ListOnboardings(p.Context(), connect.NewRequest(&onboardv1.ListOnboardingsRequest{}))
		if err != nil {
			p.Logf("Bridge: %v", err)
			continue
		}
		last = saysJoins(p, onboards, ops.Msg.GetOps(), p.computer(id).GetRental().GetStartedAt().AsTime(), seen, &shipping, last)
		at, join := "", ""
		made, err := p.rentals.ListOperations(p.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: id}))
		if err == nil {
			for _, op := range made.Msg.GetOperations() {
				at += fmt.Sprintf(" %v %q", op.GetState(), op.GetReason())
				for _, step := range op.GetSteps() {
					at += " " + step.GetKind() + "=" + step.GetState()
					if step.GetKind() == "join" {
						join = step.GetState()
					}
				}
			}
		}
		if at != said {
			said = at
			p.Logf("%s Compute Manager:%s", time.Now().Format(time.TimeOnly), at)
		}
		if interrupt && !cut && !shipping.IsZero() && time.Since(shipping) > 25*time.Second {
			cut = true
			share(p, "cut", "")
			p.Logf("%s the line to the server is dropped", time.Now().Format(time.TimeOnly))
		}
		// Joined, as the rental itself says it.
		if join == "done" {
			break
		}
		// Compute Manager knocks for a quarter of an hour at most.
		if last.GetState() == onboardv1.OnboardingState_ONBOARDING_STATE_FAILED && join == "failed" {
			break
		}
		if _, err := os.Stat(proofShared + "/give-up"); err == nil {
			break
		}
	}

	look := func() {
		share(p, "look", "")
		p.until("the virtual machine to be looked at", 5*time.Minute, func() bool {
			_, err := os.Stat(proofShared + "/looked")
			return err == nil
		})
	}
	// Joining installs the agent and no app, which Bridge calls paired.
	node := last.GetNodeId()
	if last.GetState() != onboardv1.OnboardingState_ONBOARDING_STATE_PAIRED || p.computer(id).GetNodeId() == "" {
		look()
		p.Fatalf("the installation did not succeed: %s %s", last.GetState(), last.GetFailureReason())
	}

	relay := relayconnect.NewRelayServiceClient(http.DefaultClient, p.bridge, owner)
	machinesAt := machinesconnect.NewMachineServiceClient(http.DefaultClient, p.bridge, owner)
	entry := func() *machinesv1.Machine {
		listed, err := machinesAt.ListMachines(p.Context(), connect.NewRequest(&machinesv1.ListMachinesRequest{}))
		check(p, err)
		for _, machine := range listed.Msg.GetMachines() {
			for _, lineage := range machine.GetNodeLineage() {
				if lineage.GetNodeId() == node {
					return machine
				}
			}
		}
		return nil
	}
	// A command that goes to the new computer and back.
	answers := func() error {
		ctx, cancel := context.WithTimeout(p.Context(), 40*time.Second)
		defer cancel()
		answer, err := relay.Call(ctx, connect.NewRequest(&relayv1.RelayCallRequest{
			NodeId: node, Scenario: "vrooli", Command: "scenario list", Args: []string{"--json"}, TimeoutSeconds: 30}))
		if err == nil && len(answer.Msg.GetData()) == 0 {
			err = errors.New("an empty answer")
		}
		return err
	}
	awaits := func(what string, up bool, within time.Duration) {
		start := time.Now()
		var got error
		for time.Since(start) < within {
			if got = answers(); (got == nil) == up {
				p.Logf("%s %s after %s (%v)", time.Now().Format(time.TimeOnly), what, time.Since(start).Round(time.Second), got)
				return
			}
			time.Sleep(3 * time.Second)
		}
		p.Fatalf("%s did not happen within %s: %v", what, within, got)
	}
	awaits("the new computer answers", true, 3*time.Minute)

	// The line goes quiet: nothing arrives, and nothing is closed.
	share(p, "silence", "")
	p.Logf("%s the line goes quiet", time.Now().Format(time.TimeOnly))
	awaits("Bridge says it does not answer", false, 2*time.Minute)
	p.Logf("while down, Bridge's entry: %s", entry().String())
	awaits("it is back after the quiet line", true, 8*time.Minute)

	p.restartBridge()
	p.Logf("%s Bridge restarted", time.Now().Format(time.TimeOnly))
	awaits("it is back after Bridge's restart", true, 5*time.Minute)

	share(p, "reboot", "")
	p.Logf("%s the server restarts", time.Now().Format(time.TimeOnly))
	awaits("it is gone while the server restarts", false, 2*time.Minute)
	awaits("it is back after the server's restart", true, 8*time.Minute)
	look()

	// The rental ends. The pretend provider leaves the machine running, so it
	// can be seen that Bridge lets go of it.
	p.do(endNow(id))
	machine := entry().GetId()
	p.until("Bridge to let go of the ended computer", 3*time.Minute, func() bool {
		got, err := machinesAt.GetMachine(p.Context(), connect.NewRequest(&machinesv1.GetMachineRequest{Id: machine}))
		return err == nil && got.Msg.GetMachine().GetLifecycle() == "removed"
	})
	p.Logf("%s Bridge removed the machine after the end", time.Now().Format(time.TimeOnly))
	share(p, "ended", "")
	var after []byte
	p.until("the port on the ended server to be looked at", 5*time.Minute, func() bool {
		after, err = os.ReadFile(proofShared + "/after-end")
		return err == nil
	})
	if strings.TrimSpace(string(after)) != "closed" {
		p.Errorf("the ended server still has a way back: %s", after)
	}
}

// A task is rented for with the page's own call. System Monitor arrives on the
// new computer finished, the task runs there, its files come home, and the
// computer ends by itself. With an "interrupt" file the line is dropped while
// the task runs, and with "break-package" while System Monitor is being sent.
func TestATaskOnARentedComputer(real *testing.T) { // [REQ:COMPUTEM-P0-002]
	if _, err := os.Stat(proofShared + "/tasks"); os.Getenv(proofFolder) == "" || err != nil {
		real.Skip("needs the virtual machine of prove.py --task")
	}
	_, err := os.Stat(proofShared + "/interrupt")
	interrupt := err == nil
	_, err = os.Stat(proofShared + "/break-package")
	breakPackage, broke := err == nil, false
	p := ready(real)
	p.startOnboarding()
	forward(p, "tcp", proofSSH, "unix", proofShared+"/ssh.sock")
	p.startMonitor()
	p.studio()
	sent, home, copied := filepath.Join(p.dir, "project"), filepath.Join(p.dir, "results"), filepath.Join(p.dir, "expected")
	awkward(p, sent)
	awkward(p, copied)
	before := tree(p, sent)
	const work = `./run.sh && mkdir made && cp result.txt "made/a copy.txt" && rm "gone soon" && echo more >> input.txt`
	here := exec.Command("/bin/sh", "-c", work)
	here.Dir = copied
	if out, err := here.CombinedOutput(); err != nil {
		p.Fatalf("the same work here: %v %s", err, out)
	}

	spec := command("Website tests", &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(30 * time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, "/bin/sh", "-c", "sleep 200 && "+work)
	spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	spec.Files = &tasksv1.Files{SendPath: sent, ReturnPath: home}
	task, seen := p.rentFor(spec)
	p.Logf("%s rented for the task, at most %v", time.Now().Format(time.TimeOnly), seen.GetAtMost())
	p.until("the server to exist", 30*time.Second, func() bool { return len(p.cloud(hetzner).Machines) > 0 })
	share(p, "userdata", p.cloud(hetzner).Machines[0].UserData)

	said, cut := "", false
	var last *tasksv1.Task
	onboards := onboardconnect.NewOnboardServiceClient(http.DefaultClient, p.bridge, p.owner())
	joins := map[string]bool{}
	var shipping time.Time
	for deadline := time.Now().Add(45 * time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Second) {
		if ops, err := onboards.ListOnboardings(p.Context(), connect.NewRequest(&onboardv1.ListOnboardingsRequest{})); err == nil {
			saysJoins(p, onboards, ops.Msg.GetOps(), time.Time{}, joins, &shipping, nil)
		}
		if breakPackage && !broke && said != "" && anyJoinSaid(joins, "packaged-apps"+onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_STARTED.String()) {
			broke = true
			share(p, "cut", "")
			p.Logf("%s the line is dropped while System Monitor is being sent", time.Now().Format(time.TimeOnly))
		}
		last = p.task(task.GetId())
		at := last.GetState().String() + " " + last.GetSpec().GetFiles().GetState()
		made, err := p.rentals.ListOperations(p.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: task.GetComputerId()}))
		if err == nil {
			for _, op := range made.Msg.GetOperations() {
				at += fmt.Sprintf(" | %v %q", op.GetState(), op.GetReason())
				for _, step := range op.GetSteps() {
					at += " " + step.GetKind() + "=" + step.GetState()
				}
			}
		}
		if at != said {
			said = at
			p.Logf("%s %s", time.Now().Format(time.TimeOnly), at)
		}
		if interrupt && !cut && last.GetState() == tasksv1.TaskState_TASK_STATE_RUNNING {
			cut = true
			time.Sleep(20 * time.Second)
			share(p, "cut", "")
			p.Logf("%s the line is dropped while the task runs", time.Now().Format(time.TimeOnly))
		}
		if last.GetState() == tasksv1.TaskState_TASK_STATE_DONE || last.GetState() == tasksv1.TaskState_TASK_STATE_FAILED {
			break
		}
		if _, err := os.Stat(proofShared + "/give-up"); err == nil {
			break
		}
	}
	look := func() {
		share(p, "look", "")
		p.until("the virtual machine to be looked at", 5*time.Minute, func() bool {
			_, err := os.Stat(proofShared + "/looked")
			return err == nil
		})
	}
	if last.GetState() != tasksv1.TaskState_TASK_STATE_DONE {
		look()
		p.Fatalf("the task did not get done: %v", last)
	}
	look()
	if breakPackage && (!broke || !anyJoinSaid(joins, "packaged-apps"+onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_FAILED.String())) {
		p.Error("the first transfer was never broken, so nothing was sent again")
	}
	if interrupt && !cut {
		p.Error("the task was never seen running, so nothing was interrupted")
	}
	r := p.receipt(task.GetComputerId(), 8*time.Minute)
	p.Logf("%s receipt: ended by %q, files %v", time.Now().Format(time.TimeOnly), r.GetEndedBy(), r.GetFiles())
	if files := p.task(task.GetId()).GetSpec().GetFiles(); files.GetState() != "home" {
		p.Errorf("the computer is gone, and the files are %v", files)
	}
	p.same("what came home", tree(p, copied), tree(p, home))
	p.same("the folder that was sent", before, tree(p, sent))
	p.agree()
}
