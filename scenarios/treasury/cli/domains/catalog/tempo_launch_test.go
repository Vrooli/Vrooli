package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestTempoLaunch(t *testing.T) {
	const id = "01234567-0000-0000-0000-000000000001"
	for _, mode := range []string{"preview", "conflict", "drift", "scope", "network", "denied", "lost", "resume", "start", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			call := func(args ...string) ([]byte, error) {
				calls++
				switch strings.Join(args[:2], " ") {
				case "declarations plan", "declarations reconcile-scenario":
					dry := args[1] == "plan"
					if mode != "preview" && !slices.Contains(args, "--local-owner") {
						t.Fatal(args)
					}
					status, hash := "CREATED", "hash"
					if mode == "unchanged" {
						if !dry {
							t.Fatal("unnecessary profile write")
						}
						status = "UNCHANGED"
					}
					if mode == "conflict" {
						status = "CONFLICTED_LOCAL_OVERRIDE"
					}
					if mode == "drift" && !dry {
						hash = "changed"
					}
					return []byte(fmt.Sprintf(`{"scenario":"treasury","dry_run":%t,"profile_results":[{"profile_key":"treasury/tempo-operator","profile_id":"%s","status":"PROFILE_RECONCILE_STATUS_%s","source_hash":"%s"}]}`, dry, id, status, hash)), nil
				case "task list", "task get":
					task := readinessTask{ID: id, Root: "/repo", Scope: readinessScope, Title: readinessTitle, Description: launchPrompt, Status: "TASK_STATUS_QUEUED"}
					if args[1] == "get" {
						return json.Marshal(map[string]any{"task": task})
					}
					if mode == "unchanged" {
						return json.Marshal(map[string]any{"tasks": []readinessTask{task}, "total": 1})
					}
					return []byte(`{"tasks":[],"total":0}`), nil
				case "run list":
					return []byte(`{"runs":[],"total":0}`), nil
				case "profile get":
					scopes := `"treasury:read","treasury:write"`
					network := "NETWORK_ACCESS_FULL"
					if mode == "network" {
						network = "NETWORK_ACCESS_LOCALHOST"
					}
					if mode == "scope" {
						scopes = `"*"`
					}
					return []byte(fmt.Sprintf(`{"profile":{"id":"%s","owner_scenario":"treasury","profile_key":"treasury/tempo-operator","declared_scopes":[%s],"source_hash":"hash","network_access":"%s","sandbox_config":{"mode":"SANDBOX_MODE_OFF","network_mode":"NETWORK_ACCESS_FULL"}}}`, id, scopes, network)), nil
				case "task create":
					if !slices.Contains(args, "--local-owner") {
						t.Fatal("task omitted owner")
					}
					if mode == "resume" || mode == "unchanged" {
						t.Fatal("duplicated task")
					}
					return []byte(`{"task":{"id":"` + id + `"}}`), nil
				case "run get":
					return []byte(fmt.Sprintf(`{"run":{"id":"%s","task_id":"%s","agent_profile_id":"%s","status":"RUN_STATUS_COMPLETE"}}`, id, id, id)), nil
				case "run create":
					if !slices.Equal(args[len(args)-4:], []string{"--prompt", launchPrompt, "--until", readinessUntil}) || readinessUntil == "" {
						t.Fatal("missing native readiness goal")
					}
					if !slices.Contains(args, "--local-owner") || !slices.Contains(args, "tempo-readiness-"+id) || !strings.Contains(strings.Join(args, " "), "--requested-scope treasury:read --requested-scope treasury:write") {
						t.Fatal(args)
					}
					if mode == "lost" {
						return nil, errors.New("timeout")
					}
					return []byte(`{"run":{"id":"` + id + `"}}`), nil
				}
				t.Fatal(args)
				return nil, nil
			}
			task := ""
			if mode == "resume" {
				task = id
			}
			checks := 0
			result, err := launchRun(call, mode == "preview", task, "/repo", func() error {
				checks++
				if mode == "denied" {
					return errors.New("missing scope")
				}
				return nil
			})
			if checks > 1 || (checks == 0) != slices.Contains([]string{"preview", "conflict", "drift", "scope", "network"}, mode) {
				t.Fatal("incorrect scope check count", checks)
			}
			expected := map[string]int{"preview": 2, "conflict": 1, "drift": 3, "scope": 4, "network": 4, "denied": 4, "lost": 6, "resume": 7, "start": 7, "unchanged": 8}
			if calls != expected[mode] || (err == nil) != slices.Contains([]string{"start", "resume", "preview", "unchanged"}, mode) {
				t.Fatal(calls, result, err)
			}
			if mode == "lost" && !strings.Contains(err.Error(), "--resume "+id) {
				t.Fatal(err)
			}
		})
	}
}

func TestReadinessRecoveryGuards(t *testing.T) {
	const id = "01234567-0000-0000-0000-000000000001"
	task := readinessTask{ID: id, Root: "/repo", Scope: readinessScope, Title: readinessTitle, Description: launchPrompt, Status: "TASK_STATUS_QUEUED"}
	for _, mode := range []string{"empty", "ambiguous", "changed", "submitted", "active", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			call := func(args ...string) ([]byte, error) {
				switch args[0] + " " + args[1] {
				case "task list":
					if mode == "empty" {
						return []byte("{}\n"), nil
					}
					if mode == "incomplete" {
						return []byte(`{"total":2}`), nil
					}
					tasks := []readinessTask{task}
					if mode == "ambiguous" {
						tasks = append(tasks, task)
					}
					return json.Marshal(map[string]any{"tasks": tasks, "total": len(tasks)})
				case "task get":
					current := task
					if mode == "changed" {
						current.Description = "changed"
					}
					return json.Marshal(map[string]any{"task": current})
				case "run list":
					return []byte(`{"runs":[{"id":"` + id + `"}],"total":1}`), nil
				default:
					t.Fatal("unexpected write", args)
				}
				return nil, nil
			}
			if mode == "active" {
				if checkExistingReadiness(call, id) == nil {
					t.Fatal("duplicate launch")
				}
				return
			}
			result, err := pendingReadiness(call, "/repo", "")
			if result != "" || (err == nil) != (mode == "empty") {
				t.Fatal(mode, result, err)
			}
		})
	}
}

func TestTempoOwnerSetup(t *testing.T) {
	for _, mode := range []string{"read-only", "both", "missing", "partial", "changed", "unverified", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			scopes := []string{"other:read"}
			if mode != "missing" {
				scopes = append(scopes, "treasury:read")
			}
			if mode == "both" {
				scopes = append(scopes, "treasury:write")
			}
			grants := 0
			err := ensureTempoScopes(func(args ...string) ([]byte, error) {
				id := "owner"
				if args[0] == "grant-scope" {
					grants++
					want := "treasury:write"
					if mode == "missing" && grants == 1 {
						want = "treasury:read"
					}
					if !slices.Equal(args, []string{"grant-scope", "--scope", want}) {
						t.Fatal(args)
					}
					if mode == "changed" {
						id = "another"
					}
					if mode != "unverified" {
						scopes = append(scopes, want)
					}
				} else if mode == "invalid" {
					return []byte("{}"), nil
				}
				return json.Marshal(map[string]any{"principal_id": id, "scopes": scopes})
			}, mode != "read-only")
			ok := mode == "both" || mode == "missing" || mode == "partial"
			if (err == nil) != ok || grants != map[string]int{"missing": 2, "partial": 1, "changed": 1, "unverified": 1}[mode] {
				t.Fatal(err, grants)
			}
		})
	}
}

func TestRunnerPolicyTimeoutRecovery(t *testing.T) {
	const diagnostic = `Error: validation error on rolePolicyCatalog: no policy candidate passed runner/model preflight (hint: candidate 0 codex/: resource role policy unavailable: resolve "code.cheap" through resource-codex: resource-codex did not answer within 30s)`
	if !roleTimeout.MatchString(diagnostic) || roleTimeout.MatchString(diagnostic+"\nother error") || roleTimeout.MatchString(strings.Replace(diagnostic, "rolePolicyCatalog", "requested_scopes", 1)) {
		t.Fatal("timeout classification")
	}
	for _, mode := range []string{"success", "again", "unknown", "submitted", "incomplete"} {
		attempts := 0
		check := func(args ...string) ([]byte, error) {
			if !slices.Equal(args, []string{"run", "list", "--task-id", "task", "--limit", "1"}) || mode == "unknown" {
				t.Fatal(args)
			}
			switch mode {
			case "submitted":
				return []byte(`{"total":1,"runs":[{"id":"a95ffcba-1287-416b-b703-55bfd4f6183f"}]}`), nil
			case "incomplete":
				return []byte("{}"), nil
			}
			return []byte(`{"total":0,"runs":[]}`), nil
		}
		_, err := submitReadiness(check, "task", func() ([]byte, error) {
			attempts++
			if mode == "unknown" {
				return nil, errors.New("lost response")
			}
			if attempts == 2 && mode == "success" {
				return []byte("ok"), nil
			}
			return nil, errRoleTimeout
		})
		want := 1
		if mode == "success" || mode == "again" {
			want = 2
		}
		if attempts != want || (err == nil) != (mode == "success") {
			t.Fatal(mode, attempts, err)
		}
	}
}

func TestDeclaredNativeTempoProfile(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/agent-manager/tempo-operator.json")
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		ProfileKey, NetworkAccess, CreatedBy string
		SandboxConfig                        struct{ Mode, NetworkMode string }
		DeclaredScopes                       []string
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if p.ProfileKey != tempoProfile || p.CreatedBy != "treasury" || !slices.Equal(p.DeclaredScopes, []string{"treasury:read", "treasury:write"}) {
		t.Fatalf("unexpected owner or scope: %+v", p)
	}
	if p.NetworkAccess != "NETWORK_ACCESS_FULL" || p.SandboxConfig.NetworkMode != p.NetworkAccess || p.SandboxConfig.Mode != "SANDBOX_MODE_OFF" {
		t.Fatal("native Codex cannot enforce localhost-only networking and the readiness check needs Treasury API access")
	}
}

func TestTempoReadinessRequiresLocalEvidence(t *testing.T) {
	// A native goal may start a turn before the task prompt arrives.
	for _, text := range []string{launchPrompt, readinessUntil} {
		for _, required := range []string{"Never use SSH", "treasury rail tempo-status --json", "treasury mandate list --json"} {
			if !strings.Contains(text, required) {
				t.Fatalf("missing local readiness instruction %q", required)
			}
		}
	}
}
