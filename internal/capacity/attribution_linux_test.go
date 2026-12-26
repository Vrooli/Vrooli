//go:build linux

package capacity

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestParseCgroupContainerIDLinuxLayouts(t *testing.T) {
	id := "abc123abc123abc123abc123abc123abc123abc123abc123abc123abc1234567"
	cases := []string{
		"12:devices:/docker/" + id,
		"0::/system.slice/docker-" + id + ".scope",
		"0::/kubepods/besteffort/pod123/" + id,
	}
	for _, in := range cases {
		got, ok := parseCgroupContainerID(in)
		if !ok || got != id {
			t.Errorf("parseCgroupContainerID(%q) = %q,%v want %q,true", in, got, ok, id)
		}
	}
	if _, ok := parseCgroupContainerID("0::/system.slice/sshd.service"); ok {
		t.Error("non-container cgroup should not yield an id")
	}
}

func TestProcCgroupSourceReadsProc(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	root := t.TempDir()
	pidDir := filepath.Join(root, strconv.Itoa(4242))
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pidDir, "cgroup"), []byte("0::/system.slice/docker-"+id+".scope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := procCgroupSource{procRoot: root}
	got, ok := src.ContainerID(4242)
	if !ok || got != id {
		t.Errorf("ContainerID(4242) = %q,%v want %q,true", got, ok, id)
	}
	if _, ok := src.ContainerID(9999); ok {
		t.Error("missing pid should not resolve a container")
	}
}

func TestLM16OwnerFixAttributesNativeResourceGPUWorker(t *testing.T) {
	root := t.TempDir()
	pidDir := filepath.Join(root, strconv.Itoa(4104407))
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	contents := "0::/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-services.slice/vrooli-service-resource-nemotron-stt-service-80c6be1d20ef43e6.scope\n"
	if err := os.WriteFile(filepath.Join(pidDir, "cgroup"), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}

	owner, ok := (procSystemdResourceSource{procRoot: root}).ResourceOwnerID(4104407)
	if !ok || owner != "nemotron-stt" {
		t.Fatalf("ResourceOwnerID(4104407) = %q, %v; want nemotron-stt, true", owner, ok)
	}

	attr := DockerAttributor{
		Cgroup:         procCgroupSource{procRoot: root},
		NativeResource: procSystemdResourceSource{procRoot: root},
	}
	got := attr.Attribute(t.Context(), 4104407)
	if got.OwnerKind != OwnerKindResource || got.OwnerID != "nemotron-stt" {
		t.Fatalf("attribution = %+v, want resource:nemotron-stt", got)
	}

	snapshot := hostinventory.Snapshot{
		GPUProcesses: []hostinventory.GPUProcess{{GPUIndex: 0, PID: 4104407, ProcessName: "nemo-speech", UsedBytes: 998244352}},
	}
	claim := CapacityClaim{ClaimID: "nemotron-claim", OwnerID: "nemotron-stt", OwnerKind: OwnerKindResource, ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), AmountBytes: 1610612736, Status: StatusGranted}
	findings := Reconcile(context.Background(), snapshot, []CapacityClaim{claim}, attr, DefaultPolicy(), nil)
	if len(findings) != 1 || findings[0].Class != FindingClaimed || findings[0].OwnerID != "nemotron-stt" {
		t.Fatalf("reconcile findings = %+v, want one claimed nemotron-stt consumer", findings)
	}
}

func TestParseSystemdResourceOwnerIDRejectsUnmanagedService(t *testing.T) {
	if owner, ok := parseSystemdResourceOwnerID("0::/system.slice/sshd.service\n"); ok || owner != "" {
		t.Fatalf("owner = %q, %v; unmanaged service must remain unknown", owner, ok)
	}
}
