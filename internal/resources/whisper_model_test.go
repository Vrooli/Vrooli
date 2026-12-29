package resources

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestWhisperWorkerSelection(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	original, err := manifestpkg.Load(filepath.Join(root, "resources/whisper/resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selectWhisperWorker(original, capacity.FitResourceChoice{Tunables: map[string]any{capacity.WhisperModelTunable: "../medium-model"}}); err == nil {
		t.Fatal("invalid selection accepted")
	}
	for _, name := range []string{"medium", "small"} {
		t.Run(name, func(t *testing.T) {
			choice := capacity.FitResourceChoice{}
			if name != "small" {
				choice.Tunables = map[string]any{capacity.WhisperModelTunable: name + "-model"}
			}
			m, err := selectWhisperWorker(original, choice)
			if err != nil {
				t.Fatal(err)
			}
			model := m.Acceleration.Claim.Profile.Model
			ctx := context.WithValue(context.Background(), whisperLaunchModelKey{}, model)
			ctx = context.WithValue(ctx, managedServiceBackendKey{}, managedServiceBackend{resource: "whisper", backend: accel.BackendCPU})
			data := os.Getenv("TEST_WHISPER_INSTALLED_DATA")
			if data == "" {
				data = t.TempDir()
			}
			env := renderManagedServiceEnvironment([]string{"RESOURCE_DATA_DIR=" + data}, manifestpkg.ServiceEnvironment(m))
			args, err := managedServiceLaunchArguments(ctx, m, env)
			if err != nil {
				t.Fatal(err)
			}
			file := "ggml-" + name + ".bin"
			if model.Name != file || !slices.Contains(args, filepath.Join(data, "models", file)) || !slices.Contains(args, "--no-gpu") {
				t.Fatalf("launch mismatch %v %v", args, model)
			}
			if original.Acceleration.Claim.Profile.Model.Name != "ggml-small.bin" || original.ManagedService.Environment["WHISPER_MODEL_PATH"] != "${RESOURCE_DATA_DIR}/models/ggml-small.bin" {
				t.Fatal("mutated source manifest")
			}
			if _, release, err := verifyWhisperLaunchData(ctx, nil, m, env, []string{"-m", filepath.Join(data, "unlisted.bin")}); err == nil {
				release()
				t.Fatal("unbound launch accepted")
			} else {
				release()
			}
			if os.Getenv("TEST_WHISPER_INSTALLED_DATA") != "" {
				home, _ := os.UserHomeDir()
				verified, release, err := verifyWhisperLaunchData(ctx, &Controller{Root: root, Home: home}, m, env, args)
				defer release()
				if err != nil || verified == nil || verified.Name != name+"-model" || verified.SHA256 != model.Digest {
					t.Fatalf("installed file %v %v", verified, err)
				}
			}
		})
	}
}
