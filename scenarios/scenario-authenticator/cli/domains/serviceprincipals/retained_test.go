package serviceprincipals

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"scenario-authenticator/cli/internal/principalsync"
	"scenario-authenticator/cli/internal/testutil"
)

func TestRetainedEnrollmentUsesTheServingBytesAndRecoversBeforeIssuance(t *testing.T) {
	for _, tc := range []struct {
		name, current, failure, wantsPolicy string
		wantsRestart                        []string
	}{
		{name: "source selection", wantsPolicy: "after", wantsRestart: []string{"next from source"}},
		{name: "retained selection", current: "old", wantsPolicy: "after", wantsRestart: []string{"next from old"}},
		{name: "different serving build", failure: "wrong build", wantsPolicy: "before"},
		{name: "cannot capture", failure: "capture", wantsPolicy: "before"},
		{name: "captured different files", failure: "files", wantsPolicy: "before"},
		{name: "restart fails", failure: "start", wantsPolicy: "before", wantsRestart: []string{"next from source", "old from next"}},
		{name: "new UI unhealthy", failure: "unready UI", wantsPolicy: "before", wantsRestart: []string{"next from source", "old from next"}},
		{name: "owner already restored selection", current: "old", failure: "conflict", wantsPolicy: "before", wantsRestart: []string{"next from old", "old from next", "old from old"}},
		{name: "restart status uncertain", failure: "unknown", wantsPolicy: "after", wantsRestart: []string{"next from source"}},
		{name: "concurrent policy edit", failure: "edit", wantsPolicy: "edit", wantsRestart: []string{"next from source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "scenarios", authenticator)
			change := principalsync.PolicyChange{
				Path:   filepath.Join(source, ".vrooli", "service.json"),
				Before: `{"policy":"before"}`,
				After:  `{"policy":"after"}`,
			}
			testutil.WriteFixture(t, change.Path, change.Before)
			encode := func(v any) []byte {
				t.Helper()
				data, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			policy := func() string {
				t.Helper()
				data, err := os.ReadFile(change.Path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			originalID, nextID := strings.Repeat("a", 64), strings.Repeat("b", 64)
			current := "source"
			currentBuild := "sha256:source"
			if tc.current == "old" {
				current, currentBuild = originalID, "sha256:"+originalID
			}
			archive := func(id, text, build, files string) runtimeArchive {
				result := runtimeArchive{
					ID: id, SourceDir: source, BuildIdentity: build, StateContract: "auth-v1",
					RuntimeDir:            filepath.Join(root, "store", id, "runtime"),
					ServiceManifestSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(text))),
					Interpreters:          []runtimeInterpreter{{Command: "node", Path: "/pinned/node", SHA256: originalID}},
				}
				testutil.WriteFixture(t, filepath.Join(filepath.Dir(result.RuntimeDir), "manifest.json"), `{"files":[{"path":"`+files+`"}]}`)
				return result
			}
			prior := archive(originalID, change.Before, "sha256:source", "original")
			testutil.WriteFixture(t, filepath.Join(prior.RuntimeDir, "api", "native"), "verified runtime")
			if err := os.Chmod(filepath.Join(prior.RuntimeDir, "api", "native"), 0o751); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("api/native", filepath.Join(prior.RuntimeDir, "entry")); err != nil {
				t.Fatal(err)
			}
			nextFiles := "original"
			if tc.failure == "files" {
				nextFiles = "different"
			}
			next := archive(nextID, change.After, currentBuild, nextFiles)
			startID, startStatus, health := "original-start", "succeeded", "healthy"
			if tc.failure == "wrong build" {
				currentBuild = "foreign"
			}
			var restarts []string
			run := func(_ context.Context, dir, node string, args ...string) ([]byte, error) {
				t.Helper()
				if dir != root {
					t.Fatalf("command working directory %s", dir)
				}
				switch args[0] {
				case "verify-runtime":
					if args[2] == prior.ID && policy() == change.Before {
						return encode(prior), nil
					}
					if args[2] == next.ID && policy() == change.After {
						return encode(next), nil
					}
					t.Fatal("verified under wrong policy")
				case "status":
					if tc.failure == "unknown" && len(restarts) != 0 {
						return nil, errors.New("status unavailable")
					}
					var state servingRuntime
					state.Scenario.Status, state.Scenario.Health, state.Scenario.Build = "running", health, currentBuild
					state.Scenario.Ports = map[string]int{"API_PORT": 18158, "UI_PORT": 22401}
					if current != "source" {
						state.Scenario.Release = current
					}
					state.Scenario.Start.ID, state.Scenario.Start.Status = startID, startStatus
					return encode(state), nil
				case "capture-runtime":
					if args[1] == "--help" {
						return []byte("--artifact-dir"), nil
					}
					if node != "/pinned" || args[3] == prior.RuntimeDir || policy() != change.After {
						t.Fatalf("capture lacks exact runtime and policy: %v node=%s", args, node)
					}
					stage, err := os.Stat(args[3])
					if err != nil || stage.Mode().Perm() != 0o700 {
						t.Fatalf("capture stage is not private: %v", err)
					}
					entry, err := os.Stat(filepath.Join(args[3], "api", "native"))
					if err != nil || entry.Mode().Perm() != 0o751 {
						t.Fatalf("staged runtime mode changed: %v", err)
					}
					link, err := os.Readlink(filepath.Join(args[3], "entry"))
					if err != nil || link != "api/native" {
						t.Fatalf("staged relative link changed: %s (%v)", link, err)
					}
					if tc.failure == "capture" {
						return nil, errors.New("staging failed")
					}
					return encode(next), nil
				case "restart":
					names := map[string]string{prior.ID: "old", next.ID: "next", "source": "source"}
					target, expected := args[3], args[5]
					restarts = append(restarts, names[target]+" from "+names[expected])
					if expected != current {
						return nil, errors.New("retained runtime selection conflict")
					}
					if target == next.ID {
						if policy() != change.After {
							t.Fatal("started before policy write")
						}
						startID = "new-start"
						switch tc.failure {
						case "start", "conflict", "unknown", "edit":
							health, startStatus = "", "failed"
							if tc.failure != "conflict" {
								current = next.ID
							}
							if tc.failure == "edit" {
								testutil.WriteFixture(t, change.Path, `{"policy":"edit"}`)
							}
							return nil, errors.New("start failed")
						}
					} else if target != prior.ID || policy() != change.Before {
						t.Fatal("recovered without matching original policy")
					}
					current, currentBuild, health, startStatus = target, "sha256:"+target, "healthy", "succeeded"
					return nil, nil
				}
				t.Fatalf("unexpected command %v", args)
				return nil, nil
			}
			probe := func(_ context.Context, port int, build string) bool {
				return port == 18158 || (port == 22401 && (tc.failure != "unready UI" || build != "sha256:"+next.ID))
			}
			result, err := (retainedEnrollment{root: root, priorID: originalID, run: run, probe: probe}).Activate(context.Background(), change)
			if (err != nil) != (tc.failure != "") || result.Restarted != (tc.failure == "") {
				t.Fatalf("activation = %+v, %v", result, err)
			}
			if policy() != `{"policy":"`+tc.wantsPolicy+`"}` || !slices.Equal(restarts, tc.wantsRestart) {
				t.Fatalf("policy=%s restarts=%v", policy(), restarts)
			}
			if result.Written {
				backup, err := os.ReadFile(result.RecoveryFile)
				if err != nil || string(backup) != change.Before {
					t.Fatalf("recovery file does not contain prior policy: %v", err)
				}
			}
		})
	}
}
