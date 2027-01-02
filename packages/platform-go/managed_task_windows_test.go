//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// All task inputs are synthetic. Never register or start a scheduled task.
func TestWindowsManagedTaskRequiresExactIdentityAndProtection(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	xml, err := os.ReadFile("testdata/servicedef/windows.vrooli-autoheal.xml")
	if err != nil {
		t.Fatal(err)
	}
	document := strings.ReplaceAll(string(xml), "<UserId>alice</UserId>", "<UserId>"+sid+"</UserId>")
	path := filepath.Join(t.TempDir(), "reviewed.xml")
	if err := os.WriteFile(path, []byte(document), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := readWindowsServiceTask(path)
	if err != nil {
		t.Fatal(err)
	}
	active := WindowsTaskSnapshot{XML: document, SecurityDescriptor: "O:SYG:SYD:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGX;;;" + sid + ")"}
	if err := verifyWindowsServiceTask(active, expected); err != nil {
		t.Fatal(err)
	}
	if expected.Principals[0].UserID != sid {
		t.Fatal("identity comparison rewrote the expected principal")
	}
	for _, change := range []func(*WindowsTaskSnapshot){
		func(s *WindowsTaskSnapshot) { s.XML = strings.ReplaceAll(s.XML, sid, "S-1-5-18") },
		func(s *WindowsTaskSnapshot) { s.XML = strings.ReplaceAll(s.XML, "<Command>", "<Command>C:\\\\other-") },
		func(s *WindowsTaskSnapshot) { s.XML = strings.ReplaceAll(s.XML, "LeastPrivilege", "HighestAvailable") },
		func(s *WindowsTaskSnapshot) {
			s.SecurityDescriptor = strings.ReplaceAll(s.SecurityDescriptor, "GRGX", "GA")
		},
		func(s *WindowsTaskSnapshot) {
			s.SecurityDescriptor = strings.ReplaceAll(s.SecurityDescriptor, "D:P", "D:")
		},
	} {
		changed := active
		change(&changed)
		if err := verifyWindowsServiceTask(changed, expected); err == nil {
			t.Fatal("accepted a replacement task")
		}
	}
	if err := os.WriteFile(path, make([]byte, (256<<10)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWindowsServiceTask(path); err == nil {
		t.Fatal("unbounded task file")
	}
}

func TestWindowsFileReadersPreservePriorStateForRetry(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "node-status.json")
	sibling := filepath.Join(dir, ".vrooli-displaced-node-status.json")
	if err := os.WriteFile(sibling, []byte("independent"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(dest, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	open, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	if err := WriteFileAtomic(dest, []byte("new"), 0600); err == nil {
		t.Fatal("replaced state without delete sharing")
	}
	check := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatal("state changed", err)
		}
	}
	check(dest, "old")
	if err := open.Close(); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(dest, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	check(dest, "new")
	check(sibling, "independent")
}

func TestWindowsManagedTaskRefusesDifferentFileBeforeRegistration(t *testing.T) {
	xml, err := os.ReadFile("testdata/servicedef/windows.vrooli-autoheal.xml")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := parseWindowsTaskDefinition(string(xml))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tasks", "worker.xml")
	options := NativeServiceOptions{Path: path, Content: string(xml)}
	for range 2 {
		if err := keepWindowsServiceDefinition(options, expected); err != nil {
			t.Fatal(err)
		}
	}
	different := strings.ReplaceAll(string(xml), "<UserId>alice</UserId>", "<UserId>someone</UserId>")
	if err := os.WriteFile(path, []byte(different), 0600); err != nil {
		t.Fatal(err)
	}
	if err := keepWindowsServiceDefinition(options, expected); err == nil {
		t.Fatal("replaced a different owner's task definition")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != different {
		t.Fatal("existing file was changed", err)
	}
}
