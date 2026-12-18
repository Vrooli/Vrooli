package opencodeversion

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// applyOpenCodeStepLimit resolves the effective default in the target directory
// before merging only that agent's steps into the existing inline config.
func ApplyStepLimit(path, dir string, args, env []string, limit int) ([]string, []string, error) {
	agent := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--agent" && i+1 < len(args) {
			agent = args[i+1]
			i++
		} else if strings.HasPrefix(args[i], "--agent=") {
			agent = strings.TrimPrefix(args[i], "--agent=")
		}
	}
	if agent == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		debugArgs := []string{"debug", "config"}
		if majorForSteps(path) >= 2 {
			debugArgs = append(debugArgs, "--standalone")
		}
		cmd := exec.CommandContext(ctx, path, debugArgs...)
		cmd.Dir = dir
		cmd.Env = env
		data, err := cmd.Output()
		if err != nil {
			return nil, nil, errors.New("could not resolve OpenCode default agent for step limit")
		}
		agent, err = openCodeDefaultAgent(data)
		if err != nil {
			return nil, nil, err
		}
	}
	content, err := mergeOpenCodeSteps(environmentValue(env, "OPENCODE_CONFIG_CONTENT"), agent, limit)
	if err != nil {
		return nil, nil, err
	}
	return args, withEnvironmentValue(env, "OPENCODE_CONFIG_CONTENT", content), nil
}

func openCodeDefaultAgent(data []byte) (string, error) {
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) == nil && object != nil {
		var name string
		if raw, ok := object["default_agent"]; ok {
			if json.Unmarshal(raw, &name) != nil || strings.TrimSpace(name) == "" {
				return "", errors.New("invalid OpenCode default agent")
			}
		}
		if name == "" {
			name = "build"
		}
		return name, nil
	}
	var sources []struct {
		Info map[string]json.RawMessage `json:"info"`
	}
	if json.Unmarshal(data, &sources) != nil || sources == nil {
		return "", errors.New("could not read OpenCode configuration for step limit")
	}
	name := "build"
	for _, source := range sources {
		if raw, ok := source.Info["default_agent"]; ok {
			if json.Unmarshal(raw, &name) != nil || strings.TrimSpace(name) == "" {
				return "", errors.New("invalid OpenCode default agent")
			}
		}
	}
	return name, nil
}

func mergeOpenCodeSteps(existing, agent string, limit int) (string, error) {
	doc := map[string]json.RawMessage{}
	if strings.TrimSpace(existing) != "" {
		if json.Unmarshal([]byte(existing), &doc) != nil || doc == nil {
			return "", errors.New("OPENCODE_CONFIG_CONTENT must be a JSON object")
		}
	}
	agents := map[string]json.RawMessage{}
	if raw, ok := doc["agent"]; ok {
		if json.Unmarshal(raw, &agents) != nil || agents == nil {
			return "", errors.New("OpenCode agent configuration must be an object")
		}
	}
	profile := map[string]json.RawMessage{}
	if raw, ok := agents[agent]; ok {
		if json.Unmarshal(raw, &profile) != nil || profile == nil {
			return "", errors.New("OpenCode selected agent configuration must be an object")
		}
	}
	profile["steps"], _ = json.Marshal(limit)
	agents[agent], _ = json.Marshal(profile)
	doc["agent"], _ = json.Marshal(agents)
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", errors.New("could not encode OpenCode configuration")
	}
	return string(encoded), nil
}

func majorForSteps(path string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return 1
	}
	if major, ok := ParseMajor(string(out)); ok {
		return major
	}
	return 1
}
func environmentValue(env []string, key string) string {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix)
		}
	}
	return ""
}
func withEnvironmentValue(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, v := range env {
		if !strings.HasPrefix(v, prefix) {
			out = append(out, v)
		}
	}
	return append(out, prefix+value)
}
