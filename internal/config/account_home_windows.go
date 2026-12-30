package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const systemPrincipal = "sid:S-1-5-18"

func verifyAccountProfile(path string, info os.FileInfo, profile string, user *windows.SID) error {
	h, release, err := openWindowsPrivateObject(path, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, info)
	if err != nil {
		return err
	}
	defer release()
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	return verifyProvisionedProfile(path, profile, user, sd)
}

// OperatorHomePrincipal returns the private-storage owner for an explicitly
// configured logical operator home. Ordinary homes keep their native owner,
// including delegated service-owned homes. A Windows profile that retains
// SYSTEM ownership is not a private user: require the active account's
// provisioned-profile proof and return that verified account SID instead.
func OperatorHomePrincipal(path string, info os.FileInfo) (string, error) {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("invalid account directory")
	}
	owner, err := PrivatePathOwner(path, info)
	if err != nil {
		return "", err
	}
	return operatorHomePrincipalForOwner(owner, func() (string, error) {
		token, err := windows.OpenCurrentProcessToken()
		if err != nil {
			return "", err
		}
		defer token.Close()
		user, err := token.GetTokenUser()
		if err != nil {
			return "", err
		}
		profile, err := token.GetUserProfileDirectory()
		if err != nil {
			return "", err
		}
		if err := verifyAccountProfile(path, info, profile, user.User.Sid); err != nil {
			return "", err
		}
		return "sid:" + user.User.Sid.String(), nil
	})
}

func operatorHomePrincipalForOwner(owner string, verifySystemProfile func() (string, error)) (string, error) {
	if owner != systemPrincipal {
		return owner, nil
	}
	principal, err := verifySystemProfile()
	if err != nil {
		return "", err
	}
	if principal == "" || principal == systemPrincipal {
		return "", errors.New("SYSTEM-owned home has no verified user principal")
	}
	return principal, nil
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
