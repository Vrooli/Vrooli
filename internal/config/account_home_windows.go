package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// VerifyAccountHome distinguishes a Windows provisioned profile from a
// private storage directory. Windows can retain ownership of the profile.
// Its owner never becomes the app principal or an app data owner.
func VerifyAccountHome(path string, info os.FileInfo, principal string) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid account directory")
	}
	owner, err := PrivatePathOwner(path, info)
	if err != nil || owner == principal {
		return err
	}
	if owner != "sid:S-1-5-18" {
		return errors.New("unexpected profile owner")
	}

	// Neither HOME nor USERPROFILE establishes the identity of a SYSTEM-owned
	// directory. Ask Windows for the profile associated with the process token.
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	if principal != "sid:"+user.User.Sid.String() {
		return errors.New("profile token differs from the active account")
	}
	profile, err := token.GetUserProfileDirectory()
	if err != nil {
		return err
	}
	h, release, err := openWindowsPrivateObject(path, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, info)
	if err != nil {
		return err
	}
	defer release()
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	return verifyProvisionedProfile(path, profile, user.User.Sid, sd)
}

func verifyProvisionedProfile(path, profile string, user *windows.SID, sd *windows.SECURITY_DESCRIPTOR) error {
	if !filepath.IsAbs(profile) || !strings.EqualFold(path, filepath.Clean(profile)) {
		return errors.New("directory differs from the account profile")
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return errors.New("profile owner changed")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return errors.New("profile access list is unavailable")
	}
	const readOnly = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE | windows.GENERIC_READ | windows.GENERIC_EXECUTE
	var accountAccess bool
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errors.New("unrecognized profile access entry")
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		switch {
		case sid.Equals(user):
			if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 && ace.Mask != 0 {
				accountAccess = true
			}
		case sid.IsWellKnown(windows.WinLocalSystemSid), sid.IsWellKnown(windows.WinBuiltinAdministratorsSid):
		case ace.Mask & ^windows.ACCESS_MASK(readOnly) != 0:
			return errors.New("another principal may change the profile")
		}
	}
	if !accountAccess {
		return errors.New("profile has no account grant")
	}
	return nil
}
