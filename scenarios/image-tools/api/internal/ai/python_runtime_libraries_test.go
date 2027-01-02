package ai

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInferenceCommandAddsPrivateNvidiaLibraryDirectories(t *testing.T) {
	t.Setenv("LD_LIBRARY_PATH", "/host/cuda/lib")
	venv := t.TempDir()
	lib := filepath.Join(venv, "lib", "python3.12", "site-packages", "nvidia", "cu13", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	python := filepath.Join(venv, "bin", "python")
	cmd := inferenceCommand(withPythonRuntime(context.Background(), python), "/bin/true")
	for _, value := range cmd.Env {
		if strings.HasPrefix(value, "LD_LIBRARY_PATH=") {
			got := strings.TrimPrefix(value, "LD_LIBRARY_PATH=")
			if !strings.HasPrefix(got, lib+string(os.PathListSeparator)) || !strings.HasSuffix(got, "/host/cuda/lib") {
				t.Fatalf("LD_LIBRARY_PATH = %q", got)
			}
			return
		}
	}
	t.Fatal("inference command omitted LD_LIBRARY_PATH")
}

func TestProbeONNXCUDAUsesPrivateNvidiaLibraryDirectories(t *testing.T) {
	t.Setenv("CUDA_VISIBLE_DEVICES", "GPU-probe-test")
	venv := t.TempDir()
	lib := filepath.Join(venv, "lib", "python3.12", "site-packages", "nvidia", "cu13", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	python := filepath.Join(venv, "bin", "python")
	if err := os.MkdirAll(filepath.Dir(python), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \":$LD_LIBRARY_PATH:\" in *\"" + lib + "\"*) if [ \"$CUDA_VISIBLE_DEVICES\" = GPU-probe-test ]; then echo cuda-ready; else echo cpu-only; fi;; *) echo cpu-only;; esac\n"
	if err := os.WriteFile(python, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if probeONNXCUDA(context.Background(), python) != gpuReady {
		t.Fatal("ONNX CUDA probe did not receive the venv's private CUDA library path")
	}
}

func TestManagedPythonUsesPinnedPackagesBeforeInheritedSitePackages(t *testing.T) {
	for _, layout := range []struct {
		name, interpreter, packages string
	}{
		{"posix", "bin/python", "lib/python3.12/site-packages"},
		{"windows", "Scripts/python.exe", "Lib/site-packages"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			root := t.TempDir()
			python := filepath.Join(root, filepath.FromSlash(layout.interpreter))
			managed := filepath.Join(root, filepath.FromSlash(layout.packages))
			if err := os.MkdirAll(managed, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "pyvenv.cfg"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			site := filepath.Join(t.TempDir(), "site-packages")
			shared := filepath.Join(t.TempDir(), "dist-packages")
			sidecar := filepath.Join(t.TempDir(), "sidecar")
			extension := filepath.Join(t.TempDir(), "custom-source")
			sep := string(os.PathListSeparator)
			inherited := strings.Join([]string{sidecar, site, extension, managed, shared}, sep)
			t.Setenv("PYTHONPATH", inherited)

			ctx := context.Background()
			commands := map[string]*exec.Cmd{
				"probe":  pythonProbeCommand(ctx, python),
				"worker": inferenceCommand(withPythonRuntime(ctx, python), python),
			}
			want := "PYTHONPATH=" + strings.Join([]string{sidecar, extension, managed, site, shared}, sep)
			for use, command := range commands {
				got := ""
				for _, entry := range command.Env {
					if strings.HasPrefix(entry, "PYTHONPATH=") {
						got = entry
						break
					}
				}
				if got != want {
					t.Errorf("%s search path = %q, want %q", use, got, want)
				}
			}
			unmanaged := filepath.Join(t.TempDir(), "bin", "python")
			for _, entry := range pythonProbeCommand(ctx, unmanaged).Env {
				if strings.HasPrefix(entry, "PYTHONPATH=") && entry != "PYTHONPATH="+inherited {
					t.Errorf("unmanaged runtime search path changed: %q", entry)
				}
			}
		})
	}
}
