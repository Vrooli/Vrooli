package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant/serving"
)

// cliOllamaInventory reads the Ollama owner's live inventory through its
// supported resource CLI. The default binary is resource-ollama; set
// MODEL_FORGE_OLLAMA_CLI to pin a different owner build.
type cliOllamaInventory struct {
	getenv func(string) string
}

func (c cliOllamaInventory) LookupModel(ctx context.Context, name string) (serving.OllamaModel, error) {
	getenv := c.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	binary := strings.TrimSpace(getenv("MODEL_FORGE_OLLAMA_CLI"))
	if binary == "" {
		binary = "resource-ollama"
	}
	command := exec.CommandContext(ctx, binary, "models", "inventory", "--json")
	command.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return serving.OllamaModel{}, fmt.Errorf("%s models inventory: %w: %s", binary, err, strings.TrimSpace(stderr.String()))
	}
	var response struct {
		Models []serving.OllamaModel `json:"models"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		return serving.OllamaModel{}, fmt.Errorf("decode %s models inventory: %w", binary, err)
	}
	for _, model := range response.Models {
		if model.Name == name {
			if strings.TrimSpace(model.Digest) == "" {
				return serving.OllamaModel{}, errors.New("installed tag has no inventory digest")
			}
			return model, nil
		}
	}
	names := make([]string, 0, len(response.Models))
	for _, model := range response.Models {
		names = append(names, model.Name)
	}
	return serving.OllamaModel{}, fmt.Errorf("tag %q is not installed (available: %s)", name, strings.Join(names, ", "))
}
