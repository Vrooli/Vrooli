package handlers

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/types"
)

func TestLifecycleControlMountIsOneServerSelectedSocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ctl-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cfg := driverexec.DefaultBwrapConfig()
	if err := addLifecycleControlSocketBind(&cfg, path); err != nil {
		t.Fatal(err)
	}
	if len(cfg.ReadOnlyBinds) != 1 || cfg.ReadOnlyBinds[path] != lifecycleControlSocketDestination {
		t.Fatalf("unexpected read-only bind set: %#v", cfg.ReadOnlyBinds)
	}
	args := driverexec.BuildBwrapArgs(&types.Sandbox{}, cfg)
	found := false
	for i := 0; i+2 < len(args); i++ {
		if args[i] == "--ro-bind" && args[i+1] == path && args[i+2] == lifecycleControlSocketDestination {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Bubblewrap args do not mount only the control socket: %q", args)
	}
	if cfg.Env[lifecycleControlSocketEnv] != lifecycleControlSocketDestination {
		t.Fatalf("socket env = %q", cfg.Env[lifecycleControlSocketEnv])
	}
	for _, unexpected := range []string{"/home/operator", "/run/vrooli"} {
		if _, ok := cfg.ReadOnlyBinds[unexpected]; ok {
			t.Fatalf("unexpected broad bind %q", unexpected)
		}
	}
}

func TestLifecycleControlMountRejectsCallerPathShapes(t *testing.T) {
	cfg := driverexec.DefaultBwrapConfig()
	regular := filepath.Join(t.TempDir(), "not-socket")
	if err := os.WriteFile(regular, []byte("no"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := addLifecycleControlSocketBind(&cfg, regular); err == nil || lifecycleBindFailureCode(err) != "socket_type_invalid" {
		t.Fatalf("non-socket failure = %v, code %q", err, lifecycleBindFailureCode(err))
	}
	if err := addLifecycleControlSocketBind(&cfg, filepath.Join(t.TempDir(), "missing.sock")); err == nil || lifecycleBindFailureCode(err) != "socket_missing" {
		t.Fatalf("missing socket failure = %v, code %q", err, lifecycleBindFailureCode(err))
	}
	if err := addLifecycleControlSocketBind(&cfg, "relative.sock"); err == nil || lifecycleBindFailureCode(err) != "socket_path_invalid" {
		t.Fatalf("relative socket failure = %v, code %q", err, lifecycleBindFailureCode(err))
	}
	if len(cfg.ReadOnlyBinds) != 0 {
		t.Fatalf("rejected path mutated binds: %#v", cfg.ReadOnlyBinds)
	}
}

func TestLifecycleControlMountRejectsProfileAndMaskCollisions(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ctl-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	for name, configure := range map[string]func(*driverexec.BwrapConfig){
		"read-only-profile": func(cfg *driverexec.BwrapConfig) { cfg.ReadOnlyBinds["/source"] = "/tmp" },
		"writable-profile":  func(cfg *driverexec.BwrapConfig) { cfg.ReadWriteBinds["/source"] = "/tmp" },
		"mask":              func(cfg *driverexec.BwrapConfig) { cfg.MaskPaths = []string{"/tmp"} },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := driverexec.DefaultBwrapConfig()
			configure(&cfg)
			if err := addLifecycleControlSocketBind(&cfg, path); err == nil || lifecycleBindFailureCode(err) != "socket_mount_target_overlap" {
				t.Fatalf("collision failure = %v, code %q", err, lifecycleBindFailureCode(err))
			}
			if _, ok := cfg.ReadOnlyBinds[path]; ok {
				t.Fatal("collision failure mutated bind map")
			}
		})
	}
}
