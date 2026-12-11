//go:build windows

package localhttp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/vrooli/api-core/localprincipal"
	"golang.org/x/sys/windows"
)

// Listen binds a private AF_UNIX socket in the current user's native profile.
// The parent and socket both have owner-only ACLs. A second listener cannot
// reclaim the path until the first has released its exclusive file lock.
func Listen(namespace string) (net.Listener, error) {
	path, releaseDirectory, err := openSocketDirectory(namespace, true)
	if err != nil {
		return nil, err
	}
	var lock windows.Handle
	bound := false
	defer func() {
		if !bound {
			if lock != 0 {
				_ = windows.CloseHandle(lock)
			}
			_ = releaseDirectory()
		}
	}()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	lock, err = lockSocket(path+".lock", user.User.Sid)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("private owner HTTP path is occupied: %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	socket, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("bind Windows private owner HTTP socket: %w", err)
	}
	defer func() {
		if !bound {
			_ = socket.Close()
		}
	}()
	if err := sealSocketACL(path, user.User.Sid); err != nil {
		return nil, fmt.Errorf("Windows private owner HTTP socket ACL: %w", err)
	}
	owner, err := currentOwner()
	if err != nil {
		return nil, err
	}
	if err := probePeerIdentity(socket, path, owner); err != nil {
		return nil, fmt.Errorf("%w: Windows AF_UNIX peer verification failed: %w", ErrUnsupported, err)
	}
	bound = true
	return &listener{UnixListener: socket, owner: owner, release: func() error {
		return errors.Join(windows.CloseHandle(lock), releaseDirectory())
	}}, nil
}

func currentOwner() (localprincipal.Principal, error) { return localprincipal.Current() }

func probePeerIdentity(listener *net.UnixListener, path string, owner localprincipal.Principal) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := dialUnix(ctx, path)
	if err != nil {
		return err
	}
	defer client.Close()
	deadline, _ := ctx.Deadline()
	if err := listener.SetDeadline(deadline); err != nil {
		return err
	}
	server, err := listener.AcceptUnix()
	if err != nil {
		return err
	}
	defer server.Close()
	if err := listener.SetDeadline(time.Time{}); err != nil {
		return err
	}
	return errors.Join(verifyOwner(client, owner), verifyOwner(server, owner))
}

func openSocketDirectory(namespace string, create bool) (string, func() error, error) {
	if namespace == "" {
		return "", nil, errors.New("private owner HTTP namespace is empty")
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", nil, fmt.Errorf("locate Windows LocalAppData: %w", err)
	}
	base = filepath.Clean(base)
	volume := filepath.VolumeName(base)
	if !filepath.IsAbs(base) || len(volume) != 2 || volume[1] != ':' || windows.GetDriveType(windows.StringToUTF16Ptr(volume+`\`)) != windows.DRIVE_FIXED {
		return "", nil, errors.New("private owner HTTP requires LocalAppData on a local fixed drive")
	}
	baseHandle, err := pinDirectory(base, windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return "", nil, err
	}
	var directory windows.Handle
	release := func() error {
		if directory == 0 {
			return windows.CloseHandle(baseHandle)
		}
		return errors.Join(windows.CloseHandle(directory), windows.CloseHandle(baseHandle))
	}
	ok := false
	defer func() {
		if !ok {
			_ = release()
		}
	}()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(base, "VrooliIPC")
	if create {
		sa, err := ownerSecurityAttributes(user.User.Sid, true)
		if err != nil {
			return "", nil, err
		}
		if err := windows.CreateDirectory(windows.StringToUTF16Ptr(dir), sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return "", nil, err
		}
	}
	directory, err = pinDirectory(dir, windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL)
	if err != nil {
		return "", nil, err
	}
	if err := validateOwnerACL(directory, user.User.Sid, true); err != nil {
		return "", nil, fmt.Errorf("private owner HTTP directory is not owner-only: %w", err)
	}
	sum := sha256.Sum256([]byte(namespace))
	name := fmt.Sprintf("%x.sock", sum[:12])
	path := filepath.Join(dir, name)
	if len(path) >= 108 {
		// Windows exposes at most 107 path bytes for non-abstract AF_UNIX
		// addresses. Use the native short alias when the filesystem offers one.
		var short [windows.MAX_PATH]uint16
		n, shortErr := windows.GetShortPathName(windows.StringToUTF16Ptr(dir), &short[0], uint32(len(short)))
		if shortErr == nil && n > 0 && n < uint32(len(short)) {
			path = filepath.Join(windows.UTF16ToString(short[:n]), name)
		}
		if len(path) >= 108 {
			return "", nil, fmt.Errorf("private owner HTTP socket path exceeds the Windows AF_UNIX limit under %s", dir)
		}
	}
	// Validate the dial target in addition to its parent. A replacement must
	// be a kernel AF_UNIX socket whose ACL still grants only the same owner.
	if !create {
		if err := validateSocketACL(path, user.User.Sid); err != nil {
			return "", nil, fmt.Errorf("Windows private owner HTTP socket ACL: %w", err)
		}
	}
	ok = true
	return path, release, nil
}

func pinDirectory(path string, access uint32) (windows.Handle, error) {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	fail := func(err error) (windows.Handle, error) {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return fail(err)
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return fail(fmt.Errorf("private owner HTTP directory resolves to a reparse point: %s", path))
	}
	var actual [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &actual[0], uint32(len(actual)), 0)
	if err != nil || n == 0 || n >= uint32(len(actual)) {
		return fail(fmt.Errorf("cannot verify resolved Windows directory %s: %v", path, err))
	}
	if !strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(actual[:n]), `\\?\`), path) {
		return fail(fmt.Errorf("private owner HTTP directory was redirected: %s", path))
	}
	return h, nil
}

func ownerSecurityAttributes(sid *windows.SID, directory bool) (*windows.SecurityAttributes, error) {
	flags := ""
	if directory {
		flags = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + sid.String() + "D:P(A;" + flags + ";FA;;;" + sid.String() + ")")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func validateOwnerACL(h windows.Handle, sid *windows.SID, directory bool) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !sid.Equals(owner) {
		return errors.New("unexpected local HTTP object owner")
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return errors.New("local HTTP object lacks a protected DACL")
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil || dacl.AceCount != 1 {
		return errors.New("local HTTP object must have one owner ACE")
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		return err
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 ||
		!sid.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
		return errors.New("local HTTP object has an unexpected ACE")
	}
	if directory && ace.Header.AceFlags&(windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE) != windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE {
		return errors.New("owner ACE must protect new sockets and locks")
	}
	return nil
}

func validateSocketACL(path string, sid *windows.SID) error {
	h, err := openSocketFile(path, windows.READ_CONTROL)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return validateOwnerACL(h, sid, false)
}

func sealSocketACL(path string, sid *windows.SID) error {
	h, err := openSocketFile(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	sa, err := ownerSecurityAttributes(sid, false)
	if err != nil {
		return err
	}
	dacl, _, err := sa.SecurityDescriptor.DACL()
	if err != nil || dacl == nil {
		return errors.New("could not build owner-only socket DACL")
	}
	const securityInfo = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if err := windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, securityInfo, sid, nil, dacl, nil); err != nil {
		return err
	}
	return validateOwnerACL(h, sid, false)
}

func openSocketFile(path string, access uint32) (windows.Handle, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return 0, errors.New("local HTTP path is not an AF_UNIX socket")
	}
	return windows.CreateFile(windows.StringToUTF16Ptr(path), access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func lockSocket(path string, sid *windows.SID) (windows.Handle, error) {
	sa, err := ownerSecurityAttributes(sid, false)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ|windows.GENERIC_WRITE|windows.READ_CONTROL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, sa, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	fail := func(err error) (windows.Handle, error) {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return fail(err)
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 || info.NumberOfLinks != 1 {
		return fail(errors.New("private owner HTTP lock requires a regular single-link file"))
	}
	if err := validateOwnerACL(h, sid, false); err != nil {
		return fail(err)
	}
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		return fail(fmt.Errorf("acquire private owner HTTP lock: %w", err))
	}
	return h, nil
}
