package main

import (
	"bytes"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"runtime"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
)

// The release envelope uses deployment's canonical names. Go calls macOS
// darwin. The host and the compiler both resolve through this same list.
type target struct{ deployment.Platform }

var targets = []target{
	{deployment.Platform{OS: deployment.OSLinux, Arch: deployment.ArchAMD64}},
	{deployment.Platform{OS: deployment.OSLinux, Arch: deployment.ArchARM64}},
	{deployment.Platform{OS: deployment.OSMacOS, Arch: deployment.ArchARM64}},
	{deployment.Platform{OS: deployment.OSMacOS, Arch: deployment.ArchAMD64}},
	{deployment.Platform{OS: deployment.OSWindows, Arch: deployment.ArchAMD64}},
}

func lookupTarget(id string) (target, error) {
	for _, t := range targets {
		if id == t.String() {
			return t, nil
		}
	}
	return target{}, errors.New("unknown client target, see --targets")
}

func nativeTarget() string {
	host, _ := deployment.CanonicalPlatform(runtime.GOOS, runtime.GOARCH)
	return host.String()
}

func (t target) goos() string {
	if t.OS == deployment.OSMacOS {
		return "darwin"
	}
	return t.OS
}

func (t target) executable() string {
	const path = "verification/bin/device-control-verification"
	if t.OS == deployment.OSWindows {
		return path + ".exe"
	}
	return path
}

// Require the loader header as well as embedded Go settings. Never infer
// the target from the name of a supplied archive or from the signer.
func (t target) nativeImage(b []byte) bool {
	reader := bytes.NewReader(b)
	arm := t.Arch == deployment.ArchARM64
	switch t.OS {
	case deployment.OSLinux:
		f, err := elf.NewFile(reader)
		if err != nil || f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Type != elf.ET_EXEC {
			return false
		}
		for _, p := range f.Progs {
			if p.Type == elf.PT_INTERP {
				return false
			}
		}
		return arm && f.Machine == elf.EM_AARCH64 || !arm && f.Machine == elf.EM_X86_64
	case deployment.OSMacOS:
		f, err := macho.NewFile(reader)
		return err == nil && f.Type == macho.TypeExec && f.Magic == macho.Magic64 &&
			(arm && f.Cpu == macho.CpuArm64 || !arm && f.Cpu == macho.CpuAmd64)
	case deployment.OSWindows:
		f, err := pe.NewFile(reader)
		if err != nil || len(b) < 64 || string(b[:2]) != "MZ" || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
			f.Characteristics&(pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_DLL) != pe.IMAGE_FILE_EXECUTABLE_IMAGE {
			return false
		}
		h, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		return ok && h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_CUI
	}
	return false
}

func (t target) validateBinary(b []byte) (*buildinfo.BuildInfo, error) {
	if !t.nativeImage(b) {
		return nil, errPackage
	}
	build, err := buildinfo.Read(bytes.NewReader(b))
	if err != nil || build.GoVersion != assets.Toolchain() || build.Path != "github.com/vrooli/vrooli/scenarios/device-control/verification/mcp" {
		return nil, errPackage
	}
	flags := map[string]string{}
	for _, flag := range build.Settings {
		flags[flag.Key] = flag.Value
	}
	if flags["GOOS"] != t.goos() || flags["GOARCH"] != t.Arch || flags["CGO_ENABLED"] != "0" || flags["-trimpath"] != "true" ||
		t.Arch == deployment.ArchAMD64 && flags["GOAMD64"] != "v1" || t.Arch == deployment.ArchARM64 && flags["GOARM64"] != "v8.0" {
		return nil, errPackage
	}
	return build, nil
}
