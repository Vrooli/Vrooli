package orchestration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// The key comes from the store at every start. Nothing older wins over it, and
// only the provider that the model names gets one.
func TestOpenCodeStartsWithTheKeyOfItsModelsProvider(t *testing.T) {
	const shared = `{"openrouter":{"type":"api","key":"older"},"opencode-go":{"type":"api","key":"go"}}`
	model := func(name string) []string { return []string{"run", "--model", name} }
	for name, test := range map[string]struct {
		args        []string
		env         []string
		harness     domain.RunnerType
		stored      string
		storeErr    error
		want        string
		wantAsked   string
		olderIsGone bool
	}{
		"a stored key":     {args: model("openrouter/maker/model"), stored: "fresh", want: "OPENROUTER_API_KEY=fresh", wantAsked: "vrooli/openrouter api-key", olderIsGone: true},
		"another provider": {args: []string{"run", "--model=opencode-go/model"}, stored: "fresh", want: "OPENCODE_GO_KEY=fresh", wantAsked: "vrooli/opencode-go api-key"},
		"no key stored":    {args: model("openrouter/maker/model"), storeErr: credentialauthority.ErrUnconfigured, wantAsked: "vrooli/openrouter api-key"},
		"no store":         {args: model("openrouter/maker/model"), storeErr: errors.Join(credentialauthority.ErrProviderUnavailable, errors.New("locked")), wantAsked: "vrooli/openrouter api-key"},
		"its own key":      {args: model("openrouter/maker/model"), env: []string{"OPENROUTER_API_KEY=own"}, stored: "fresh", want: "OPENROUTER_API_KEY=own"},
		"a local model":    {args: model("ollama/model"), stored: "fresh"},
		"no model named":   {args: []string{"run"}, stored: "fresh"},
		"another harness":  {args: model("openrouter/maker/model"), harness: domain.RunnerTypeClaudeCode, stored: "fresh"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_DATA_HOME", "")
			own := filepath.Join(home, ".local", "share", "opencode", "auth.json")
			if err := errors.Join(os.MkdirAll(filepath.Dir(own), 0o700), os.WriteFile(own, []byte(shared), 0o600)); err != nil {
				t.Fatal(err)
			}
			asked, was := "", readProviderKey
			readProviderKey = func(key providerKey) (string, error) {
				asked = key.logicalID + " " + key.field
				return test.stored, test.storeErr
			}
			t.Cleanup(func() { readProviderKey = was })
			root, id := t.TempDir(), uuid.New()
			scope, err := PrepareRunnerSkillScope(root, id, domain.RunnerTypeOpenCode)
			if err != nil {
				t.Fatal(err)
			}
			harness, next := domain.RunnerTypeOpenCode, 0
			if test.harness != "" {
				harness = test.harness
			}
			req := &runner.LaunchRequest{Args: test.args, Env: append([]string{"PATH=/bin"}, test.env...)}
			if _, err := withProviderKey(root, id, func() *domain.RunConfig { return &domain.RunConfig{RunnerType: harness} }, func(context.Context, *runner.LaunchRequest) (func(), error) { next++; return nil, nil })(t.Context(), req); err != nil || next != 1 {
				t.Fatalf("the start went on %d times: %v", next, err)
			}
			if asked != test.wantAsked {
				t.Errorf("the store was asked for %q, want %q", asked, test.wantAsked)
			}
			got := slices.DeleteFunc(slices.Clone(req.Env), func(item string) bool { return item == "PATH=/bin" })
			if strings.Join(got, " ") != test.want {
				t.Errorf("it starts with %q, want %q", got, test.want)
			}
			seen, err := os.ReadFile(filepath.Join(scope["XDG_DATA_HOME"], "opencode", "auth.json"))
			if err != nil || strings.Contains(string(seen), "older") == test.olderIsGone || (test.want != "OPENCODE_GO_KEY=fresh" && !strings.Contains(string(seen), `"go"`)) {
				t.Errorf("its own sign-ins: %s, %v", seen, err)
			}
			if kept, _ := os.ReadFile(own); string(kept) != shared {
				t.Errorf("the person's own file changed: %s", kept)
			}
		})
	}
}
