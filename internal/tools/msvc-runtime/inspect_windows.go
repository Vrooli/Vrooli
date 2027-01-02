//go:build windows

package msvcruntime

import (
	"debug/pe"
	"errors"
	"fmt"
	"path/filepath"
	"unsafe"

	"github.com/vrooli/vrooli/internal/wintrust"
	"golang.org/x/sys/windows"
)

// Check reads native System32 files and cached signature trust only. It does
// not execute/load a DLL, probe hardware, install software, use PATH or contact
// a certificate server. Microsoft v14 ABI compatibility and exact imports are
// independently checked before OpenRGB starts.
func Check() (string, error) {
	if windows.RtlGetVersion().MajorVersion < 10 {
		return "", errors.New("native OpenRGB requires Windows10+ system UCRT")
	}
	root, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	var version string
	for _, name := range requiredRuntimeLibraries() {
		path := filepath.Join(root, name)
		f, err := pe.Open(path)
		if err != nil {
			return "", fmt.Errorf("Microsoft C++ x64 runtime missing %s; install system/msvc-runtime through Scenario Dependency Analyzer: %w", name, err)
		}
		valid := f.Machine == pe.IMAGE_FILE_MACHINE_AMD64
		f.Close()
		if !valid {
			return "", errors.New("Microsoft C++ runtime requires x64 PE ABI")
		}
		major, minor, build, revision, err := fileVersion(path)
		if err != nil {
			return "", err
		}
		if major != 14 || minor < 44 {
			return "", fmt.Errorf("Microsoft v14 runtime >=14.44 required; found %d.%d", major, minor)
		}
		if err := wintrust.VerifyMicrosoftPublisher(path, "Microsoft Corporation"); err != nil {
			return "", fmt.Errorf("Microsoft runtime provenance %s: %w", name, err)
		}
		if version == "" {
			version = fmt.Sprintf("%d.%d.%d.%d", major, minor, build, revision)
		}
	}
	// UCRT is an OS-serviced dependency, distinct from the redistributable.
	crt, err := pe.Open(filepath.Join(root, "ucrtbase.dll"))
	if err != nil {
		return "", fmt.Errorf("Windows system UCRT unavailable: %w", err)
	}
	defer crt.Close()
	if crt.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return "", errors.New("system UCRT has another ABI")
	}
	return version, nil
}

func fileVersion(path string) (uint32, uint32, uint32, uint32, error) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size < 52 || size > 1<<20 {
		return 0, 0, 0, 0, errors.Join(errors.New("runtime has no bounded native version resource"), err)
	}
	data := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&data[0])); err != nil {
		return 0, 0, 0, 0, err
	}
	var fixed *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&data[0]), "\\", unsafe.Pointer(&fixed), &n); err != nil {
		return 0, 0, 0, 0, err
	}
	if fixed == nil || n < uint32(unsafe.Sizeof(*fixed)) || fixed.Signature != 0xfeef04bd {
		return 0, 0, 0, 0, errors.New("invalid runtime fixed version resource")
	}
	return fixed.FileVersionMS >> 16, fixed.FileVersionMS & 0xffff, fixed.FileVersionLS >> 16, fixed.FileVersionLS & 0xffff, nil
}

func CheckBundleImports(bundle string) error {
	root, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	return verifyBundleImports(bundle, root)
}
