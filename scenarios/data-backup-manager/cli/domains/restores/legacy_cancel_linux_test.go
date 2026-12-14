//go:build linux

package restores

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLegacyBridgeStopsExactKopiaLeafAndOldWorkerPersistsFailure(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "helper.go")
	const program = `package main
import (
  "fmt"; "os"; "os/exec"; "path/filepath"; "strings"; "time"
)
func val(args []string, key string) string { for i:=0;i+1<len(args);i++ { if args[i]==key { return args[i+1] } }; return "" }
func main() {
  role:=filepath.Base(os.Args[0]); dir:=os.Getenv("DB3_TEST_BIN_DIR")
  switch role {
  case "data-backup-manager-api":
    id,snap,target,status:=os.Args[2],os.Args[3],os.Args[4],os.Args[5]; _=id; _=snap
    cmd:=exec.Command(filepath.Join(dir,"resource-kopia"),"snapshot","restore","--repo","baseline-safety","--snapshot",snap,"--target",target)
    cmd.Args=append([]string{"resource-kopia"},cmd.Args[1:]...)
    if err:=cmd.Run(); err!=nil { _=os.RemoveAll(filepath.Dir(target)); _=os.WriteFile(status,[]byte("FAILED: "+err.Error()),0600); return }
    _=os.WriteFile(status,[]byte("VERIFIED"),0600)
  case "resource-kopia":
    snap,target:=val(os.Args,"--snapshot"),val(os.Args,"--target")
    config:=filepath.Join(dir,"config","vrooli","resources","kopia","repos","baseline-safety","repository.config")
    cmd:=exec.Command(filepath.Join(dir,"kopia"),"--config-file",config,"snapshot","restore",snap,target)
    cmd.Args=append([]string{"kopia"},cmd.Args[1:]...)
    if err:=cmd.Run(); err!=nil { os.Exit(1) }
  case "kopia":
    target:=os.Args[len(os.Args)-1]; _=os.MkdirAll(target,0700)
    f,err:=os.OpenFile(filepath.Join(target,"writer"),os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600); if err!=nil { os.Exit(2) }; defer f.Close()
    for { _,_=fmt.Fprintln(f,time.Now().UnixNano()); _=f.Sync(); time.Sleep(20*time.Millisecond) }
  default: fmt.Fprintln(os.Stderr,"unknown helper role",role,strings.Join(os.Args," ")); os.Exit(3)
  }
}`
	if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"data-backup-manager-api", "resource-kopia", "kopia"} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, name), source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build fake %s: %v: %s", name, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(binDir, "config", "vrooli", "resources", "kopia", "repos", "baseline-safety"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "config", "vrooli", "resources", "kopia", "repos", "baseline-safety", "repository.config"), []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := "052e976b-30cc-4d24-9660-d0246055c729"
	snapshot := "snapshot-legacy"
	target := filepath.Join(root, ".vrooli-data-backup-manager-scratch", "verify", "dbm-verify-"+id, "dbm-verify-snapshot")
	statusPath := filepath.Join(root, "restore-status")
	api := exec.Command(filepath.Join(binDir, "data-backup-manager-api"), "--helper-api", id, snapshot, target, statusPath)
	api.Env = append(os.Environ(), "DB3_TEST_BIN_DIR="+binDir)
	api.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := api.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if api.Process != nil {
			_ = api.Process.Kill()
		}
		_, _ = api.Process.Wait()
	})
	deadline := time.Now().Add(5 * time.Second)
	var writer legacyWriter
	for time.Now().Before(deadline) {
		writer, _ = locateLegacyScratchWriter("/proc", api.Process.Pid, id, snapshot, "baseline-safety", target)
		if writer.KopiaPID > 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if writer.KopiaPID < 2 {
		t.Fatal("did not locate unique fake legacy restore process tree")
	}
	if _, err := locateLegacyScratchWriter("/proc", api.Process.Pid, id, "wrong-snapshot", "baseline-safety", target); err == nil {
		t.Fatal("mismatched snapshot was accepted")
	}
	receipt := filepath.Join(root, "audit.jsonl")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, pending, err := cancelLegacyScratchWriter(ctx, api.Process.Pid, id, snapshot, "baseline-safety", target, receipt, "test bounded compatibility bridge", func(context.Context) (bool, error) {
		b, e := os.ReadFile(statusPath)
		return e == nil && strings.HasPrefix(string(b), "FAILED:"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("bridge returned pending although fake legacy owner completed failure and cleanup")
	}
	if got.KopiaPID != writer.KopiaPID || got.ResourcePID != writer.ResourcePID {
		t.Fatalf("bridge selected a different process: got=%+v want=%+v", got, writer)
	}
	contents, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"validated_exact_legacy_scratch_writer", "sending_sigterm_to_pinned_kopia_pid_only", "owning_worker_persisted_terminal_and_removed_scratch"} {
		if !strings.Contains(string(contents), want) {
			t.Fatalf("receipt missing %q: %s", want, contents)
		}
	}
	if _, err := os.Stat(filepath.Dir(target)); !os.IsNotExist(err) {
		t.Fatalf("old worker did not remove operation scratch: %v", err)
	}
	if err := api.Wait(); err != nil {
		t.Fatalf("old API worker process: %v", err)
	}
}
