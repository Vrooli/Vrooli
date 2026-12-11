package forge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToolchainEngineEnvLoadsGeneratedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "toolchain.env")
	if err := os.WriteFile(path, []byte("MODEL_FORGE_PEFT_TRAINER=/opt/model-forge/peft-trainer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "MODEL_FORGE_TOOLCHAIN_ENV" {
			return path
		}
		return ""
	}
	env := toolchainEngineEnv(getenv)
	if got := env.Getenv("MODEL_FORGE_PEFT_TRAINER"); got != "/opt/model-forge/peft-trainer" {
		t.Fatalf("trainer = %q", got)
	}
}

func TestToolchainEngineEnvProcessOverrideWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "toolchain.env")
	if err := os.WriteFile(path, []byte("MODEL_FORGE_PEFT_TRAINER=/opt/from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "MODEL_FORGE_TOOLCHAIN_ENV" {
			return path
		}
		return ""
	}
	t.Setenv("MODEL_FORGE_PEFT_TRAINER", "/opt/from-process")
	env := toolchainEngineEnv(getenv)
	if got := env.Getenv("MODEL_FORGE_PEFT_TRAINER"); got != "/opt/from-process" {
		t.Fatalf("process override = %q", got)
	}
}
