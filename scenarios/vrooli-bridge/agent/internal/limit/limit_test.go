package limit

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/nodestate"
)

// home is a computer with one app that reads, writes and deletes.
func home(t *testing.T) *Guard {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	command := func(name, effect string) map[string]any {
		method := strings.ToUpper(name[:1]) + name[1:]
		return map[string]any{"name": name, "description": name, "binding": map[string]any{"kind": "connect-rpc", "service": "DemoService", "method": method},
			"governance": map[string]any{"effect": effect, "run_eligible": true, "permissions": []string{}}}
	}
	manifest := func(name string, commands ...map[string]any) []byte {
		groups := []map[string]any{{"name": "demo", "description": "demo", "flat": true, "commands": commands}}
		if name == "demo" {
			groups = append(groups, map[string]any{"name": "store", "description": "store", "commands": []map[string]any{command("look", "read"), command("wipe", "destructive")}})
		}
		data, err := json.Marshal(map[string]any{"name": name, "description": name, "groups": groups})
		require.NoError(t, err)
		return data
	}
	schemas := filepath.Join(root, ".vrooli", "schemas")
	require.NoError(t, os.MkdirAll(schemas, 0o755))
	names, err := filepath.Glob(filepath.Join(repo, ".vrooli", "schemas", "*.json"))
	require.NoError(t, err)
	for _, name := range names {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(schemas, filepath.Base(name)), data, 0o644))
	}
	for path, data := range map[string][]byte{
		"cli/manifest.json":                manifest("vrooli", command("help", "read")),
		"scenarios/demo/cli/manifest.json": manifest("demo", command("look", "read"), command("change", "write"), command("wipe", "destructive"), command("store", "read")),
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, path), data, 0o644))
	}
	guard := &Guard{StateDir: t.TempDir(), Root: root, Logger: log.New(t.Output(), "", 0)}
	catalog := guard.manifests()
	require.NotEmpty(t, catalog.Scopes)
	require.Empty(t, catalog.InvalidManifests, "the test's own manifests")
	return guard
}

func set(t *testing.T, g *Guard, level string) {
	t.Helper()
	require.NoError(t, nodestate.LimitAccess(g.StateDir, level, "me", time.Now()))
}

func TestWhatEachLimitLeaves(t *testing.T) {
	g := home(t)
	api := func(method string) Need { return g.Call("demo", "vrooli.demo.v1.DemoService/"+method, "") }
	needs := map[string]Need{
		"look": g.Command("", "demo look", nil), "look, by app": g.Command("demo", "look", []string{"--all"}), "look, called": api("Look"), "look, by page": g.Call("demo", "/api/v1/things", "GET"),
		"change": g.Command("", "demo change", nil), "change, called": api("Change"),
		"wipe": g.Command("demo", "wipe", nil), "wipe, called": api("Wipe"),
		// The word a group starts with only reads, and what follows it does not.
		"group": g.Command("demo", "store", nil), "wipe in a group": g.Command("demo", "store", []string{"wipe"}), "behind a flag": g.Command("demo", "store", []string{"--json", "wipe"}), "look in a group": g.Command("demo", "store look", []string{"wipe"}),
		"unknown": g.Command("demo", "other", nil), "unknown, called": api("Other"), "another app": g.Call("other", "vrooli.demo.v1.DemoService/Look", ""), "by page": g.Call("demo", "/api/v1/things", "POST"), "nothing": g.Call("", "", ""), "part of a word": g.Command("demo", "lookup", nil),
	}
	looks := []string{"look", "look, by app", "look, called", "look, by page", "group", "look in a group"}
	allowed := map[string][]string{nodestate.LevelLook: looks, nodestate.LevelOperate: append([]string{"change", "change, called"}, looks...)}
	for name, need := range needs {
		require.NoError(t, g.Allows(need), "without a limit: %s", name)
	}
	for level, want := range allowed {
		set(t, g, level)
		for name, need := range needs {
			err := g.Allows(need)
			if slices.Contains(want, name) {
				require.NoError(t, err, "%s: %s", level, name)
			} else {
				require.ErrorIs(t, err, Refusal{Level: level}, "%s: %s", level, name)
				require.True(t, strings.HasPrefix(err.Error(), nodestate.LimitedHere))
			}
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(g.StateDir, "access", "limit.json"), []byte("{"), 0o600))
	require.Error(t, g.Allows(needs["change"]), "a damaged limit leaves only looking")
	require.NoError(t, g.Allows(needs["look"]))
	set(t, g, nodestate.LevelFull)
	require.NoError(t, g.Allows(needs["wipe"]), "lifted, without a restart")
}

func TestALimitStopsWhatIsRunning(t *testing.T) {
	g := home(t)
	stopped := map[string]int{}
	start := func(name string, need Need) func() {
		release, err := g.Hold(need, func(err error) { require.Error(t, err); stopped[name]++ })
		require.NoError(t, err)
		return release
	}
	start("look", g.Command("demo", "look", nil))
	start("change", g.Command("demo", "change", nil))
	start("terminal", Always(nodestate.LevelFull))
	start("over", Always(nodestate.LevelFull))()
	g.enforce()
	require.Empty(t, stopped)
	set(t, g, nodestate.LevelOperate)
	g.enforce()
	require.Equal(t, map[string]int{"terminal": 1}, stopped)
	set(t, g, nodestate.LevelLook)
	g.enforce()
	require.Contains(t, stopped, "change")
	require.NotContains(t, stopped, "look")
	require.NotContains(t, stopped, "over")
	_, err := g.Hold(g.Command("demo", "change", nil), func(error) { t.Error("never started") })
	require.Error(t, err)
	require.Len(t, g.held, 3, "what was refused is not held")
}

// Without the apps' manifests nothing can be told apart, so a limit leaves nothing.
func TestALimitWithoutManifestsLeavesNothing(t *testing.T) {
	g := &Guard{StateDir: t.TempDir(), Root: t.TempDir()}
	require.NoError(t, g.Allows(g.Command("demo", "wipe", nil)))
	set(t, g, nodestate.LevelLook)
	require.Error(t, g.Allows(g.Command("demo", "look", nil)))
	require.Error(t, g.Allows(g.Call("demo", "vrooli.demo.v1.DemoService/Look", "")))
	require.NoError(t, g.Allows(Always(nodestate.LevelLook)))
}
