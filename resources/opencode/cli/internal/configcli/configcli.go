// Package configcli registers `resource-opencode config ...` — the Go
// entrypoint that generates opencode.json (replacing the bash config writer)
// and syncs OpenRouter auth.
package configcli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/resources/opencode/cli/internal/config"
	"github.com/vrooli/vrooli/resources/opencode/cli/internal/secrets"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"

	"github.com/vrooli/cli-core/cliapp"
)

// Handlers owns the runtime dependencies for the `config` subcommand group.
type Handlers struct {
	GetEnv func(string) string
	Stdout io.Writer
	Stderr io.Writer
}

// Default returns Handlers wired to the process environment.
func Default() *Handlers {
	return &Handlers{GetEnv: os.Getenv, Stdout: os.Stdout, Stderr: os.Stderr}
}

// stderrLogf routes projection warnings to the handler's stderr. A nil writer
// falls back to the process stderr so a test handler cannot panic.
func (h *Handlers) stderrLogf() func(string, ...any) {
	writer := h.Stderr
	if writer == nil {
		writer = os.Stderr
	}
	return func(format string, args ...any) {
		fmt.Fprintf(writer, format+"\n", args...)
	}
}

// Commands returns the `config` subcommand group for registration.
func Commands(h *Handlers) cliapp.SubcommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.SubcommandGroup{
		Name:        "config",
		Description: "Generate and self-heal opencode.json (provider, local Ollama block, sampling)",
		Subcommands: []cliapp.Command{
			{
				Name:        "ensure",
				Description: "Resolve secrets + write/self-heal opencode.json and OpenRouter auth",
				Usage:       "resource-opencode config ensure [--check]",
				Run:         h.Ensure,
			},
			{
				Name:        "path",
				Description: "Print the config and auth paths this environment reads and writes",
				Usage:       "resource-opencode config path",
				Run:         h.Path,
			},
		},
	}
}

// Path prints the resolved config and auth paths so an operator can see which
// file an OpenCode process in this environment actually reads. The split between
// the canonical XDG location and a resource-scoped directory used to be
// invisible, which made stale-config debugging guesswork.
func (h *Handlers) Path(args []string) error {
	fs := flag.NewFlagSet("config path", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	fmt.Fprintf(h.Stdout, "config %s\n", configPath(getenv))
	fmt.Fprintf(h.Stdout, "auth %s\n", authPath(getenv))
	return nil
}

// Ensure resolves the ephemeral OpenRouter injection and writes non-secret
// OpenCode configuration. It never persists a provider key.
func (h *Handlers) Ensure(args []string) error {
	return h.EnsureContext(context.Background(), args)
}

// EnsureContext preserves an enclosing operation deadline across provider,
// policy, and credential resolution subprocesses.
func (h *Handlers) EnsureContext(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("config ensure", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	check := fs.Bool("check", false, "Verify the projection without writing; exit nonzero on drift")
	if err := fs.Parse(args); err != nil {
		return err
	}
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	secretsOpts := secrets.Options{Getenv: getenv, AuthPath: authPath(getenv)}
	goKey := resolveKey(ctx, secretsOpts, "OPENCODE_GO_KEY", "opencode-go")
	haveGo := secrets.KeyUsable(goKey)
	orKey := resolveKey(ctx, secretsOpts, "OPENROUTER_API_KEY", "openrouter")
	haveOpenRouter := secrets.KeyUsable(orKey)
	orcaRouterKey := resolveKey(ctx, secretsOpts, "ORCAROUTER_API_KEY", "orcarouter")
	haveOrcaRouter := secrets.KeyUsable(orcaRouterKey)
	abliterationKey := resolveKey(ctx, secretsOpts, "ABLIT_KEY", "abliteration")
	haveAbliteration := secrets.KeyUsable(abliterationKey)
	subqKey := resolveKey(ctx, secretsOpts, "SUBQ_API_KEY", "subq")
	haveSubQ := secrets.KeyUsable(subqKey)

	changed, err := config.Ensure(ctx, config.EnsureOptions{
		ConfigPath:       configPath(getenv),
		Defaults:         config.DefaultDefaults(getenv),
		HaveOpenCodeGo:   haveGo,
		HaveOpenRouter:   haveOpenRouter,
		HaveOrcaRouter:   haveOrcaRouter,
		HaveAbliteration: haveAbliteration,
		HaveSubQ:         haveSubQ,
		Resolver:         config.NewExecResolver(),
		ProviderModels:   providerModels,
		AdmitOllamaModel: localModelAdmitter(getenv, h.stderrLogf()),
		Check:            *check,
		Logf: func(format string, a ...any) {
			fmt.Fprintf(h.Stdout, format+"\n", a...)
		},
	})
	if err != nil {
		return err
	}
	if *check {
		fmt.Fprintln(h.Stdout, "opencode.json is current")
		return nil
	}

	// Sync available keys into the auth file.
	if goKey != "" {
		if err := ctx.Err(); err != nil {
			return err
		}
		changedAuth, err := secrets.SyncOpenCodeGoAuth(authPath(getenv), goKey)
		if err != nil {
			return err
		}
		if changedAuth {
			fmt.Fprintf(h.Stdout, "Updated OpenCode auth (opencode-go) at %s\n", authPath(getenv))
		}
	}
	if orKey != "" {
		if err := ctx.Err(); err != nil {
			return err
		}
		changedAuth, err := secrets.SyncOpenRouterAuth(authPath(getenv), orKey)
		if err != nil {
			return err
		}
		if changedAuth {
			fmt.Fprintf(h.Stdout, "Updated OpenCode auth (openrouter) at %s\n", authPath(getenv))
		}
	}
	for _, provider := range []struct {
		id  string
		key string
	}{
		{id: "orcarouter", key: orcaRouterKey},
		{id: "abliteration", key: abliterationKey},
		{id: "subq", key: subqKey},
	} {
		if provider.key == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		changedAuth, err := secrets.SyncProviderAuth(authPath(getenv), provider.id, provider.key)
		if err != nil {
			return err
		}
		if changedAuth {
			fmt.Fprintf(h.Stdout, "Updated OpenCode auth (%s) at %s\n", provider.id, authPath(getenv))
		}
	}

	if !changed {
		fmt.Fprintln(h.Stdout, "opencode.json already current")
	}
	return nil
}

// PrepareLocalModelContext projects the live Ollama catalog and commits the
// selected model in one config write. It does not resolve or synchronize cloud
// credentials, so a failed local preparation cannot repoint OpenCode as a side
// effect of unrelated provider setup.
func (h *Handlers) PrepareLocalModelContext(ctx context.Context, model string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("prepared Ollama model is required")
	}
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	defaults := config.DefaultDefaults(getenv)
	// A local preparation is an explicit local selection. Without this the
	// cloud tier wins, `useOllama` stays false, and the compact agent that owns
	// the measured tool surface is never projected.
	defaults.ProviderPreference = "ollama"
	changed, err := config.Ensure(ctx, config.EnsureOptions{
		ConfigPath:          configPath(getenv),
		Defaults:            defaults,
		Resolver:            config.NewExecResolver(),
		ProviderModels:      providerModels,
		AdmitOllamaModel:    localModelAdmitter(getenv, h.stderrLogf()),
		SelectedOllamaModel: model,
		Logf: func(format string, a ...any) {
			fmt.Fprintf(h.Stdout, format+"\n", a...)
		},
	})
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintf(h.Stdout, "OpenCode already projects and selects ollama/%s\n", model)
	}
	return nil
}

// PrepareLocalLlamaCPPContext atomically projects and selects a managed
// loopback llama.cpp provider after the runtime owner has proved readiness.
// It deliberately does not call general config Ensure, which may choose a
// cloud provider or restore the Ollama default.
func (h *Handlers) PrepareLocalLlamaCPPContext(ctx context.Context, model, baseURL string, numCtx int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	model = strings.TrimSpace(model)
	if ok, reason := localModelAdmitter(getenv, h.stderrLogf())(model); !ok {
		return fmt.Errorf("local model %q is not admitted for agent work: %s", model, reason)
	}
	path := configPath(getenv)
	canonical, err := config.CanonicalConfigPath(path)
	if err != nil {
		return err
	}
	unlock, err := config.LockConfig(ctx, canonical)
	if err != nil {
		return err
	}
	defer unlock()
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read OpenCode config before local llama.cpp selection: %w", err)
	}
	rendered, err := config.SelectLocalLlamaCPPModel(existing, model, baseURL, numCtx)
	if err != nil {
		return err
	}
	if string(existing) == string(rendered) {
		fmt.Fprintf(h.Stdout, "OpenCode already projects and selects llama-cpp/%s\n", strings.TrimSpace(model))
		return nil
	}
	if err := config.WriteConfigAtomically(ctx, path, rendered); err != nil {
		return fmt.Errorf("write selected OpenCode llama.cpp model: %w", err)
	}
	fmt.Fprintf(h.Stdout, "Selected local llama.cpp model llama-cpp/%s in %s\n", strings.TrimSpace(model), path)
	return nil
}

// SelectLocalModel activates a model that config ensure already projected from
// the Ollama policy. It never writes a model ID that is absent from that list.
func (h *Handlers) SelectLocalModel(model string) error {
	return h.SelectLocalModelContext(context.Background(), model)
}

// SelectLocalModelContext preserves cancellation around local config I/O. It
// projects the managed compact agent in the same write, so a selected local
// model never runs under an agent whose tool surface was not measured.
func (h *Handlers) SelectLocalModelContext(ctx context.Context, model string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	path := configPath(getenv)
	path, err := config.CanonicalConfigPath(path)
	if err != nil {
		return err
	}
	unlock, err := config.LockConfig(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	existing, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read OpenCode config before model selection: %w", err)
	}
	profile, err := config.LocalAgentProfile()
	if err != nil {
		return err
	}
	rendered, err := config.SelectOllamaModelWithProfile(existing, model, profile)
	if err != nil {
		return err
	}
	if string(existing) == string(rendered) {
		fmt.Fprintf(h.Stdout, "OpenCode already selects ollama/%s\n", model)
		return nil
	}
	if err := config.WriteConfigAtomically(ctx, path, rendered); err != nil {
		return fmt.Errorf("write selected OpenCode model: %w", err)
	}
	fmt.Fprintf(h.Stdout, "Selected local model ollama/%s in %s\n", model, path)
	return nil
}

// resolveKey reads a provider key from the process environment or the OpenCode
// auth file first. If neither has it, it asks the credential authority, which is
// where the operator actually provisioned the key. Without this fallback a
// provider can be configured for Vrooli and still be absent from OpenCode until
// a lifecycle process happens to inject the value.
func resolveKey(ctx context.Context, opts secrets.Options, envVar, providerID string) string {
	if key := secrets.ResolveProviderKey(opts, envVar, providerID); key != "" {
		return key
	}
	authority, err := credentialauthority.Default()
	if err != nil {
		return ""
	}
	client, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority})
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key, err := client.Resolve(ctx, "vrooli/"+providerID, "api-key")
	if err != nil || !secrets.KeyUsable(key) {
		return ""
	}
	return strings.TrimSpace(key)
}

// providerModels asks the owning provider resource for its chat-capable model
// catalog. The provider policy is the single source of truth, so OpenCode's
// custom provider block and the launcher's model picker cannot drift apart.
func providerModels(ctx context.Context, providerID string) ([]config.ProviderModel, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, fmt.Errorf("provider id is required")
	}
	out, err := exec.CommandContext(ctx, "resource-"+providerID, "policy", "models", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("resource-%s policy models: %w", providerID, err)
	}
	var payload struct {
		Models []struct {
			Model               string   `json:"model"`
			DisplayName         string   `json:"display_name"`
			Endpoints           []string `json:"endpoints"`
			Capabilities        []string `json:"capabilities"`
			ContextWindowTokens int      `json:"context_window_tokens"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return nil, fmt.Errorf("decode resource-%s model catalog: %w", providerID, err)
	}
	seen := map[string]bool{}
	models := make([]config.ProviderModel, 0, len(payload.Models))
	for _, item := range payload.Models {
		model := strings.TrimSpace(item.Model)
		if model == "" || seen[model] || !servesChat(item.Endpoints, item.Capabilities) {
			continue
		}
		seen[model] = true
		models = append(models, config.ProviderModel{
			ID:            model,
			Name:          strings.TrimSpace(item.DisplayName),
			ContextWindow: item.ContextWindowTokens,
		})
	}
	return models, nil
}

func servesChat(endpoints, capabilities []string) bool {
	for _, values := range [][]string{endpoints, capabilities} {
		for _, value := range values {
			if strings.EqualFold(strings.TrimSpace(value), "chat") {
				return true
			}
		}
	}
	return false
}

func xdgConfigHome(getenv func(string) string) string {
	if v := getenv("XDG_CONFIG_HOME"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config")
}

func configPath(getenv func(string) string) string {
	if dir := getenv("OPENCODE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "opencode.json")
	}
	return filepath.Join(xdgConfigHome(getenv), "opencode", "opencode.json")
}

func authPath(getenv func(string) string) string {
	if dataHome := getenv("OPENCODE_XDG_DATA_HOME"); dataHome != "" {
		return filepath.Join(dataHome, "opencode", "auth.json")
	}
	dataHome := getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home := getenv("HOME")
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataHome, "opencode", "auth.json")
}
