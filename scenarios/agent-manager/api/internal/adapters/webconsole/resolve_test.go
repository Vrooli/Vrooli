package webconsole

import (
	"context"
	"testing"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
)

func TestResolveBaseURL_EnvOverride(t *testing.T) {
	t.Setenv("WEB_CONSOLE_URL", "http://example.test:9999/")
	if got := ResolveBaseURL(); got != "http://example.test:9999" {
		t.Fatalf("ResolveBaseURL() = %q, want http://example.test:9999 (trailing slash trimmed)", got)
	}
}

func TestResolveBaseURL_PortEnv(t *testing.T) {
	t.Setenv("WEB_CONSOLE_URL", "")
	t.Setenv("WEB_CONSOLE_API_BASE", "")
	t.Setenv("WEB_CONSOLE_API_PORT", "24680")
	if got := ResolveBaseURL(); got != "http://localhost:24680" {
		t.Fatalf("ResolveBaseURL() = %q, want http://localhost:24680", got)
	}
}

func TestNativeInvocationDiscoveryPinsTheSelectedVariant(t *testing.T) {
	t.Setenv("WEB_CONSOLE_URL", "")
	t.Setenv("WEB_CONSOLE_API_BASE", "")
	t.Setenv("WEB_CONSOLE_API_PORT", "")
	t.Setenv("VROOLI_HOME", t.TempDir())
	t.Setenv(cliutil.EnvShadowScenarios, "")
	t.Setenv(cliutil.EnvInstanceVariant, "aquila-targets")
	t.Setenv(cliutil.EnvVariantDependencies, "web-console")

	const target = "web-console@aquila-targets"
	t.Cleanup(cliutil.SetPortLookupRunner(func(_ context.Context, selected, portKey string) cliutil.ScenarioPortOutcome {
		if selected != target || portKey != "API_PORT" {
			t.Errorf("discovery queried %q port %q, want %q API_PORT", selected, portKey, target)
			return cliutil.ScenarioPortOutcome{Port: "19100"}
		}
		return cliutil.ScenarioPortOutcome{Err: &cliutil.ScenarioPortError{Code: cliutil.ScenarioPortCodeNotRunning}}
	}))
	if got, err := resolveNativeInvocationBaseURL(context.Background()); got != "" || !discovery.IsScenarioNotRunning(err) {
		t.Fatalf("stopped candidate resolved to %q, error = %v", got, err)
	}
}
