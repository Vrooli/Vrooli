//go:build linux

package resources

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// Verify the installed pair using two private children of this test. No
// resource process or system scope is started or signaled.
func TestResidentRefreshRequiresOneExactPair(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{true: "parent", false: "control"}[legacy], func(t *testing.T) {
			const name = "reranker"
			dir := t.TempDir()
			owner := residentOwner{dir: dir, manifest: ResourceManifest{Name: name}}
			net := &activityEdgeNamespace{SocketPath: filepath.Join(dir, "upstream.sock"), UpstreamPort: 8081}
			bin := filepath.Join(dir, "resource-"+name)
			copyExecutable(t, os.Args[0], bin)
			parent := os.Getpid()
			launch := func(companion string, extra ...string) cliutil.ProcessBinding {
				c := ResourceCompanion{Name: companion, Command: "resource-" + name, Required: true, Args: []string{"-test.run=^TestCompanionHelperProcess$", "--", companion}}
				owner.manifest.Companions = append(owner.manifest.Companions, c)
				args := companionLaunchArgs(name, c, dir, parent)
				if legacy && companion == "activity-edge" {
					args = append(c.Args, "--parent-pid", strconv.Itoa(parent))
				}
				cmd := exec.Command(bin, append(args, extra...)...)
				cmd.Env = append(os.Environ(), companionHelperEnv+"=1")
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
				b, err := cliutil.ObserveProcessBinding(cmd.Process.Pid)
				if err != nil {
					t.Fatal(err)
				}
				for _, suffix := range []string{".pid", ".state"} {
					if err := os.WriteFile(filepath.Join(dir, companion+suffix), []byte(strconv.Itoa(b.PID)), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return b
			}
			p := activityedge.ResidentPlacement{Resource: name, Owner: cliutil.ProcessBinding{PID: parent}}
			p.Edge = launch("activity-edge")
			p.Bridge = launch("upstream-bridge", "--socket", net.SocketPath, "--upstream", "127.0.0.1:8081", "--peer-pid", strconv.Itoa(p.Edge.PID))
			pair, err := owner.verifyPair(p, net, bin)
			if err != nil || pair.legacy != legacy || pair.refresh != legacy {
				t.Fatalf("original pair %+v %v", pair, err)
			}
			copyExecutable(t, os.Args[0], bin+".next")
			if err := os.Rename(bin+".next", bin); err != nil {
				t.Fatal(err)
			}
			if pair, err = owner.verifyPair(p, net, bin); err != nil || !pair.refresh {
				t.Fatalf("stale pair %+v %v", pair, err)
			}
			net.UpstreamPort++
			if _, err = owner.verifyPair(p, net, bin); err == nil {
				t.Fatal("wrong upstream accepted")
			}
			net.UpstreamPort--
			owner.manifest.Companions = append(owner.manifest.Companions, owner.manifest.Companions[0])
			if _, err = owner.verifyPair(p, net, bin); err == nil {
				t.Fatal("ambiguous edge accepted")
			}
			owner.manifest.Companions = owner.manifest.Companions[:2]
			if err := os.Remove(filepath.Join(dir, "upstream-bridge.state")); err != nil {
				t.Fatal(err)
			}
			if _, err = owner.verifyPair(p, net, bin); err == nil {
				t.Fatal("untracked bridge accepted")
			}
		})
	}
}

func TestResidentRefreshRejectsFlattenedArguments(t *testing.T) {
	bin, edge := startCompanionHelper(t, "activity-edge --parent-pid", "28")
	if activityEdgeProcessMatches(edge.Process.Pid, bin, []string{"-test.run=^TestCompanionHelperProcess$", "--", "activity-edge", "--parent-pid", "28"}) {
		t.Fatal("a single argument masqueraded as two")
	}
}

func TestResidentCheckDoesNotCreatePrivateNetwork(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	m, err := manifestpkg.Load(defaultResourceManifestPath("../..", "speaker-verification"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readActivityEdgeNamespace(m); err == nil {
		t.Fatal("unverified direct launch accepted")
	}
	if _, err = os.Stat(filepath.Join(os.TempDir(), "vru-"+m.Name)); !os.IsNotExist(err) {
		t.Fatal("check created an upstream directory")
	}
}

func TestResidentPreviewSeparatesLiveVerificationFromReplacement(t *testing.T) {
	peer, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	p := activityedge.ResidentPlacement{Resource: "reranker", Edge: peer, Owner: peer, Bridge: peer}
	for _, tc := range []struct {
		name, action               string
		code                       int
		changed, verified, wantErr bool
	}{
		{"verified but older", "would_refresh", 200, false, true, false},
		{"different worker", "would_refresh", 200, true, false, false},
		{"legacy", "would_refresh", 404, false, false, false},
		{"write only", "would_refresh", 405, false, false, false},
		{"required", "current", 404, false, false, true},
		{"unhealthy", "would_refresh", 503, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "resident-status-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			socket := filepath.Join(dir, "edge")
			l, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/resident" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				actual := p
				if tc.changed {
					actual.Owner.PID++
				}
				w.WriteHeader(tc.code)
				if tc.code == 200 {
					_ = json.NewEncoder(w).Encode(activityedge.ResidentStatus{Resource: p.Resource, Mode: "owner", Verified: true, Placement: &actual, PendingIdle: true})
				}
			})}
			go func() { _ = s.Serve(l) }()
			t.Cleanup(func() { _ = s.Close() })
			result := ResidentReconciliation{Action: tc.action}
			err = result.inspect(t.Context(), socket, p)
			if (err != nil) != tc.wantErr || result.Verified != tc.verified || result.Action != tc.action || (tc.verified && !result.PendingIdle) {
				t.Fatalf("preview %+v, %v", result, err)
			}
		})
	}
}
