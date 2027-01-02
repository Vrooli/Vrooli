package main

import (
	"bytes"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows ignores POSIX file modes. Apply an explicit, protected DACL at
// creation, before writing any buyer proof, session seed or CI evidence.
func security(directory bool) (*windows.SecurityAttributes, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid.String()
	flags := ""
	if directory {
		flags = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;" + flags + ";FA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func makePrivateDir(name string) error {
	sa, err := security(true)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(p, sa); err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if !ownerOnly(h, sa) {
		return errors.New("CI output needs a protected owner-only directory")
	}
	return nil
}

func createPrivate(name string) (*os.File, error) {
	sa, err := security(false)
	if err != nil {
		return nil, err
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE|windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, 0,
		sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	if !ownerOnly(h, sa) {
		windows.CloseHandle(h)
		return nil, errors.New("this filesystem cannot protect private files")
	}
	return os.NewFile(uintptr(h), name), nil
}

func privateAccess(f *os.File) bool {
	sa, err := security(false)
	return err == nil && ownerOnly(windows.Handle(f.Fd()), sa)
}

func ownerOnly(h windows.Handle, sa *windows.SecurityAttributes) bool {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false
	}
	actual, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	return err == nil && ownerDescriptor(actual, sa.SecurityDescriptor)
}

// The OS may mark the ACL as using automatic inheritance (D:PAI) even
// when protected. Compare the owner and exact access entry independently
// of that bookkeeping bit. An inherited entry is never equivalent.
func ownerDescriptor(actual, want *windows.SECURITY_DESCRIPTOR) bool {
	if actual == nil || !actual.IsValid() {
		return false
	}
	owner, _, err := actual.Owner()
	if err != nil || owner == nil {
		return false
	}
	user, _, err := want.Owner()
	if err != nil || user == nil || !user.Equals(owner) {
		return false
	}
	control, _, err := actual.Control()
	const required = windows.SE_DACL_PRESENT | windows.SE_DACL_PROTECTED
	if err != nil || control&required != required || control&windows.SE_DACL_AUTO_INHERIT_REQ != 0 {
		return false
	}
	expected := singleGrant(want)
	return len(expected) != 0 && bytes.Equal(singleGrant(actual), expected)
}

func singleGrant(sd *windows.SECURITY_DESCRIPTOR) []byte {
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		return nil
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if windows.GetAce(acl, 0, &ace) != nil || ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		return nil
	}
	// The ACE includes the variable-length SID, mask and all inheritance flags.
	return unsafe.Slice((*byte)(unsafe.Pointer(ace)), int(ace.Header.AceSize))
}
