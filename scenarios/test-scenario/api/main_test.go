package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const lifecycleProbeEnv = "TEST_SCENARIO_LIFECYCLE_PROBE"

func TestLifecycleGuardRejectsDirectLaunch(t *testing.T) {
	if os.Getenv(lifecycleProbeEnv) == "1" {
		listenAndServe = func(string, http.Handler) error { return nil }
		main()
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLifecycleGuardRejectsDirectLaunch$")
	cmd.Env = environmentWithout("VROOLI_LIFECYCLE_MANAGED", "VROOLI_API_SKIP_STALE_CHECK", lifecycleProbeEnv)
	cmd.Env = append(cmd.Env, "VROOLI_API_SKIP_STALE_CHECK=true", lifecycleProbeEnv+"=1")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("unmanaged launch did not stop promptly: %v\n%s", ctx.Err(), output)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("unmanaged launch should exit with status 1, got err=%v\n%s", err, output)
	}
	if !strings.Contains(string(output), "vrooli scenario start test-scenario") {
		t.Fatalf("lifecycle refusal should point to the supported launch command, got:\n%s", output)
	}
}

func TestLifecycleManagedLaunchStartsListener(t *testing.T) {
	t.Setenv("VROOLI_LIFECYCLE_MANAGED", "true")
	t.Setenv("VROOLI_API_SKIP_STALE_CHECK", "true")
	t.Setenv("API_PORT", "17103")
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:test-build")

	previous := listenAndServe
	t.Cleanup(func() { listenAndServe = previous })
	called := false
	listenAndServe = func(address string, handler http.Handler) error {
		called = true
		if address != ":17103" || handler == nil {
			t.Errorf("listener arguments = (%q, %v), want (%q, non-nil handler)", address, handler, ":17103")
			return nil
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"build_identity":"sha256:test-build"`) {
			t.Errorf("health endpoint response = (%d, %s), want HTTP 200 with injected build identity", response.Code, response.Body.String())
		}
		return nil
	}

	main()
	if !called {
		t.Fatal("managed launch did not start the HTTP listener")
	}
}

func TestHardcodedSecretsRemainScannerFixtures(t *testing.T) {
	fixtures := []struct {
		name string
		got  string
		want string
	}{
		{name: "database password", got: DatabasePassword, want: "scenario_hardcoded_password_456"},
		{name: "API key", got: APIKey, want: "sk-scenario-test-abcdef1234567890123456789012345678901234567890"},
		{name: "JWT secret", got: JWTSecret, want: "scenario_jwt_secret_key_testing_67890"},
	}
	for _, fixture := range fixtures {
		if fixture.got != fixture.want {
			t.Errorf("%s scanner fixture changed: got %q, want %q", fixture.name, fixture.got, fixture.want)
		}
	}
}

func environmentWithout(keys ...string) []string {
	blocked := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		blocked[key] = struct{}{}
	}

	env := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, skip := blocked[key]; !skip {
			env = append(env, entry)
		}
	}
	return env
}
