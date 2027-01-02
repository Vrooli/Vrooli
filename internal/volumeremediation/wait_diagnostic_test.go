package volumeremediation

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiagnoseLinuxWaitValidatesIdentityAndBoundsEvidence(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "123", "task", "456")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "123", "fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "status"), []byte("Name:\ttest\nState:\tD (disk sleep)\nTgid:\t123\nPid:\t456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "wchan"), []byte("io_schedule\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/media/user/Elements/backup.img", filepath.Join(root, "123", "fd", "7")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/media/user/Elements-old/file", filepath.Join(root, "123", "fd", "8")); err != nil {
		t.Fatal(err)
	}

	d, err := diagnoseLinuxWait(root, 123, 456, "/media/user/Elements")
	if err != nil {
		t.Fatal(err)
	}
	if !d.TaskValidated || d.TaskState != "D (disk sleep)" || d.WaitChannel != "io_schedule" || d.ExactBlockerKnown {
		t.Fatalf("diagnostic = %+v", d)
	}
	if len(d.MountDescriptors) != 1 || d.MountDescriptors[0] != "7 -> /media/user/Elements/backup.img" {
		t.Fatalf("mount descriptors = %#v", d.MountDescriptors)
	}
}

func TestDiagnoseLinuxWaitRejectsMismatchedTaskAndInvalidIDs(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "123", "task", "456")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "status"), []byte("Tgid:\t123\nPid:\t457\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := diagnoseLinuxWait(root, 123, 456, ""); err == nil {
		t.Fatal("mismatched PID/TID accepted")
	}
	if _, err := diagnoseLinuxWait(root, 0, 456, ""); err == nil {
		t.Fatal("zero PID accepted")
	}
}

func TestDiagnoseLinuxWaitBoundsDescriptorEnumeration(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "123", "task", "456")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	fdRoot := filepath.Join(root, "123", "fd")
	if err := os.MkdirAll(fdRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "status"), []byte("Tgid:\t123\nPid:\t456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < waitDiagnosticMaxFDs+10; i++ {
		link := filepath.Join(fdRoot, fmt.Sprintf("%03d", i))
		if err := os.Symlink(fmt.Sprintf("/media/user/Elements/file-%03d", i), link); err != nil {
			t.Fatal(err)
		}
	}
	d, err := diagnoseLinuxWait(root, 123, 456, "/media/user/Elements")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.MountDescriptors) != waitDiagnosticMaxFDs || !d.DescriptorsTruncated {
		t.Fatalf("descriptor list length=%d truncated=%t; want %d and true", len(d.MountDescriptors), d.DescriptorsTruncated, waitDiagnosticMaxFDs)
	}
}
