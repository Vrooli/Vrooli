package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/engine"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	setupService    = "/vrooli.vrooli_onboarding.v1.setup.SetupService/"
	firstJobService = "/vrooli.vrooli_onboarding.v1.firstjob.FirstJobService/"
)

type fakeClock struct {
	mu   sync.Mutex
	jobs map[string]controlplane.Job
}

func (c *fakeClock) Jobs(context.Context) ([]controlplane.JobStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var list []controlplane.JobStatus
	for id, job := range c.jobs {
		list = append(list, controlplane.JobStatus{ID: id, Job: job})
	}
	return list, nil
}

func (c *fakeClock) SaveJob(_ context.Context, id string, job controlplane.Job) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.jobs[id] = job
	return nil
}

func (c *fakeClock) RemoveJob(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.jobs, id)
	return nil
}

// ruleKeeper records everything the door does, and really sets rules.
type ruleKeeper struct{ *fakecomputer.Door }

func (ruleKeeper) SetRule(ctx context.Context, rule, value string) error {
	return engine.ControlPlane{}.SetRule(ctx, rule, value)
}

// setupFixture is the library's small computer, with a clock and no other app
// running. Nothing in it reads this computer.
func setupFixture(t *testing.T) (*Server, *fakeClock) {
	t.Helper()
	clock := &fakeClock{jobs: map[string]controlplane.Job{}}
	address, helpers, open, command := wiring.NeighbourAddress, wiring.Helpers, wiring.OpenClock, doors.Command
	wiring.NeighbourAddress = func(context.Context, string) (string, error) { return "", errors.New("it does not run") }
	wiring.Helpers = func(context.Context) []setup.Helper { return nil }
	wiring.OpenClock = func() firstjob.Clock { return clock }
	doors.Command = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "echo", `{"status":"running"}`)
	}
	t.Cleanup(func() {
		wiring.NeighbourAddress, wiring.Helpers, wiring.OpenClock, doors.Command = address, helpers, open, command
	})
	server, door := libraryFixture(t)
	engine.ExecutorHere = ruleKeeper{door}
	return server, clock
}

func ask[T proto.Message](t *testing.T, server *Server, procedure string, request proto.Message, answer T) (int, T) {
	t.Helper()
	body, err := protojson.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return askRaw(t, server, procedure, string(body), answer)
}

func askRaw[T proto.Message](t *testing.T, server *Server, procedure, body string, answer T) (int, T) {
	t.Helper()
	w := fakecomputer.Do(t, server, http.MethodPost, procedure, body)
	if w.Code != http.StatusOK {
		t.Logf("%s answered %d: %s", procedure, w.Code, w.Body.String())
	} else if err := protojson.Unmarshal(w.Body.Bytes(), answer); err != nil {
		t.Fatal(err)
	}
	return w.Code, answer
}

func planSetup(t *testing.T, server *Server, asked *setupv1.Setup) *libraryv1.PlanChangeResponse {
	t.Helper()
	code, plan := ask(t, server, setupService+"PlanSetup", &setupv1.PlanSetupRequest{Target: "local", Setup: asked}, &libraryv1.PlanChangeResponse{})
	if code != http.StatusOK {
		t.Fatalf("PlanSetup = %d", code)
	}
	return plan
}

func readSetup(t *testing.T, server *Server) *setupv1.GetSetupResponse {
	t.Helper()
	code, now := ask(t, server, setupService+"GetSetup", &setupv1.GetSetupRequest{Target: "local"}, &setupv1.GetSetupResponse{})
	if code != http.StatusOK {
		t.Fatalf("GetSetup = %d", code)
	}
	return now
}

// A setup is planned, said yes to, and read back. Planned once more it changes
// nothing.
func TestASetupIsMadeAndExportsItself(t *testing.T) {
	server, clock := setupFixture(t)
	if now := readSetup(t, server); now.GetStanding() != setupv1.SetupStanding_SETUP_STANDING_NEW {
		t.Errorf("a new computer is %s", now.GetStanding())
	}
	plan := planSetup(t, server, &setupv1.Setup{
		Apps:  []*setupv1.AppChoice{{AppId: "writer", Mode: libraryv1.Mode_MODE_ALWAYS_ON}},
		Rules: map[string]string{"updates": "sundays"},
	})
	if len(plan.GetBlockers()) != 0 || len(clock.jobs) != 0 {
		t.Fatalf("the plan is %v and the clock has %v", plan, clock.jobs)
	}
	change := fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, plan, "setup"))
	for _, step := range change.GetSteps() {
		if step.GetState() != libraryv1.StepState_STEP_STATE_DONE {
			t.Fatalf("not done: %v", step)
		}
	}
	if job := clock.jobs["app-updates"]; !job.On || job.Schedule.At != "04:00" {
		t.Errorf("the clock has %v", clock.jobs)
	}
	now := readSetup(t, server)
	if now.GetStanding() != setupv1.SetupStanding_SETUP_STANDING_SET_UP {
		t.Errorf("it is %s", now.GetStanding())
	}
	_, exported := ask(t, server, setupService+"ExportSetup", &setupv1.ExportSetupRequest{Target: "local"}, &setupv1.ExportSetupResponse{})
	if len(exported.GetSetup().GetApps()) == 0 || exported.GetSetup().GetRules()["updates"] != "sundays" {
		t.Fatalf("the export is %v", exported)
	}
	if again := planSetup(t, server, exported.GetSetup()); len(again.GetChanges()) != 0 || len(again.GetBlockers()) != 0 {
		t.Errorf("the same setup changes %v, in the way %v", again.GetChanges(), again.GetBlockers())
	}
	// The way back of a rule is a wish, as for an app.
	if len(change.GetUndo()) == 0 {
		t.Error("there is no way back")
	}
}

// A screen, a file in the terminal and an agent write the same setup in their own
// way. The person says yes to the same thing.
func TestTheSameSetupGivesTheSameDigest(t *testing.T) {
	server, _ := setupFixture(t)
	digests := map[string]bool{}
	for sender, body := range map[string]string{
		"screen": `{"target":"local","setup":{"apps":[{"appId":"writer","mode":"MODE_ALWAYS_ON"},{"appId":"speller","mode":"MODE_WHEN_NEEDED"}],"rules":{"updates":"nightly"}}}`,
		"file":   `{"target":"local","setup":{"rules":{"updates":"nightly"},"apps":[{"app_id":"speller"},{"app_id":"writer","mode":"MODE_ALWAYS_ON"}]}}`,
		"agent":  `{"setup":{"wants":[],"apps":[{"mode":1,"appId":"writer"},{"mode":2,"appId":"speller"}],"rules":{"updates":"nightly"}},"target":"local"}`,
	} {
		code, plan := askRaw(t, server, setupService+"PlanSetup", body, &libraryv1.PlanChangeResponse{})
		if code != http.StatusOK || plan.GetPlanDigest() == "" || len(plan.GetChanges()) == 0 {
			t.Fatalf("%s: %d, %v", sender, code, plan)
		}
		digests[plan.GetPlanDigest()] = true
	}
	if len(digests) != 1 {
		t.Errorf("%d digests for one setup", len(digests))
	}
}

func TestAlertsGoToThePersonWhoSaysSo(t *testing.T) {
	server, _ := setupFixture(t)
	var me string
	for _, rule := range append(readSetup(t, server).GetRules(), readSetup(t, server).GetMoreRules()...) {
		if rule.GetId() == "alerts" {
			for _, choice := range rule.GetChoices() {
				if choice.GetLabel() == "me" {
					me = choice.GetValue()
				}
			}
		}
	}
	if me == "" {
		t.Fatal("I cannot choose myself")
	}
	fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, planSetup(t, server, &setupv1.Setup{Rules: map[string]string{"alerts": me}}), "me"))
	if stored, err := wiring.StoredRecipient(context.Background()); err != nil || stored != me {
		t.Errorf("stored %q, %v", stored, err)
	}
	fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, planSetup(t, server, &setupv1.Setup{Rules: map[string]string{"alerts": "owner"}}), "owner"))
	if stored, err := wiring.StoredRecipient(context.Background()); err != nil || stored != "" {
		t.Errorf("stored %q, %v", stored, err)
	}
}

func TestRulesOfAppsThatDoNotRunAreLeftOut(t *testing.T) {
	server, _ := setupFixture(t)
	now := readSetup(t, server)
	for _, rule := range append(now.GetRules(), now.GetMoreRules()...) {
		switch rule.GetId() {
		case "copy", "quiet", "work":
			t.Errorf("%s is shown, and nobody follows it", rule.GetId())
		}
	}
	code, recovery := ask(t, server, setupService+"GetRecovery", &setupv1.GetRecoveryRequest{Target: "local"}, &setupv1.GetRecoveryResponse{})
	if code != http.StatusOK || recovery.GetAvailable() || recovery.GetTrouble() == "" {
		t.Errorf("%d, %v", code, recovery)
	}
	if code, _ := ask(t, server, setupService+"StartPracticeRestore", &setupv1.StartPracticeRestoreRequest{Target: "local"}, &setupv1.StartPracticeRestoreResponse{}); code != http.StatusServiceUnavailable {
		t.Errorf("a practice without its app gives %d", code)
	}
}

func TestLeavingReadsWhatWasWrittenDown(t *testing.T) {
	server, _ := setupFixture(t)
	// The leaving planner reads the repository contract from this checkout.
	t.Setenv("VROOLI_ROOT", testutil.Checkout())
	home := os.Getenv("HOME")
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	entry := func(kind, path string, more map[string]any) map[string]any {
		one := map[string]any{"scope": "runtime", "kind": kind, "path": path, "prefix": filepath.Dir(path)}
		for key, value := range more {
			one[key] = value
		}
		return one
	}
	put := func(name, before, action string) map[string]any {
		return entry("package", name, map[string]any{"provenance": map[string]any{"package_manager": "apt", "package_name": name, "observed_before": before, "action": action, "attributable": true}})
	}
	record, err := json.Marshal(map[string]any{"version": 2, "prefix": filepath.Join(home, ".vrooli"), "entries": []any{
		entry("binary", filepath.Join(home, ".vrooli", "bin", "vrooli"), nil), put("jq", "absent", "installed"), put("curl", "present", "adopted"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(home, ".vrooli", "state", "install-record.json"), string(record))
	code, answer := ask(t, server, setupService+"GetLeaving", &setupv1.GetLeavingRequest{Target: "local"}, &setupv1.GetLeavingResponse{})
	if code != http.StatusOK {
		t.Fatalf("GetLeaving = %d", code)
	}
	goes, stays := protojson.Format(&setupv1.GetLeavingResponse{Goes: answer.GetGoes()}), protojson.Format(&setupv1.GetLeavingResponse{Stays: answer.GetStays()})
	if !strings.Contains(goes, "jq") || strings.Contains(goes, "curl") || !strings.Contains(goes, "1 program") || !strings.Contains(stays, "curl") {
		t.Errorf("goes %s\nstays %s", goes, stays)
	}
	if !strings.HasPrefix(answer.GetCommand(), "vrooli uninstall --plan ") {
		t.Errorf("the line is %q", answer.GetCommand())
	}
}

func TestAFirstJobSaysWhatIsMissing(t *testing.T) {
	server, clock := setupFixture(t)
	project := filepath.Join(os.Getenv("HOME"), "sums")
	testutil.Write(t, filepath.Join(project, ".git", "HEAD"), "ref: refs/heads/main")
	testutil.Write(t, filepath.Join(project, "go.mod"), "module sums")
	code, form := ask(t, server, firstJobService+"GetJobForm", &firstjobv1.GetJobFormRequest{Target: "local", AppId: "web-console"}, &firstjobv1.GetJobFormResponse{})
	if code != http.StatusOK || form.GetJobId() == "" || len(form.GetBlockers()) == 0 {
		t.Fatalf("%d, %v", code, form)
	}
	start := func(choices map[string]string) int {
		code, _ := ask(t, server, firstJobService+"StartJob", &firstjobv1.StartJobRequest{Target: "local", JobId: form.GetJobId(), Choices: choices, IdempotencyKey: "one"}, &firstjobv1.StartJobResponse{})
		return code
	}
	if code := start(map[string]string{"project": "sums"}); code != http.StatusBadRequest {
		t.Errorf("a job without its apps gives %d", code)
	}
	if code := start(map[string]string{"project": "../x"}); code != http.StatusBadRequest {
		t.Errorf("a folder outside gives %d", code)
	}
	if code, _ := ask(t, server, firstJobService+"GetJobRun", &firstjobv1.GetJobRunRequest{Target: "local", RunId: "20261225T120000-0123456789ab"}, &firstjobv1.GetJobRunResponse{}); code != http.StatusNotFound {
		t.Errorf("an unknown run gives %d", code)
	}
	code, saved := ask(t, server, firstJobService+"SaveRepeat", &firstjobv1.SaveRepeatRequest{Target: "local", JobId: form.GetJobId(), Choices: map[string]string{"project": "sums", "what": "tell"}, At: "02:00", On: true}, &firstjobv1.SaveRepeatResponse{})
	if code != http.StatusOK || len(clock.jobs) != 1 {
		t.Fatalf("a repeat gives %d, %v", code, clock.jobs)
	}
	job := clock.jobs[saved.GetRepeat().GetId()]
	if err := (operatorstate.ClockTimes{At: job.Schedule.At}).Validate(); err != nil {
		t.Error(err)
	}
}

// What the clock runs must be a command the terminal really has.
func TestTheClocksCommandsAreInTheManifest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "cli", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Groups []struct {
			Name     string `json:"name"`
			Commands []struct {
				Name string `json:"name"`
			} `json:"commands"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			known[group.Name+" "+command.Name] = true
		}
	}
	for _, line := range [][]string{setup.WordsFor("updates").Job.Command, firstjob.ClockCommand()} {
		if words := strings.Join(line, " "); !known[words] {
			t.Errorf("the terminal does not have %q", words)
		}
	}
}

func TestLeavingPlansConfirmsRefusesStaleAndProtectsDesktop(t *testing.T) {
	server, _ := setupFixture(t)
	t.Setenv("VROOLI_ROOT", testutil.Checkout())
	home := os.Getenv("HOME")
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("XDG_STATE_HOME", "")
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		t.Fatal(err)
	}
	owned := filepath.Join(home, "owned", "file.txt")
	testutil.Write(t, owned, "owned by vrooli")
	work := filepath.Join(home, ".vrooli", "apps", "made.txt")
	testutil.Write(t, work, "customer work")
	record, err := json.Marshal(map[string]any{"version": 2, "prefix": filepath.Join(home, ".vrooli"), "entries": []any{
		map[string]any{"scope": "runtime", "kind": "file", "path": owned, "prefix": filepath.Dir(owned)},
		map[string]any{"scope": "runtime", "kind": "directory", "path": filepath.Dir(work), "prefix": filepath.Join(home, ".vrooli")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(home, ".vrooli", "state", "install-record.json"), string(record))
	code, plan := ask(t, server, setupService+"PlanLeaving", &setupv1.PlanLeavingRequest{Target: "local", Scope: "runtime", KeepData: true}, &setupv1.PlanLeavingResponse{})
	if code != http.StatusOK || plan.GetPlanId() == "" || plan.GetReviewVersion() == "" || plan.GetHostname() != hostname {
		t.Fatalf("PlanLeaving = %d, %v", code, plan)
	}
	if !strings.Contains(plan.GetApplyCommand(), "--keep-data") || !strings.Contains(plan.GetApplyCommand(), "--break-glass-token-stdin") || plan.GetReclaimableBytes() == 0 || plan.GetRetainedBytes() == 0 {
		t.Fatalf("plan command/bytes = %v", plan)
	}
	if len(plan.GetStays()) == 0 || len(plan.GetRecovery()) == 0 || len(plan.GetReinstall()) == 0 {
		t.Fatalf("plan guidance = %v", plan)
	}
	// Wrong computer name is refused.
	bad := &setupv1.ConfirmLeavingRequest{Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: "not-this-computer", KeepData: true}
	if code, _ := ask(t, server, setupService+"ConfirmLeaving", bad, &setupv1.ConfirmLeavingResponse{}); code != http.StatusBadRequest {
		t.Fatalf("wrong confirm name = %d", code)
	}
	good := &setupv1.ConfirmLeavingRequest{Target: "local", PlanId: plan.GetPlanId(), ReviewVersion: plan.GetReviewVersion(), ConfirmName: hostname, KeepData: true}
	code, confirm := ask(t, server, setupService+"ConfirmLeaving", good, &setupv1.ConfirmLeavingResponse{})
	if code != http.StatusOK || confirm.GetRecheck() == "" || !strings.Contains(confirm.GetApplyCommand(), "--keep-data") {
		t.Fatalf("ConfirmLeaving = %d, %v", code, confirm)
	}
	// A changed file makes the reviewed plan stale.
	if err := os.WriteFile(owned, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := ask(t, server, setupService+"ConfirmLeaving", good, &setupv1.ConfirmLeavingResponse{}); code != http.StatusBadRequest {
		t.Fatalf("stale confirm = %d", code)
	}
	// A packaged desktop app owns its own removal and gets no platform plan.
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", t.TempDir())
	code, desktop := ask(t, server, setupService+"PlanLeaving", &setupv1.PlanLeavingRequest{Target: "local"}, &setupv1.PlanLeavingResponse{})
	if code != http.StatusOK || !desktop.GetDesktopOnly() || desktop.GetBlocked() == "" || desktop.GetPlanId() != "" || desktop.GetApplyCommand() != "" {
		t.Fatalf("desktop PlanLeaving = %d, %v", code, desktop)
	}
	if code, _ := ask(t, server, setupService+"ConfirmLeaving", &setupv1.ConfirmLeavingRequest{Target: "local", PlanId: "none", ReviewVersion: "none", ConfirmName: hostname}, &setupv1.ConfirmLeavingResponse{}); code != http.StatusBadRequest {
		t.Fatalf("desktop ConfirmLeaving = %d", code)
	}
}
