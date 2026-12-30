//go:build windows

package windowsguest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WindowsHost is the production guest boundary. It only inspects the local
// machine and launches the reviewed recorder script with fixed arguments.
type WindowsHost struct{}

func DefaultHost() Host { return WindowsHost{} }

func (WindowsHost) Platform() (string, string) { return "windows", "amd64" }

type labMarker struct {
	SchemaVersion    string `json:"schema_version"`
	Disposable       bool   `json:"disposable"`
	Clean            bool   `json:"clean"`
	SyntheticProfile string `json:"synthetic_profile"`
}

func (WindowsHost) CheckHost(c ApprovedCase) error {
	switch c.HostKind {
	case HostKindDisposableLab:
		markerPath := filepath.Join(c.LabRoot, "lab.json")
		raw, err := readBoundedRegular(markerPath, 2048)
		if err != nil {
			return fmt.Errorf("approved disposable lab marker is required at lab_root\\lab.json: %w", err)
		}
		var marker labMarker
		if err := windowsevidence.DecodeStrictJSONLimit(raw, 2048, &marker); err != nil {
			return fmt.Errorf("decode lab marker: %w", err)
		}
		if marker.SchemaVersion != LabSchema || !marker.Disposable || !marker.Clean || marker.SyntheticProfile != c.SyntheticProfile {
			return fmt.Errorf("lab marker is not a clean approved disposable lab for this synthetic profile")
		}
		return nil
	case HostKindOwnerLaptop:
		return WindowsHost{}.CheckOwnerHostPhase(c, OwnerRootPhasePreflight)
	default:
		return fmt.Errorf("unsupported host_kind %q", c.HostKind)
	}
}

func (WindowsHost) CheckOwnerHostPhase(c ApprovedCase, phase OwnerRootPhase) error {
	if c.HostKind == HostKindDisposableLab {
		return WindowsHost{}.CheckHost(c)
	}
	if c.HostKind != HostKindOwnerLaptop {
		return fmt.Errorf("unsupported host_kind %q", c.HostKind)
	}
	m := c.ExistingMachine
	if m == nil || m.Scope != ExistingMachineScope {
		return fmt.Errorf("owner_laptop requires an explicit Vrooli-owned scope")
	}
	return ValidateOwnerHostRootsForPhase(c, windowsOwnerPathProbe{}, phase)
}

type windowsOwnerPathProbe struct{}

func (windowsOwnerPathProbe) ObserveOwnerPath(path string) (OwnerPathObservation, error) {
	if err := rejectReparseComponents(path); err != nil {
		return OwnerPathObservation{}, err
	}
	obs := OwnerPathObservation{}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			parent := filepath.Dir(filepath.Clean(path))
			parentInfo, parentErr := os.Lstat(parent)
			if parentErr == nil && parentInfo.IsDir() {
				obs.ParentExists = true
				hidden, hiddenErr := hiddenPoint(parent)
				if hiddenErr != nil {
					return obs, hiddenErr
				}
				obs.ParentHidden = hidden
			}
			return obs, nil
		}
		return obs, err
	}
	obs.Exists = true
	obs.IsDir = info.IsDir()
	if info.Mode()&os.ModeSymlink != 0 {
		obs.Reparse = true
		return obs, nil
	}
	reparse, err := reparsePoint(path)
	if err != nil {
		return obs, err
	}
	obs.Reparse = reparse
	hidden, err := hiddenPoint(path)
	if err != nil {
		return obs, err
	}
	obs.Hidden = hidden
	return obs, nil
}

func hiddenPoint(path string) (bool, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return false, nil
		}
		return false, err
	}
	return attrs&windows.FILE_ATTRIBUTE_HIDDEN != 0, nil
}

func reparsePoint(path string) (bool, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return false, nil
		}
		return false, err
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

// rejectReparseComponents refuses any symlink, junction or mount point in an
// existing path component, so approved paths cannot escape through a reparse.
func rejectReparseComponents(path string) error {
	clean := filepath.Clean(path)
	volume := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, volume)
	rest = strings.TrimLeft(rest, `\/`)
	current := volume + string(filepath.Separator)
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		isReparse, err := reparsePoint(current)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", current, err)
		}
		if isReparse {
			return fmt.Errorf("reparse point refused at %s", current)
		}
	}
	return nil
}

func (WindowsHost) Interactive() (bool, error) {
	session := strings.TrimSpace(os.Getenv("SESSIONNAME"))
	return session != "" && !strings.EqualFold(session, "Services"), nil
}

func (WindowsHost) Elevated() (bool, error) {
	token := windows.GetCurrentProcessToken()
	return token.IsElevated(), nil
}

func (WindowsHost) SecurityPromptVisible() (bool, error) {
	output, err := exec.Command("tasklist", "/FI", "IMAGENAME eq consent.exe", "/NH").Output()
	if err != nil {
		return false, fmt.Errorf("inspect security prompt processes: %w", err)
	}
	return strings.Contains(strings.ToLower(string(output)), "consent.exe"), nil
}

func (WindowsHost) FileIdentity(path string) (string, int64, error) {
	if err := rejectReparseComponents(path); err != nil {
		return "", 0, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, fmt.Errorf("artifact must be a regular non-reparse file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}

func (WindowsHost) PersonalInstallPresent(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (WindowsHost) DirectoryFootprint(root string) (int64, error) {
	if _, err := localStorageRoot(root); err != nil {
		return 0, err
	}
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("linked/reparse entry refused in lab data")
		}
		if isReparse, reparseErr := reparsePoint(path); reparseErr != nil {
			return reparseErr
		} else if isReparse {
			return fmt.Errorf("reparse entry refused in lab data")
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return total, err
}

// A local-looking drive letter may have been mapped to a network share.
// Check the current mapping before each sample, including after a reconnect.
func localStorageRoot(path string) (*uint16, error) {
	letter, ok := windowsDriveLetter(path)
	if !ok {
		return nil, errors.New("storage observation requires a local drive")
	}
	root, err := windows.UTF16PtrFromString(letter + "\\")
	if err != nil {
		return nil, err
	}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return root, nil
	default:
		return nil, errors.New("storage observation requires a local drive")
	}
}

func (WindowsHost) DiskFree(path string) (int64, error) {
	root, err := localStorageRoot(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(root, &available, nil, nil); err != nil {
		return 0, err
	}
	if available > math.MaxInt64 {
		return 0, errors.New("drive capacity exceeds measurement range")
	}
	return int64(available), nil
}

func (WindowsHost) Associations(probes []string) (string, error) {
	hash := sha256.New()
	for _, probe := range probes {
		upper := strings.ToUpper(probe)
		var root registry.Key
		switch {
		case strings.HasPrefix(upper, `HKCU\`):
			root = registry.CURRENT_USER
		case strings.HasPrefix(upper, `HKLM\`):
			root = registry.LOCAL_MACHINE
		default:
			return "", fmt.Errorf("association probe must be an exact HKCU\\Software or HKLM\\Software key")
		}
		subkey := probe[5:]
		if _, err := hash.Write([]byte(probe + "\n")); err != nil {
			return "", err
		}
		key, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			_, _ = hash.Write([]byte("absent\n"))
			continue
		}
		if err := hashRegistryKey(hash, key); err != nil {
			key.Close()
			return "", err
		}
		key.Close()
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

const (
	maxPreservedEntries = 200000
	maxPreservedFile    = 256 << 20
	maxPreservedTotal   = 8 << 30
)

// PathSetDigest hashes declared path identities/content in deterministic order
// and refuses reparse entries. Missing paths are recorded as absent so an
// outside-scope path cannot silently appear or disappear.
func (WindowsHost) PathSetDigest(paths []string) (string, error) {
	hash := sha256.New()
	var entries int
	var total int64
	for _, root := range paths {
		if err := rejectReparseComponents(root); err != nil {
			return "", err
		}
		normalized := strings.ToLower(filepath.Clean(root))
		if _, err := fmt.Fprintf(hash, "root\x00%s\x00", normalized); err != nil {
			return "", err
		}
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			_, _ = hash.Write([]byte("absent\n"))
			continue
		} else if err != nil {
			return "", err
		}
		if _, err := hash.Write([]byte("present\n")); err != nil {
			return "", err
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			entries++
			if entries > maxPreservedEntries {
				return fmt.Errorf("preserved path exceeds bounded entry count")
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("linked/reparse entry refused: %s", rel)
			}
			if isReparse, err := reparsePoint(path); err != nil {
				return err
			} else if isReparse {
				return fmt.Errorf("reparse entry refused: %s", rel)
			}
			if hidden, err := hiddenPoint(path); err != nil {
				return err
			} else if hidden {
				return fmt.Errorf("hidden path refused: %s", rel)
			}
			if _, err := fmt.Fprintf(hash, "e\x00%s\x00%s\x00", filepath.ToSlash(rel), entry.Type().String()); err != nil {
				return err
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Size() > maxPreservedFile {
				return fmt.Errorf("preserved file exceeds bounded size: %s", rel)
			}
			total += info.Size()
			if total > maxPreservedTotal {
				return fmt.Errorf("preserved paths exceed bounded total size")
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(hash, "s\x00%d\x00", info.Size()); err != nil {
				_ = file.Close()
				return err
			}
			_, copyErr := io.Copy(hash, io.LimitReader(file, maxPreservedFile+1))
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		})
		if err != nil {
			return "", err
		}
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func hashRegistryKey(hash io.Writer, key registry.Key) error {
	names, err := key.ReadValueNames(-1)
	if err != nil && err != registry.ErrNotExist {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		value, _, err := key.GetValue(name, nil)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(hash, "value\x00%s\x00%T\x00%v\n", name, value, value); err != nil {
			return err
		}
	}
	subkeys, err := key.ReadSubKeyNames(-1)
	if err != nil && err != registry.ErrNotExist {
		return err
	}
	sort.Strings(subkeys)
	for _, name := range subkeys {
		child, err := registry.OpenKey(key, name, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		_, _ = fmt.Fprintf(hash, "key\x00%s\n", name)
		if err := hashRegistryKey(hash, child); err != nil {
			child.Close()
			return err
		}
		child.Close()
	}
	return nil
}

func (WindowsHost) RunRecorder(request RecorderRequest) error {
	args, err := RecorderArgs(request)
	if err != nil {
		return err
	}
	cmd := exec.Command("powershell.exe", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			if prompt, err := (WindowsHost{}).SecurityPromptVisible(); err != nil || prompt {
				// Stop only our recorder process tree. Never interact with the
				// system security prompt itself.
				_ = exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run()
				<-done
				if err != nil {
					return fmt.Errorf("security prompt check failed: %w", err)
				}
				return fmt.Errorf("unexpected security prompt detected; recorder stopped")
			}
		}
	}
}
