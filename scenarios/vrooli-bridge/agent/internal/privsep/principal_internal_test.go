package privsep

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	provisionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/provision"
)

func TestOwnerEnvReplacesIdentityAndSearchPath(t *testing.T) {
	env := ownerEnv("/Users/owner", "owner", []string{"HOME=/var/root", "USER=root", "PATH=/usr/bin", "LANG=en_US.UTF-8"})
	joined := strings.Join(env, "\n")
	require.Contains(t, joined, "HOME=/Users/owner")
	require.Contains(t, joined, "USER=owner")
	require.Contains(t, joined, "LOGNAME=owner")
	require.Contains(t, joined, "LANG=en_US.UTF-8")
	require.NotContains(t, joined, "/var/root")
	require.Contains(t, joined, "PATH=/Users/owner/.vrooli/bin:/Users/owner/.local/bin:")
}

func TestRunAsCarriesProvisionedCheckoutAsSourceRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the POSIX shell environment")
	}
	dir := t.TempDir()
	var output string
	code, runErr := (osStepRunner{}).RunAs(context.Background(), []string{"sh", "-c", "printf %s \"$VROOLI_SOURCE_ROOT\""}, dir, nil, func(chunk string) { output += chunk })
	require.NoError(t, runErr)
	require.Equal(t, 0, code)
	require.Equal(t, dir, strings.TrimSpace(output))
}

type scriptedStep struct {
	outputs map[string]string
	ran     []string
}

func (s *scriptedStep) Run(_ context.Context, argv []string, _ string, onLog func(string)) (int, error) {
	line := strings.Join(argv, " ")
	s.ran = append(s.ran, line)
	for prefix, out := range s.outputs {
		if strings.HasPrefix(line, prefix) {
			onLog(out)
		}
	}
	return 0, nil
}

// After a provision, only the running scenarios whose build is stale against
// the new checkout are restarted.
func TestRestartStaleScenariosRestartsOnlyStaleRunningScenarios(t *testing.T) {
	step := &scriptedStep{outputs: map[string]string{
		"vrooli scenario list --json": `{"success":true,"scenarios":[` +
			`{"name":"web-console","status":"running"},{"name":"code-facts","status":"running"},{"name":"idle-app","status":"available"}]}`,
		"vrooli scenario freshness web-console --json": `{"scenario":"web-console","stale":true}`,
		"vrooli scenario freshness code-facts --json":  `note: checking` + "\n" + `{"scenario":"code-facts","stale":false}`,
	}}
	h := NewHelper("vrooli", "/work", nil, WithStepRunner(step), WithStaleScenarioRestart())
	var events []string
	h.restartStaleScenarios(context.Background(), func(ev *provisionv1.ProvisionEvent) error {
		events = append(events, ev.GetStatus())
		return nil
	})
	require.Contains(t, step.ran, "vrooli scenario restart web-console")
	require.NotContains(t, step.ran, "vrooli scenario restart code-facts")
	require.NotContains(t, strings.Join(step.ran, "\n"), "idle-app")
	require.Contains(t, events, "restarting stale scenario web-console")
}
