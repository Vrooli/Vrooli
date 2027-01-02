//go:build windows

package securestore

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRestrictCredentialDirectorySetsProtectedInheritableDACL(t *testing.T) {
	dir := t.TempDir()
	if err := RestrictCredentialDirectory(dir); err != nil {
		t.Fatalf("RestrictCredentialDirectory: %v", err)
	}

	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo: %v", err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatalf("security descriptor control: %v", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatal("credential directory DACL is not protected")
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatalf("credential directory DACL: %v", err)
	}
	wantInheritance := uint8(windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE)
	if acl.AceCount < 3 {
		t.Fatalf("credential directory DACL has %d ACEs, want user, SYSTEM, and Administrators", acl.AceCount)
	}
	for index := uint32(0); index < uint32(acl.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, index, &ace); err != nil {
			t.Fatalf("GetAce(%d): %v", index, err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&wantInheritance != wantInheritance {
			t.Errorf("ACE %d has type %d and flags %#x, want allow ACE with inheritable child permissions", index, ace.Header.AceType, ace.Header.AceFlags)
		}
	}

	child := filepath.Join(dir, "secret.bin")
	if err := os.WriteFile(child, []byte("secret"), 0o600); err != nil {
		t.Fatalf("create child credential file: %v", err)
	}
	childSD, err := windows.GetNamedSecurityInfo(child, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo(child): %v", err)
	}
	childACL, _, err := childSD.DACL()
	if err != nil {
		t.Fatalf("child credential DACL: %v", err)
	}
	for index := uint32(0); index < uint32(childACL.AceCount); index++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(childACL, index, &ace); err != nil {
			t.Fatalf("GetAce(child, %d): %v", index, err)
		}
		if ace.Header.AceFlags&windows.INHERITED_ACE == 0 {
			t.Errorf("child ACE %d is not inherited from the private credential directory", index)
		}
	}
}
