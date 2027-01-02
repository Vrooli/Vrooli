package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

const launchUsage = "treasury rail tempo-launch [--preview | --resume TASK_ID | --grant-owner-scopes]"
const tempoProfile = "treasury/tempo-operator"

// A completion condition selects native Codex instead of a transcript-only terminal.
const readinessUntil = "Run treasury rail tempo-status --json and treasury mandate list --json directly in the local shell. Never use SSH. Complete after reporting results or exact local errors for both. Missing permissions, budget, session or mandates count as completed diagnosis. No payment, approvals, configuration changes or follow-up launches."
const launchPrompt = "You are already on swarminator. Use the local shell only. Never use SSH. First execute both local commands independently even if one fails: treasury rail tempo-status --json and treasury mandate list --json. Consult scenarios/treasury/docs/guides/openrouter-tempo.md locally if needed. Report the run ID, eligibility, and the next operator step. Report treasury_run.run_id from the JSON and distinguish session_missing from owner_missing. Finish after reporting the results or the precise read failure. Do not open a background shell, relaunch or request a continuation. Do not pay, request grants, change configuration, expose credentials or move funds."

var launchID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

type managerCall func(...string) ([]byte, error)
type profileReceipt struct {
	Key    string `json:"profile_key"`
	ID     string `json:"profile_id"`
	Hash   string `json:"source_hash"`
	Status string `json:"status"`
}

func tempoLaunch(args []string) error {
	return launchTempo(args, nil)
}

func launchTempo(args []string, trial *commission) error {
	grant := len(args) == 1 && args[0] == "--grant-owner-scopes"
	preview := len(args) == 1 && args[0] == "--preview"
	task := ""
	if len(args) == 2 && args[0] == "--resume" && launchID.MatchString(args[1]) {
		task = args[1]
	} else if !preview && !grant && len(args) != 0 {
		return errors.New(launchUsage)
	}
	timeout := 3 * time.Minute
	if trial != nil {
		timeout = 45 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if !preview && cliutil.ConfirmLocalOwnerEligible(ctx) != nil {
		return errors.New("run treasury rail tempo-launch from your own terminal on swarminator, outside any agent session")
	}
	if trial != nil {
		fmt.Fprintln(os.Stderr, "Launching native Codex with full host and network access and no command prompts. Review the exact sample before granting access.")
	} else if !preview {
		fmt.Fprintln(os.Stderr, "Treasury readiness uses native Codex with full host and network access, without command prompts. No payment requested.")
	}
	checkScopes := func() error {
		auth := func(args ...string) ([]byte, error) {
			argv := append([]string{"auth"}, args...)
			// Reading this account's scopes needs no password. Changing them
			// does, so the person types it to the authenticator on this terminal.
			proof := "--local-owner"
			if args[0] == "grant-scope" {
				proof = "--sign-in"
			}
			cmd := exec.CommandContext(ctx, "scenario-authenticator", append(argv, proof, "--json")...)
			if proof == "--sign-in" {
				cmd.Stdin = os.Stdin
			}
			cmd.Stderr = os.Stderr
			raw, err := cmd.Output()
			if trial != nil && err == nil {
				var principal struct {
					ID    string `json:"principal_id"`
					Camel string `json:"principalId"`
				}
				if json.Unmarshal(raw, &principal) == nil {
					trial.owner = principal.ID
					if trial.owner == "" {
						trial.owner = principal.Camel
					}
				}
			}
			return raw, err
		}
		return ensureTempoScopes(auth, grant)
	}
	call := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "agent-manager", append(args, "--json")...)
		if len(args) < 2 || args[0] != "run" || args[1] != "create" {
			cmd.Stderr = os.Stderr
			return cmd.Output()
		}
		var diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		raw, err := cmd.Output()
		if err != nil && roleTimeout.Match(bytes.TrimSpace(diagnostic.Bytes())) {
			return nil, errRoleTimeout
		}
		_, _ = os.Stderr.Write(diagnostic.Bytes())
		return raw, err
	}
	result, err := launchConfigured(call, preview, task, cliutil.ResolveRepoRoot(), checkScopes, trial)
	if err != nil {
		return err
	}
	fmt.Println(result)
	return nil
}

func launchProfile(call managerCall, preview, owner bool) (profileReceipt, error) {
	args := []string{"declarations", "plan", "--scenario", "treasury"}
	if !preview {
		args[1] = "reconcile-scenario"
	}
	if owner {
		args = append(args, "--local-owner")
	}
	b, err := call(args...)
	var response struct {
		Scenario  string
		Dry       bool              `json:"dry_run"`
		Profiles  []profileReceipt  `json:"profile_results"`
		Workflows []json.RawMessage `json:"workflow_results"`
	}
	if err != nil || json.Unmarshal(b, &response) != nil || response.Scenario != "treasury" || response.Dry != preview || len(response.Profiles) != 1 || len(response.Workflows) != 0 {
		return profileReceipt{}, fmt.Errorf("cannot confirm Treasury profile declaration during %s", args[1])
	}
	p := response.Profiles[0]
	if p.Key != tempoProfile || p.Hash == "" || !launchID.MatchString(p.ID) || !slices.Contains([]string{"PROFILE_RECONCILE_STATUS_CREATED", "PROFILE_RECONCILE_STATUS_UPDATED", "PROFILE_RECONCILE_STATUS_UNCHANGED"}, p.Status) {
		return profileReceipt{}, errors.New("Treasury profile missing or locally modified. Inspect agent-manager declarations plan --scenario treasury")
	}
	return p, nil
}

func launchRun(call managerCall, preview bool, task, root string, checkScopes func() error) (string, error) {
	return launchConfigured(call, preview, task, root, checkScopes, nil)
}
func launchConfigured(call managerCall, preview bool, task, root string, checkScopes func() error, trial *commission) (string, error) {
	// Planning admits an identified agent, but anonymous terminal requests get 401.
	owner := !preview || !cliutil.DetectIdentity().IsIdentityPresent()
	plan, err := launchProfile(call, true, owner)
	if err != nil {
		return "", err
	}
	if root == "" {
		return "", errors.New("Vrooli repository root unavailable")
	}
	if plan.Status != "PROFILE_RECONCILE_STATUS_CREATED" {
		if err := checkExistingReadiness(call, plan.ID); err != nil {
			return "", err
		}
	}
	task, err = pendingReadiness(call, root, task)
	if err != nil {
		return "", err
	}
	if trial != nil && task != "" {
		return "", errors.New("resolve the pending readiness task before commissioning a trial")
	}
	if preview {
		action := "create a new readiness task"
		if task != "" {
			action = "resume queued task " + task + " with its existing retry key"
		}
		return "Validated treasury/tempo-operator. A local owner launch will " + action + " and request treasury:read and treasury:write for native Codex with full host and network access and no per-command prompts. No payment or grant request.", nil
	}
	p := plan
	if plan.Status != "PROFILE_RECONCILE_STATUS_UNCHANGED" {
		p, err = launchProfile(call, false, true)
		if err != nil {
			return "", err
		}
	}
	if p.Hash != plan.Hash {
		return "", errors.New("Treasury declaration changed during setup")
	}
	b, err := call("profile", "get", p.ID)
	var live struct {
		Profile struct {
			ID         string
			SourceHash string `json:"source_hash"`
			Network    string `json:"network_access"`
			Sandbox    struct {
				Mode    string `json:"mode"`
				Network string `json:"network_mode"`
			} `json:"sandbox_config"`
			Key    string   `json:"profile_key"`
			Owner  string   `json:"owner_scenario"`
			Scopes []string `json:"declared_scopes"`
		}
	}
	if err != nil || json.Unmarshal(b, &live) != nil || live.Profile.ID != p.ID || live.Profile.Owner != "treasury" || live.Profile.Key != tempoProfile || !slices.Equal(live.Profile.Scopes, []string{"treasury:read", "treasury:write"}) {
		return "", errors.New("installed Treasury profile failed scope or ownership verification")
	}
	if live.Profile.SourceHash != p.Hash || live.Profile.Network != "NETWORK_ACCESS_FULL" || live.Profile.Sandbox.Network != "NETWORK_ACCESS_FULL" || live.Profile.Sandbox.Mode != "SANDBOX_MODE_OFF" {
		return "", errors.New("Treasury native launch controls or source revision do not match the reconciled profile. No task submitted")
	}
	// Do not change persistent account scopes before validating the profile
	// and checking for previous submissions.
	if err := checkScopes(); err != nil {
		return "", err
	}
	title, prompt, until, prefix := readinessTitle, launchPrompt, readinessUntil, "tempo-readiness-"
	if trial != nil {
		if err := trial.prepare(); err != nil {
			return "", err
		}
		title, prompt, until, prefix = "Review a single Tempo sample", trial.prompt(), trial.prompt(), "tempo-trial-"
	}
	if task == "" {
		b, err = call("task", "create", "--local-owner", "--title", title, "--description", prompt, "--project-root", root, "--scope-path", readinessScope)
		var created struct{ Task struct{ ID string } }
		if err != nil || json.Unmarshal(b, &created) != nil || !launchID.MatchString(created.Task.ID) {
			return "", errors.New("task creation unconfirmed. Check agent-manager task list before retrying")
		}
		task = created.Task.ID
	}
	submit := func() ([]byte, error) {
		return call("run", "create", "--local-owner", "--profile-id", p.ID, "--task-id", task, "--execution-mode", "interactive", "--run-mode", "in_place", "--requested-scope", "treasury:read", "--requested-scope", "treasury:write", "--idempotency-key", prefix+task, "--prompt", prompt, "--until", until)
	}
	b, err = submitReadiness(call, task, submit)
	if trial != nil && err != nil {
		return "", fmt.Errorf("trial admission unconfirmed. Check task %s before any new trial", task)
	}
	if errors.Is(err, errRoleTimeout) {
		return "", fmt.Errorf("runner policy still timed out before admission. Retry treasury rail tempo-launch --resume %s when host load subsides", task)
	}
	var started struct{ Run struct{ ID string } }
	if err != nil || json.Unmarshal(b, &started) != nil || !launchID.MatchString(started.Run.ID) {
		return "", fmt.Errorf("launch unconfirmed. Check agent-manager run list, then retry with treasury rail tempo-launch --resume %s", task)
	}
	if trial != nil {
		return trial.finish(call, started.Run.ID, task, p.ID)
	}
	return observeReadiness(call, started.Run.ID, task, p.ID, time.Sleep)
}

var errRoleTimeout = errors.New("runner policy preflight timed out")
var roleTimeout = regexp.MustCompile(`^Error: validation error on rolePolicyCatalog: no policy candidate passed runner/model preflight \(hint: candidate [0-9]+ [a-z0-9-]+/: resource role policy unavailable: resolve "[a-z0-9.-]+" through resource-[a-z0-9-]+: resource-[a-z0-9-]+ did not answer within [0-9]+s\)$`)

// Only an explicit pre-admission timeout is replayable. The caller captures
// the original task, profile, prompt and idempotency key in submit.
func submitReadiness(call managerCall, task string, submit func() ([]byte, error)) ([]byte, error) {
	raw, err := submit()
	if !errors.Is(err, errRoleTimeout) {
		return raw, err
	}
	if err := checkSubmission(call, task); err != nil {
		return nil, err
	}
	fmt.Fprintln(os.Stderr, "Runner policy timed out before admission. No run exists. Retrying once with the same task and retry key.")
	return submit()
}
