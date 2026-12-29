//go:build windows

package windowsprior

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WindowsHost is the native read-only observation adapter. It uses Go and
// Win32 file/registry APIs only; it never launches a process or writes state.
type WindowsHost struct{}

func DefaultHost() Host { return WindowsHost{} }

func (WindowsHost) Platform() (string, string) { return runtime.GOOS, runtime.GOARCH }

func rejectReparseComponents(path string) error {
	clean := filepath.Clean(path)
	volume := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, volume)
	rest = strings.TrimLeft(rest, `\/`)
	current := volume + `\`
	for _, part := range strings.Split(rest, `\`) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		ptr, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err != nil {
			if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
				return os.ErrNotExist
			}
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return ErrLinked
		}
	}
	return nil
}

func openNoFollow(path string, directory bool) (windows.Handle, error) {
	if err := rejectReparseComponents(path); err != nil {
		return 0, err
	}
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return 0, os.ErrNotExist
		}
		return 0, err
	}
	return handle, nil
}

func handleInfo(handle windows.Handle) (windows.ByHandleFileInformation, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return info, err
	}
	return info, nil
}

func sameHandleInfo(a, b windows.ByHandleFileInformation) bool {
	return a.FileAttributes == b.FileAttributes &&
		a.CreationTime == b.CreationTime &&
		a.LastWriteTime == b.LastWriteTime &&
		a.VolumeSerialNumber == b.VolumeSerialNumber &&
		a.FileSizeHigh == b.FileSizeHigh &&
		a.FileSizeLow == b.FileSizeLow &&
		a.NumberOfLinks == b.NumberOfLinks &&
		a.FileIndexHigh == b.FileIndexHigh &&
		a.FileIndexLow == b.FileIndexLow
}

func validateRegularHandle(info windows.ByHandleFileInformation, max int64) (int64, error) {
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return 0, ErrLinked
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return 0, ErrNotRegular
	}
	if info.NumberOfLinks != 1 {
		return 0, ErrHardlink
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size < 0 || size > max {
		return 0, ErrTooLarge
	}
	return size, nil
}

func validateDirectoryHandle(info windows.ByHandleFileInformation) error {
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrLinked
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return ErrNotDirectory
	}
	return nil
}

func (WindowsHost) ReadFile(path string, max int64) ([]byte, error) {
	handle, err := openNoFollow(path, false)
	if err != nil {
		return nil, err
	}
	info, err := handleInfo(handle)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	size, err := validateRegularHandle(info, max)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, ErrTooLarge
	}
	if int64(len(raw)) != size {
		return nil, ErrChanged
	}
	after, err := handleInfo(handle)
	if err != nil {
		return nil, err
	}
	if !sameHandleInfo(info, after) {
		return nil, ErrChanged
	}
	current, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return nil, ErrChanged
	}
	return raw, nil
}

func (WindowsHost) DigestFile(path string, max int64) (FileDigest, error) {
	return digestRegular(path, max, true)
}

func digestRegular(path string, max int64, withSHA512 bool) (FileDigest, error) {
	handle, err := openNoFollow(path, false)
	if err != nil {
		return FileDigest{}, err
	}
	info, err := handleInfo(handle)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return FileDigest{}, err
	}
	size, err := validateRegularHandle(info, max)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return FileDigest{}, err
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	h256 := sha256.New()
	var h512 hash.Hash
	writers := []io.Writer{h256}
	if withSHA512 {
		h512 = sha512.New()
		writers = append(writers, h512)
	}
	count, err := io.Copy(io.MultiWriter(writers...), io.LimitReader(file, max+1))
	if err != nil {
		return FileDigest{}, err
	}
	if count > max {
		return FileDigest{}, ErrTooLarge
	}
	if count != size {
		return FileDigest{}, ErrChanged
	}
	after, err := handleInfo(handle)
	if err != nil {
		return FileDigest{}, err
	}
	if !sameHandleInfo(info, after) {
		return FileDigest{}, ErrChanged
	}
	current, err := os.Lstat(path)
	if err != nil {
		return FileDigest{}, err
	}
	opened, err := file.Stat()
	if err != nil {
		return FileDigest{}, err
	}
	if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return FileDigest{}, ErrChanged
	}
	result := FileDigest{SHA256: hex.EncodeToString(h256.Sum(nil)), Bytes: count}
	if withSHA512 {
		result.SHA512 = hex.EncodeToString(h512.Sum(nil))
	}
	return result, nil
}

func readDirNoFollow(dir string) ([]os.DirEntry, error) {
	handle, err := openNoFollow(dir, true)
	if err != nil {
		return nil, err
	}
	info, err := handleInfo(handle)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	if err := validateDirectoryHandle(info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	file := os.NewFile(uintptr(handle), dir)
	defer file.Close()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	after, err := handleInfo(handle)
	if err != nil {
		return nil, err
	}
	if !sameHandleInfo(info, after) {
		return nil, ErrChanged
	}
	return entries, nil
}

func (WindowsHost) ScanTree(root string, maxFiles int, maxBytes int64) ([]TreeEntry, error) {
	root = filepath.Clean(root)
	handle, err := openNoFollow(root, true)
	if err != nil {
		return nil, err
	}
	info, err := handleInfo(handle)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	if err := validateDirectoryHandle(info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	_ = windows.CloseHandle(handle)

	entries := make([]TreeEntry, 0)
	files := 0
	var total int64
	var walk func(dir, rel string, depth int) error
	walk = func(dir, rel string, depth int) error {
		if depth > MaxTreeDepth {
			return ErrTooLarge
		}
		children, err := readDirNoFollow(dir)
		if err != nil {
			return err
		}
		for _, child := range children {
			name := child.Name()
			if name == "" || name == "." || name == ".." {
				return ErrNotRegular
			}
			childPath := filepath.Join(dir, name)
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			ptr, err := windows.UTF16PtrFromString(childPath)
			if err != nil {
				return err
			}
			attrs, err := windows.GetFileAttributes(ptr)
			if err != nil {
				if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
					return os.ErrNotExist
				}
				return err
			}
			if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return ErrLinked
			}
			if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
				entries = append(entries, TreeEntry{Path: childRel, IsDir: true})
				if err := walk(childPath, childRel, depth+1); err != nil {
					return err
				}
				continue
			}
			files++
			if files > maxFiles {
				return ErrTooMany
			}
			digest, err := digestRegular(childPath, maxBytes-total, false)
			if err != nil {
				return err
			}
			total += digest.Bytes
			if total > maxBytes {
				return ErrTooLarge
			}
			entries = append(entries, TreeEntry{Path: childRel, Bytes: digest.Bytes, SHA256: digest.SHA256})
		}
		return nil
	}
	if err := walk(root, "", 0); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

func (WindowsHost) Registration(scope, guid string) ([]RegistryObservation, error) {
	_ = scope
	hives := []struct {
		name string
		key  registry.Key
	}{
		{"HKLM", registry.LOCAL_MACHINE},
		{"HKCU", registry.CURRENT_USER},
	}
	views := []struct {
		name string
		flag uint32
	}{
		{"64", registry.WOW64_64KEY},
		{"32", registry.WOW64_32KEY},
	}
	result := make([]RegistryObservation, 0, len(hives)*len(views))
	for _, hive := range hives {
		for _, view := range views {
			observation, err := observeRegistration(hive.name, hive.key, view.name, view.flag, guid)
			if err != nil {
				return nil, err
			}
			result = append(result, observation)
		}
	}
	return result, nil
}

func observeRegistration(hiveName string, hive registry.Key, viewName string, viewFlag uint32, guid string) (RegistryObservation, error) {
	observation := RegistryObservation{Hive: hiveName, View: viewName}
	installKey, installPresent, err := openRegistryKey(hive, `Software\`+guid, viewFlag)
	if err != nil {
		return observation, err
	}
	if installPresent {
		observation.InstallKeyPresent = true
		defer installKey.Close()
		if observation.InstallLocation, _, err = getStringValue(installKey, "InstallLocation"); err != nil {
			return observation, err
		}
		if observation.DesktopFileList, observation.DesktopFileListPresent, err = getStringValue(installKey, "DesktopFileList"); err != nil {
			return observation, err
		}
		if observation.DesktopRemoval, observation.DesktopRemovalPresent, err = getStringValue(installKey, "DesktopRemoval"); err != nil {
			return observation, err
		}
	}
	uninstallKey, uninstallPresent, err := openRegistryKey(hive, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+guid, viewFlag)
	if err != nil {
		return observation, err
	}
	if uninstallPresent {
		observation.UninstallKeyPresent = true
		defer uninstallKey.Close()
		if observation.UninstallString, _, err = getStringValue(uninstallKey, "UninstallString"); err != nil {
			return observation, err
		}
		if observation.DisplayVersion, _, err = getStringValue(uninstallKey, "DisplayVersion"); err != nil {
			return observation, err
		}
		if observation.UninstallInstallLocation, observation.UninstallInstallLocationPresent, err = getStringValue(uninstallKey, "InstallLocation"); err != nil {
			return observation, err
		}
	}
	return observation, nil
}

func openRegistryKey(hive registry.Key, path string, viewFlag uint32) (registry.Key, bool, error) {
	key, err := registry.OpenKey(hive, path, registry.QUERY_VALUE|viewFlag)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return key, true, nil
}

func getStringValue(key registry.Key, name string) (string, bool, error) {
	value, _, err := key.GetStringValue(name)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	return value, true, nil
}

func (WindowsHost) SafetyBoundaries() (protected, forbidden []string) {
	for _, name := range []string{"SystemRoot", "windir", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "USERPROFILE", "PUBLIC", "LOCALAPPDATA", "APPDATA"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			protected = append(protected, value)
		}
	}
	if home := strings.TrimSpace(os.Getenv("HOMEDRIVE") + os.Getenv("HOMEPATH")); home != "" {
		protected = append(protected, home)
	}
	systemRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if systemRoot == "" {
		systemRoot = strings.TrimSpace(os.Getenv("windir"))
	}
	if systemRoot != "" {
		forbidden = append(forbidden, systemRoot, filepath.Join(systemRoot, "System32"))
	}
	return protected, forbidden
}
