package artwork

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vrooli/api-core/storage"
)

//go:embed prompt_config.v1.json
var promptConfigJSON []byte

type promptConfig struct {
	Version string              `json:"version"`
	Themes  map[string][]string `json:"themes"`
	Finish  string              `json:"finish"`
}

func loadPromptConfig() (promptConfig, string, error) {
	return parsePromptConfig(promptConfigJSON)
}

const maxPromptConfigBytes = 64 << 10

// loadPromptConfigFile reads the local operator-editable prompt themes. The
// embedded JSON remains the source of truth for a new install and is copied
// once with private file permissions; a malformed edit fails closed.
func loadPromptConfigFile(path string) (promptConfig, string, error) {
	if strings.TrimSpace(path) == "" {
		return loadPromptConfig()
	}
	data, err := readPromptConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		if writeErr := storage.WriteFileAtomic(path, promptConfigJSON, 0o600); writeErr != nil {
			return promptConfig{}, "", fmt.Errorf("create prompt config: %w", writeErr)
		}
		data = append([]byte(nil), promptConfigJSON...)
		err = nil
	}
	if err != nil {
		return promptConfig{}, "", fmt.Errorf("read prompt config: %w", err)
	}
	if len(data) > maxPromptConfigBytes {
		return promptConfig{}, "", fmt.Errorf("prompt config exceeds %d bytes", maxPromptConfigBytes)
	}
	return parsePromptConfig(data)
}

func readPromptConfig(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPromptConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPromptConfigBytes {
		return nil, fmt.Errorf("prompt config exceeds %d bytes", maxPromptConfigBytes)
	}
	return data, nil
}

func parsePromptConfig(data []byte) (promptConfig, string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config promptConfig
	if err := decoder.Decode(&config); err != nil {
		return promptConfig{}, "", fmt.Errorf("decode artwork prompt config: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return promptConfig{}, "", errors.New("artwork prompt config must contain exactly one JSON document")
	}
	if err := validatePromptConfig(config); err != nil {
		return promptConfig{}, "", err
	}
	return config, string(data), nil
}

func validatePromptConfig(config promptConfig) error {
	if strings.TrimSpace(config.Version) == "" || strings.TrimSpace(config.Finish) == "" || len(config.Themes) != 4 {
		return errors.New("artwork prompt config is incomplete")
	}
	for _, kind := range []string{"meal", "scene"} {
		for _, appearance := range []string{"light", "evening"} {
			parts, ok := config.Themes[kind+"."+appearance]
			if !ok || len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
				return fmt.Errorf("artwork prompt config is missing theme %s.%s", kind, appearance)
			}
		}
	}
	for key := range config.Themes {
		if key != "meal.light" && key != "meal.evening" && key != "scene.light" && key != "scene.evening" {
			return fmt.Errorf("artwork prompt config has unsupported theme %q", key)
		}
	}
	return nil
}

func (config promptConfig) build(target Target, summary string) string {
	parts := config.Themes[target.Kind+"."+target.Appearance]
	return strings.Join([]string{parts[0], parts[1], config.Finish, summary}, " ")
}
