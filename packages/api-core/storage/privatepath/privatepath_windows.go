//go:build windows

package privatepath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// WindowsPrincipals returns the canonical owner and optional runtime SIDs.
// The active thread must already be one of those principals or SYSTEM.
func (p Policy) WindowsPrincipals() (owner, runtime string, err error) {
	if p.RuntimeReadOnly && p.RuntimeTraverseOnly {
		return "", "", errors.New("ambiguous private runtime access policy")
	}
	user, e := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if e != nil {
		return "", "", e
	}
	current := user.User.Sid.String()
	if p.OwnerPrincipal == "" {
		owner = current
	} else {
		owner = strings.TrimPrefix(p.OwnerPrincipal, "sid:")
	}
	if p.RuntimePrincipal != "" {
		runtime = strings.TrimPrefix(p.RuntimePrincipal, "sid:")
	}
	for _, sid := range []string{owner, runtime} {
		if sid != "" {
			parsed, e := windows.StringToSid(sid)
			if e != nil || parsed.String() != sid {
				return "", "", errors.New("invalid private path principal")
			}
		}
	}
	if current != owner && current != runtime && current != "S-1-5-18" {
		return "", "", errors.New("private path operation is outside its explicit owner/runtime principals")
	}
	return owner, runtime, nil
}

// WindowsDescriptor constructs a protected ACL without inheriting other
// accounts' rights from the containing directory.
func (p Policy) WindowsDescriptor() (*windows.SECURITY_DESCRIPTOR, error) {
	owner, runtime, e := p.WindowsPrincipals()
	if e != nil {
		return nil, e
	}
	inherit := "OICI"
	if p.NoInherit {
		inherit = ""
	}
	sddl := "D:P(A;" + inherit + ";FA;;;" + owner + ")(A;" + inherit + ";FA;;;SY)"
	// A token's default object owner can be a group. For current-user
	// storage bind ownership at creation to the same effective user SID
	// as the grant. Explicit service provisioning assigns its owner separately.
	current, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	if owner == current.User.Sid.String() {
		sddl = "O:" + owner + sddl
	}
	if runtime != "" && runtime != owner {
		sddl += fmt.Sprintf("(A;%s;0x%x;;;%s)", inherit, windowsRuntimePrivateRights(p), runtime)
	}
	return windows.SecurityDescriptorFromString(sddl)
}

// VerifyWindowsPath checks ownership and every ACL grant. The caller
// verifies that path still names the expected object after inspection.
func (p Policy) VerifyWindowsPath(path string) error {
	return p.verifyWindowsPath(path, false)
}

// VerifyWindowsOwnerDirectory checks storage to which a single account's
// application writes child files. That account must own the directory and
// have an explicit grant that protects both files and subdirectories.
func VerifyWindowsOwnerDirectory(path string) error {
	return (Policy{}).verifyWindowsPath(path, true)
}

func (p Policy) verifyWindowsPath(path string, storage bool) error {
	owner, runtime, e := p.WindowsPrincipals()
	if e != nil {
		return e
	}
	sd, e := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if e != nil {
		return e
	}
	return p.verifyWindowsAccess(sd, owner, runtime, storage)
}

func (p Policy) verifyWindowsAccess(sd *windows.SECURITY_DESCRIPTOR, owner, runtime string, storage bool) error {
	actual, _, e := sd.Owner()
	if e != nil || actual == nil {
		return errors.Join(errors.New("private Windows path has no owner"), e)
	}
	sid := actual.String()
	if err := p.VerifyOwner(sid, owner, runtime, "S-1-5-18"); err != nil {
		return err
	}
	if storage && sid != owner {
		return errors.New("private storage directory owner differs from the active account")
	}
	acl, _, e := sd.DACL()
	if e != nil || acl == nil {
		return errors.Join(errors.New("private Windows path requires an explicit non-null DACL"), e)
	}
	if acl.AceCount == 0 {
		return errors.New("private Windows path DACL has no owner access")
	}
	coversChildren := false
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if e = windows.GetAce(acl, i, &ace); e != nil {
			return e
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errors.New("private Windows path has an unsupported ACE type")
		}
		if p.NoInherit && ace.Header.AceFlags&(windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE) != 0 {
			return errors.New("private mixed-policy root must not propagate ACLs into its children")
		}
		allowed := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if allowed == owner && ace.Header.AceFlags == windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE {
			coversChildren = true
		}
		if allowed != owner && allowed != runtime && allowed != "S-1-5-18" {
			return fmt.Errorf("private Windows path grants an unapproved principal %s", allowed)
		}
		if allowed == runtime && runtime != owner && ace.Mask&^(windowsRuntimePrivateRights(p)) != 0 {
			return errors.New("private Windows runtime principal has administrative file rights")
		}
	}
	if storage && !coversChildren {
		return errors.New("private storage directory needs an explicit owner grant for child objects")
	}
	return nil
}

func windowsRuntimePrivateRights(p Policy) windows.ACCESS_MASK {
	if p.RuntimeTraverseOnly {
		return 0x1200a0
	}
	if p.RuntimeReadOnly {
		return 0x1200a9
	}
	return 0x1301bf
}

// EnsureWindowsDirectory creates missing private directories and validates
// existing ones without changing their permissions. It never treats 0700
// mode bits as evidence of a Windows access policy.
func (p Policy) EnsureWindowsDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("private directory requires a canonical absolute path")
	}
	info, e := os.Lstat(path)
	if e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("private Windows directory is an alias or non-directory")
		}
		return p.VerifyWindowsPath(path)
	}
	if !os.IsNotExist(e) {
		return e
	}
	parent := filepath.Dir(path)
	if parent == path {
		return e
	}
	// Missing ancestors receive only current-owner/SYSTEM rights, never an
	// implicit service grant to the operator's whole home or runtime root.
	if _, e = os.Lstat(parent); os.IsNotExist(e) {
		if e = (Policy{}).EnsureWindowsDirectory(parent); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	sd, e := p.WindowsDescriptor()
	if e != nil {
		return e
	}
	native, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	attrs := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	e = windows.CreateDirectory(native, &attrs)
	if e != nil && !errors.Is(e, windows.ERROR_ALREADY_EXISTS) {
		return e
	}
	info, e = os.Lstat(path)
	if e != nil {
		return e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("private Windows directory changed during creation")
	}
	return p.VerifyWindowsPath(path)
}

// CreateWindowsFile opens a new file for writing in an already verified directory.
// An elevated administrator token can default new objects to the
// Administrators group. Bind ownership explicitly to the active account at
// creation through the shared private-path policy.
func (p Policy) CreateWindowsFile(path string) (*os.File, error) {
	sd, err := p.WindowsDescriptor()
	if err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
