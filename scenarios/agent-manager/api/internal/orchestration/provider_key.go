// Responsibility: hand a harness the key of the provider its model runs on.
package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// providerKey is where the key of one provider is kept, and the variable in which
// the harness wants it.
type providerKey struct{ provider, logicalID, field, env string }

type launchPreparer = func(context.Context, *runner.LaunchRequest) (func(), error)

// readProviderKey asks the credential store of this computer. Tests replace it.
var readProviderKey = func(key providerKey) (string, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return "", err
	}
	identity, err := credentialauthority.ParseIdentity(key.logicalID)
	if err != nil {
		return "", err
	}
	return authority.Require(identity, key.field)
}

// withProviderKey gives the process the key of the provider that its model names
// ("openrouter/..."), from the credential store and at the moment it starts. So a
// key that a person just added counts at once, a removed one is gone, and no copy
// of it lies in the harness's own files. Without a key in the store the harness
// uses its own sign-in.
func withProviderKey(root string, runID uuid.UUID, config func() *domain.RunConfig, next launchPreparer) launchPreparer {
	return func(ctx context.Context, req *runner.LaunchRequest) (func(), error) {
		// Read now: a fallback may have chosen another harness since.
		if using := config(); using == nil {
			return next(ctx, req)
		} else if err := addProviderKey(root, runID, using.RunnerType, req); err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func addProviderKey(root string, runID uuid.UUID, harness domain.RunnerType, req *runner.LaunchRequest) error {
	if req == nil || harness != domain.RunnerTypeOpenCode {
		return nil
	}
	key, known, err := providerKeyFor(filepath.Join(harnessResourcesDir(), string(harness)), modelArgument(req.Args))
	if err != nil {
		return fmt.Errorf("find the key of the model's provider: %w", err)
	}
	if !known {
		return nil
	}
	for _, item := range req.Env {
		if name, value, _ := strings.Cut(item, "="); name == key.env && value != "" {
			return nil // The run brings its own.
		}
	}
	value, err := readProviderKey(key)
	switch {
	case errors.Is(err, credentialauthority.ErrUnconfigured), errors.Is(err, credentialauthority.ErrProviderAbsent):
		return nil
	case errors.Is(err, credentialauthority.ErrProviderUnavailable), err != nil:
		obs.Component("provider-key").Warn("the credential store does not answer, so the harness uses its own sign-in", "provider", key.provider, "error", err)
		return nil
	}
	// OpenCode takes this file in when its database is new, and what it took in
	// wins over the variable.
	runDir, err := runstate.RunDir(root, runID)
	if err != nil {
		return err
	}
	if err := withoutProvider(filepath.Join(openCodeRunDataHome(runDir), "opencode", "auth.json"), key.provider); err != nil {
		return fmt.Errorf("leave an older key out: %w", err)
	}
	req.Env = append(append([]string(nil), req.Env...), key.env+"="+value)
	return nil
}

func modelArgument(args []string) string {
	for index, arg := range args {
		if model, found := strings.CutPrefix(arg, "--model="); found {
			return model
		}
		if (arg == "--model" || arg == "-m") && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

// providerKeyFor reads from the harness's own files which key a model needs: its
// model policy names the provider and the variable, its manifest where the key is
// kept.
func providerKeyFor(folder, model string) (providerKey, bool, error) {
	provider, _, named := strings.Cut(model, "/")
	if !named {
		return providerKey{}, false, nil
	}
	var policy struct {
		Billing struct {
			Sources []struct {
				ID  string `json:"id"`
				Key string `json:"credential_key"`
			} `json:"sources"`
		} `json:"billing"`
	}
	var manifest struct {
		Credentials struct {
			Descriptors []struct {
				LogicalID string `json:"logical_id"`
				Field     string `json:"field"`
				Env       string `json:"env"`
			} `json:"descriptors"`
		} `json:"credentials"`
	}
	for name, into := range map[string]any{"model-policy.json": &policy, "resource.json": &manifest} {
		content, err := os.ReadFile(filepath.Join(folder, name)) // #nosec G304 -- a source file of this repository.
		if err != nil {
			return providerKey{}, false, err
		}
		if err := json.Unmarshal(content, into); err != nil {
			return providerKey{}, false, fmt.Errorf("read %s: %w", name, err)
		}
	}
	for _, source := range policy.Billing.Sources {
		if source.ID != provider || source.Key == "" {
			continue
		}
		for _, at := range manifest.Credentials.Descriptors {
			if at.Env == source.Key {
				return providerKey{provider: provider, logicalID: at.LogicalID, field: at.Field, env: at.Env}, true, nil
			}
		}
	}
	return providerKey{}, false, nil
}

// withoutProvider replaces the run's link to the shared sign-ins with a private
// file without this provider. The shared file stays as it is.
func withoutProvider(path, provider string) error {
	content, err := os.ReadFile(path) // #nosec G304 -- in the run's own folder.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept map[string]json.RawMessage
	if err := json.Unmarshal(content, &kept); err != nil {
		return err
	}
	if _, there := kept[provider]; !there {
		return nil
	}
	delete(kept, provider)
	if content, err = json.Marshal(kept); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o600)
}
