package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	// localRole is the way of working that runs on a model of this computer.
	localRole = "code.local"
	// localPreparation bounds a preparation that may download the model.
	localPreparation = 45 * time.Minute
)

type localPreparationReceipt struct {
	Status        string               `json:"status"`
	Runtime       string               `json:"runtime"`
	Role          string               `json:"role"`
	Model         string               `json:"model"`
	SelectedModel string               `json:"selected_model"`
	Source        *cliutil.ModelSource `json:"model_source"`
}

type localPreparer = func(ctx context.Context, name string, args ...string) ([]byte, error)

// withLocalModel makes the model of this computer ready before a run or a
// follow-up starts, and returns the run's environment.
func (r *Runner) withLocalModel(ctx context.Context, runID uuid.UUID, cfg *domain.RunConfig, environment map[string]string, sink runner.EventSink) (map[string]string, error) {
	if r.codec.Type() != domain.RunnerTypeOpenCode {
		return environment, nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, localPreparation)
		defer cancel()
	}
	say := func(text string) {
		if sink != nil {
			_ = sink.Emit(domain.NewLogEvent(runID, "info", text))
		}
	}
	return prepareLocalModel(ctx, cfg, environment, say, runLocalPreparation)
}

// prepareLocalModel joins Agent Manager to the preparation that OpenCode's
// resource owns. It runs only for a model of this computer; what the run may do
// stays Agent Manager's and is not touched.
//
// An Ollama model is used for this run alone, so the person's own OpenCode
// settings stay as they are.
func prepareLocalModel(ctx context.Context, cfg *domain.RunConfig, environment map[string]string, say func(string), run localPreparer) (map[string]string, error) {
	if cfg == nil || cfg.RunnerType != domain.RunnerTypeOpenCode || environment[cliutil.ModelSourceEnvironment] != "" {
		return environment, nil
	}
	runtime, model, _ := strings.Cut(strings.TrimSpace(cfg.Model), "/")
	chosen := domain.ExecutionCandidate{}
	if cfg.PolicySnapshot != nil {
		chosen = cfg.PolicySnapshot.SelectedCandidate
	}
	switch {
	case runtime == "llama-cpp":
	case runtime == "ollama" && chosen.ResourceRole == localRole:
	default:
		return environment, nil
	}
	if chosen.ResourceRole != localRole {
		return nil, fmt.Errorf("managed llama.cpp requires the selected %s resource role", localRole)
	}
	if strings.TrimSpace(chosen.Model) != strings.TrimSpace(cfg.Model) || model == "" {
		return nil, errors.New("the local model of the chosen role is not the model of this run")
	}
	args := []string{"local-model", "prepare", "--role", localRole, "--json"}
	if runtime == "llama-cpp" {
		args = []string{"local-model", "select", "--runtime", runtime, "--role", localRole, "--json"}
	}
	say("Getting the model on this computer ready. The first time it is downloaded, which can take a while.")
	raw, err := run(ctx, "resource-opencode", args...)
	if err != nil {
		return nil, fmt.Errorf("prepare the local model: %w", err)
	}
	var receipt localPreparationReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return nil, fmt.Errorf("decode the local model's receipt: %w", err)
	}
	if receipt.Status != "ready" || receipt.Runtime != runtime || receipt.Role != localRole {
		return nil, errors.New("the local model is not ready")
	}
	if runtime == "llama-cpp" {
		if receipt.SelectedModel != cfg.Model {
			return nil, errors.New("another local model was prepared than this run needs")
		}
		return environment, nil
	}
	if receipt.Model != model || receipt.Source == nil || receipt.Source.Kind != "local" || receipt.Source.Model != model {
		return nil, errors.New("another local model was prepared than this run needs")
	}
	source, err := json.Marshal(receipt.Source)
	if err != nil {
		return nil, err
	}
	environment = maps.Clone(environment)
	if environment == nil {
		environment = map[string]string{}
	}
	environment[cliutil.ModelSourceEnvironment] = string(source)
	return environment, nil
}

func runLocalPreparation(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Asked to stop, it gives its reserved memory back first.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 20 * time.Second
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
