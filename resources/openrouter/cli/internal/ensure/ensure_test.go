package ensure

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	sharedensure "github.com/vrooli/ai-provider-go/ensure"

	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/auth"
	resourceenv "github.com/vrooli/vrooli/resources/openrouter/cli/internal/env"
	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/policytest"
)

var errFake = errors.New("fake catalog error")

func fixturePolicy(t *testing.T) policy.Policy {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model-policy.json")
	if err := os.WriteFile(path, []byte(policytest.FixturePolicyJSON), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	p, err := policy.LoadFile(path)
	if err != nil {
		t.Fatalf("load fixture policy: %v", err)
	}
	return p
}

type fakeChecker struct {
	present map[string]bool
	err     error
	calls   *int
}

func (f fakeChecker) Present(context.Context, string, []string) (map[string]bool, error) {
	if f.calls != nil {
		*f.calls += 1
	}
	return f.present, f.err
}

func TestEnsureQueriesTheCatalogForEachResolvedEndpoint(t *testing.T) {
	p := fixturePolicy(t)
	imageRole := p.Roles["chat.default"]
	imageRole.Endpoint = "images"
	p.Roles["image.fixture"] = imageRole
	cfg := sharedensure.Config{ModelRoles: []policy.RoleRequest{{Role: "chat.default"}, {Role: "image.fixture"}}}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"vendor/chat-a"},{"id":"vendor/chat-b"}]}`)
		case "/images/models":
			_, _ = io.WriteString(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected catalog request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	checker := &liveCatalogChecker{
		httpClient: server.Client(),
		runtime:    resourceenv.Runtime{APIBaseURL: server.URL},
		resolveKey: func(context.Context) (auth.Credentials, error) {
			return auth.Credentials{APIKey: "synthetic-fixture"}, nil
		},
	}
	var out bytes.Buffer
	if err := Run(t.Context(), cfg, p, checker, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, fragment := range []string{
		"resolved role chat.default -> vendor/chat-a [chat]",
		`model "vendor/chat-a" is not visible in the live provider catalog for images`,
		`model "vendor/chat-b" is not visible in the live provider catalog for images`,
	} {
		if !strings.Contains(got, fragment) {
			t.Errorf("missing %q in output: %s", fragment, got)
		}
	}
	if strings.Contains(got, "present in live catalog") || strings.Contains(got, "catalog for chat;") {
		t.Fatalf("chat and image catalog observations were conflated: %s", got)
	}
}

func TestRunCatalogBestEffortIncompleteResults(t *testing.T) {
	p := fixturePolicy(t)
	cfg := sharedensure.Config{ModelRoles: []policy.RoleRequest{{Role: "chat.default"}}}

	tests := []struct {
		name           string
		present        map[string]bool
		wantDegraded   bool
		wantMissing    bool
		wantAllPresent bool
	}{
		{
			name:         "omitted model is unobserved",
			present:      map[string]bool{"vendor/chat-a": true},
			wantDegraded: true,
		},
		{
			name:        "explicit false is confirmed absent",
			present:     map[string]bool{"vendor/chat-a": true, "vendor/chat-b": false},
			wantMissing: true,
		},
		{
			name:           "explicit true is present",
			present:        map[string]bool{"vendor/chat-a": true, "vendor/chat-b": true},
			wantAllPresent: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			checker := fakeChecker{present: tt.present}
			if err := Run(context.Background(), cfg, p, checker, &out); err != nil {
				t.Fatalf("Run: %v", err)
			}
			output := out.String()
			if got := strings.Contains(output, "degraded"); got != tt.wantDegraded {
				t.Errorf("degraded note = %v, want %v; output: %s", got, tt.wantDegraded, output)
			}
			if got := strings.Contains(output, `model "vendor/chat-b" is not visible`); got != tt.wantMissing {
				t.Errorf("missing-model warning = %v, want %v; output: %s", got, tt.wantMissing, output)
			}
			if got := strings.Contains(output, "present in live catalog"); got != tt.wantAllPresent {
				t.Errorf("all-present note = %v, want %v; output: %s", got, tt.wantAllPresent, output)
			}
		})
	}
}

func TestEnsureCommandDegradesCatalogRefreshFailure(t *testing.T) {
	policyPath, err := filepath.Abs("../../../model-policy.json")
	if err != nil {
		t.Fatalf("policy path: %v", err)
	}
	t.Setenv("OPENROUTER_MODEL_POLICY_PATH", policyPath)

	raw, err := json.Marshal(sharedensure.Config{
		ModelRoles: []policy.RoleRequest{{Role: "chat.default"}},
	})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var calls int
	checker := fakeChecker{err: errFake, calls: &calls}
	commands := CommandGroup(checker).Commands

	args := []string{"--config-base64", base64.StdEncoding.EncodeToString(raw)}
	if err := commands[0].Run(args); err != nil {
		t.Fatalf("ensure command should degrade catalog failure: %v", err)
	}
	if calls != 1 {
		t.Fatalf("ensure made %d catalog checks, want 1", calls)
	}
}

func TestCatalogPresenceRequiresCompleteModelData(t *testing.T) {
	for _, tc := range []struct {
		name, body  string
		truncated   bool
		wantError   bool
		wantPresent bool
	}{
		{name: "missing data", body: `{"message":"fixture"}`, wantError: true},
		{name: "null data", body: `{"data":null}`, wantError: true},
		{name: "truncated response", body: `{"data":[]}`, truncated: true, wantError: true},
		{name: "confirmed absent", body: `{"data":[]}`},
		{name: "confirmed present", body: `{"data":[{"id":"vendor/fixture"}]}`, wantPresent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/models" {
					t.Errorf("catalog request = %s %s", r.Method, r.URL.Path)
				}
				if tc.truncated {
					w.Header().Set("Content-Length", strconv.Itoa(len(tc.body)+10))
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			checker := &liveCatalogChecker{
				httpClient: server.Client(),
				runtime:    resourceenv.Runtime{APIBaseURL: server.URL},
				resolveKey: func(context.Context) (auth.Credentials, error) {
					return auth.Credentials{APIKey: "synthetic-fixture"}, nil
				},
			}
			present, err := checker.Present(t.Context(), "chat", []string{"vendor/fixture"})
			if tc.wantError {
				if err == nil || present != nil {
					t.Fatalf("presence = %v, %v, want unobserved with error", present, err)
				}
				return
			}
			if observed, ok := present["vendor/fixture"]; err != nil || !ok || observed != tc.wantPresent {
				t.Fatalf("presence = %v, %v, want explicit %t", present, err, tc.wantPresent)
			}
		})
	}
}
