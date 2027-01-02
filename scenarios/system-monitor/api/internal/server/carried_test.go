package server

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/proto"
)

type controlPlane struct{ key ed25519.PrivateKey }

func (c controlPlane) Sign(data []byte) []byte { return ed25519.Sign(c.key, data) }

// office is the agent's folder on a computer that joined. With a level, a person
// there set it as a limit.
func office(t *testing.T, level string) (string, controlPlane) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for path, data := range map[string]string{nodestate.ControlPlaneKeyPath(dir): base64.StdEncoding.EncodeToString(public), nodestate.NodeIDPath(dir): "office"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if level != "" {
		if err := nodestate.LimitAccess(dir, level, "me", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return dir, controlPlane{private}
}

// call is one that the agent carries to this app. Without a person, subject is
// the app that asks.
type call struct {
	node, app, path, subject, body string
	at                             time.Time
	// The app itself asks, with no person there.
	unattended bool
	// The proof does not say whether a person or an app asks.
	unsaid bool
}

func (c call) request(t *testing.T, plane controlPlane) *http.Request {
	t.Helper()
	sign := nodecaller.Sign
	if c.unattended {
		sign = nodecaller.SignApp
	}
	signed, err := sign(plane, c.node, c.app, c.path, c.subject, []byte(c.body), c.at)
	if err != nil {
		t.Fatal(err)
	}
	if c.unsaid {
		caller := &channelv1.Caller{}
		if err := proto.Unmarshal(signed.Caller, caller); err != nil {
			t.Fatal(err)
		}
		caller.Kind = channelv1.CallerKind_CALLER_KIND_UNSPECIFIED
		if signed.Caller, err = proto.Marshal(caller); err != nil {
			t.Fatal(err)
		}
		signed.Signature = plane.Sign(nodestate.CallerProof(signed.Caller))
	}
	data, err := proto.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	r := unproven(c.path, c.body)
	r.Header.Set(nodestate.CallerHeader, base64.RawURLEncoding.EncodeToString(data))
	return r
}

// unproven is a carried call that says nothing about who asks.
func unproven(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(body)))
	r.RemoteAddr, r.Host = "127.0.0.1:43121", "127.0.0.1:16914"
	r.Header.Set(nodestate.CarriedHeader, "1")
	return r
}

// answer is what the app read when the call got through, or else the refusal.
func answer(policy *apiAuthPolicy, r *http.Request) (code int, body string) {
	rec := httptest.NewRecorder()
	policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		body = string(got)
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		body = rec.Body.String()
	}
	return rec.Code, body
}

const (
	capacityCalls = "/vrooli.system_monitor.v1.capacity.CapacityService/"
	taskService   = "/vrooli.system_monitor.v1.tasks.TaskService/"
)

// A call from another computer looks local, and most of what this app allows a
// local caller it allows without a sign-in. None of that may reach it.
func TestACallFromAnotherComputerNeedsProof(t *testing.T) {
	dir, plane := office(t, nodestate.LevelFull)
	_, stranger := office(t, "")
	good := call{node: "office", app: "system-monitor", path: capacityCalls + "QueueJob", subject: "person", body: "make it so", at: time.Now()}
	but := func(change func(*call)) *http.Request {
		c := good
		change(&c)
		return c.request(t, plane)
	}
	modes := map[string]*apiAuthPolicy{
		"no sign-in":   {},
		"with one":     authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Scopes: []string{"system-monitor:*"}}),
		"production":   {production: true},
		"never joined": {callers: newCarriedCallers(t.TempDir())},
	}
	for mode, policy := range modes {
		joined := policy.callers == nil
		if joined {
			policy.callers = newCarriedCallers(dir)
		}
		used := good.request(t, plane)
		again := used.Clone(t.Context())
		code, body := answer(policy, used)
		if joined && (code != http.StatusOK || body != good.body) {
			t.Errorf("%s: a proven call got %d and the app read %q", mode, code, body)
		}
		if !joined && code != http.StatusUnauthorized {
			t.Errorf("%s: %d", mode, code)
		}
		again.Body = io.NopCloser(bytes.NewReader([]byte(good.body)))
		changed := good.request(t, plane)
		changed.Body = io.NopCloser(bytes.NewReader([]byte("delete it")))
		own := unproven(good.path, good.body)
		own.Header.Set("Authorization", "Bearer fixture-token")
		forged, agent := good.request(t, plane), good.request(t, plane)
		forged.Header.Set("X-Agent-Identity-Token", "forged")
		agent = agent.WithContext(provenance.NewContext(agent.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run"}))
		for name, r := range map[string]*http.Request{
			"no proof":                    unproven(good.path, good.body),
			"no proof, only looking":      unproven(capacityCalls+"GetCapacityQueue", ""),
			"no proof, planning":          unproven(taskService+"PlanTask", ""),
			"no proof, the owner's page":  unproven("/api/v1/owner/alerts", ""),
			"a sign-in of this computer":  own,
			"another computer":            but(func(c *call) { c.node = "laptop" }),
			"another app":                 but(func(c *call) { c.app = "compute-manager" }),
			"other content":               changed,
			"a second time":               again,
			"too old":                     but(func(c *call) { c.at = c.at.Add(-time.Hour) }),
			"signed by somebody else":     good.request(t, stranger),
			"with a forged agent":         forged,
			"an agent of this computer":   agent,
			"nobody named in a good call": but(func(c *call) { c.subject = "" }),
			"neither a person nor an app": but(func(c *call) { c.unsaid = true }),
		} {
			if code, _ := answer(policy, r); code != http.StatusUnauthorized {
				t.Errorf("%s, %s: %d", mode, name, code)
			}
		}
	}
}

// The limit of this computer decides, never what the other side says it may do.
func TestTheLimitOfThisComputerDecides(t *testing.T) {
	// The person has the name of the app, and gets nothing by it.
	const person, app = "system-monitor", "app:system-monitor"
	const looks, operates, full = nodestate.LevelLook, nodestate.LevelOperate, nodestate.LevelFull
	for _, c := range []struct {
		name, path, subject string
		// lowest is the first level that is enough. "never" is none.
		lowest string
	}{
		{"see the room", capacityCalls + "CheckJobFit", person, looks},
		{"see the queue and results", capacityCalls + "GetCapacityQueue", person, looks},
		{"see the tasks", taskService + "ListTasks", person, looks},
		{"see the readings", "/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics", person, looks},
		{"queue a ready-made kind", capacityCalls + "QueueKindJob", person, operates},
		{"stop a task", capacityCalls + "ControlJob", person, operates},
		{"queue a typed command", capacityCalls + "QueueJob", person, full},
		{"run a script with its own text", "/vrooli.system_monitor.v1.scripts.ScriptsService/ExecuteScript", person, full},
		{"change the settings", "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", person, full},
		{"plan a task from there", taskService + "PlanTask", person, full},
		{"see prices with the owner's session", taskService + "FindPlaces", person, full},
		{"reach the app behind this one", "/vrooli.compute_manager.v1.rental.RentalService/ApplyChange", person, "never"},
		{"look at the app behind this one", "/vrooli.compute_manager.v1.computers.ComputersService/ListComputers", person, "never"},
		{"sign in", "/api/v1/auth/session", person, "never"},

		{"park a computer from there", taskService + "RestTasks", person, "never"},
		{"the app sees which kinds there are", taskService + "ListKinds", app, looks},
		{"the app sees the room", capacityCalls + "CheckJobFit", app, looks},
		{"the app reads results", capacityCalls + "GetCapacityQueue", app, looks},
		{"the app queues a kind", capacityCalls + "QueueKindJob", app, operates},
		{"the app stops a task", capacityCalls + "ControlJob", app, operates},
		{"the app queues a typed command", capacityCalls + "QueueJob", app, full},
		{"the app lists tasks", taskService + "ListTasks", app, "never"},
		{"the app plans", taskService + "PlanTask", app, "never"},
		{"the app changes the limits", capacityCalls + "SetCapacityPolicy", app, "never"},
		{"the app reads the logs", "/vrooli.system_monitor.v1.logs.LogsService/QueryLogs", app, "never"},
		{"another app sees the room", capacityCalls + "CheckJobFit", "app:compute-manager", "never"},
	} {
		enough := false
		for _, level := range []string{looks, operates, full} {
			enough = enough || level == c.lowest
			dir, plane := office(t, level)
			want := http.StatusForbidden
			if enough {
				want = http.StatusOK
			}
			policy := &apiAuthPolicy{callers: newCarriedCallers(dir)}
			subject, unattended := strings.CutPrefix(c.subject, "app:")
			r := call{node: "office", app: "system-monitor", path: c.path, subject: subject, at: time.Now(), unattended: unattended}.request(t, plane)
			code, said := answer(policy, r)
			if code != want {
				t.Errorf("%s with level %q: %d, want %d", c.name, level, code, want)
			}
			// A person on the other side has to learn what stops them.
			if !enough && c.lowest != "never" && (!strings.Contains(said, c.lowest) || !strings.Contains(said, "limited")) {
				t.Errorf("%s with level %q does not say what is missing: %s", c.name, level, said)
			}
		}
	}
}

// Joining is the yes to everything, so nothing has to be agreed to first. An app
// still gets only what it needs for its tasks.
func TestWithoutALimitTheOtherComputerMayDoItAll(t *testing.T) {
	dir, plane := office(t, "")
	policy := &apiAuthPolicy{callers: newCarriedCallers(dir)}
	for name, c := range map[string]struct {
		call
		queues, plans int
	}{
		"a person":                 {call{}, http.StatusOK, http.StatusOK},
		"the app":                  {call{unattended: true}, http.StatusOK, http.StatusForbidden},
		"nobody says which it was": {call{unsaid: true}, http.StatusUnauthorized, http.StatusUnauthorized},
	} {
		for path, want := range map[string]int{capacityCalls + "QueueJob": c.queues, taskService + "PlanTask": c.plans} {
			asked := c.call
			asked.node, asked.app, asked.path, asked.subject, asked.at = "office", "system-monitor", path, "system-monitor", time.Now()
			if code, said := answer(policy, asked.request(t, plane)); code != want {
				t.Errorf("%s, %s: %d, want %d: %s", name, path, code, want, said)
			}
		}
	}
}

// The app that runs has to know the agent's folder, or it refuses everybody.
func TestTheRunningAppKnowsTheAgentsFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("LOCALAPPDATA", "")
	from, plane := office(t, nodestate.LevelOperate)
	if err := os.CopyFS(agentStateDir(), os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	r := call{node: "office", app: "system-monitor", path: capacityCalls + "ControlJob", subject: "person", at: time.Now()}.request(t, plane)
	if code, _ := answer(newAPIAuthPolicy(nil, nil), r); code != http.StatusOK {
		t.Errorf("%d", code)
	}
}
