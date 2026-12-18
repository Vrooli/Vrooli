package evidence

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/smoketest"
)

// The normal smoke launch enters AppRun directly. A desktop environment
// also passes the arguments in the embedded .desktop file. Both paths
// must select the same sandboxed launcher for a Device Control release.
func protocolGate(ctx context.Context, input smoketest.EvidenceManifestInput, digest string, startedAt, completedAt time.Time) deliveryramp.GateResult {
	reason := "protocol smoke completed"
	ok := input.ProtocolPassed
	if !ok {
		reason = "protocol smoke failed"
	} else if input.ScenarioName == "device-control" && strings.EqualFold(filepath.Ext(input.ArtifactPath), ".AppImage") {
		if err := inspectStudioAppImage(ctx, input.ArtifactPath, digest); err != nil {
			reason, ok = "AppImage launcher check failed ("+err.Error()+")", false
		} else {
			reason = "Protocol passed. Static zstd AppImage, desktop shortcut Exec=AppRun %U and matching window identity verified."
		}
	}
	return gate(deliveryramp.GateProtocol, ok, reason, startedAt, completedAt)
}

func inspectStudioAppImage(ctx context.Context, path, digest string) error {
	image, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("could not open the built image")
	}
	defer image.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, image); err != nil || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != digest {
		return fmt.Errorf("image changed during validation")
	}
	offset, err := staticZstdOffset(image)
	if err != nil {
		return err
	}
	// Read metadata from the exact open descriptor. Never run the supplied
	// artifact, mount it, extract paths, or shell-evaluate the Exec field.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/unsquashfs", "-q", "-processors", "1", "-cat", "-o", strconv.FormatInt(offset, 10), "/proc/self/fd/3", "device-control-desktop.desktop")
	cmd.ExtraFiles = []*os.File{image}
	cmd.Env = []string{"LANG=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("could not read the desktop shortcut")
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("install squashfs-tools on the Linux validation worker")
	}
	const maxEntry = 64 << 10
	data, readErr := io.ReadAll(io.LimitReader(out, maxEntry+1))
	if readErr != nil || len(data) > maxEntry {
		cancel()
	}
	if err := cmd.Wait(); err != nil || readErr != nil || len(data) > maxEntry {
		return fmt.Errorf("could not read the embedded desktop shortcut")
	}
	return validateStudioShortcut(string(data))
}

// A type 2 AppImage places SquashFS immediately after the ELF section
// header table. Read the shipped bytes independently of builder defaults.
func staticZstdOffset(image io.ReaderAt) (int64, error) {
	var header elf.Header64
	order := binary.LittleEndian
	if err := binary.Read(io.NewSectionReader(image, 0, 64), order, &header); err != nil ||
		string(header.Ident[:4]) != elf.ELFMAG || header.Ident[elf.EI_CLASS] != byte(elf.ELFCLASS64) ||
		header.Ident[elf.EI_DATA] != byte(elf.ELFDATA2LSB) || string(header.Ident[8:11]) != "AI\x02" ||
		header.Shentsize != 64 || header.Shnum == 0 {
		return 0, fmt.Errorf("expected a 64-bit type 2 AppImage")
	}
	// A dynamic interpreter is part of the legacy runtime that requires
	// a separate libfuse.so.2 at launch.
	binaryFile, err := elf.NewFile(image)
	if err != nil {
		return 0, fmt.Errorf("invalid AppImage runtime")
	}
	for _, segment := range binaryFile.Progs {
		if segment.Type == elf.PT_INTERP {
			return 0, fmt.Errorf("expected a static AppImage runtime")
		}
	}
	offset := int64(header.Shoff) + int64(header.Shentsize)*int64(header.Shnum)
	var super [22]byte
	const zstd = 6
	if _, err := image.ReadAt(super[:], offset); err != nil || string(super[:4]) != "hsqs" || order.Uint16(super[20:]) != zstd {
		return 0, fmt.Errorf("expected a zstd SquashFS payload")
	}
	return offset, nil
}

func validateStudioShortcut(entry string) error {
	want := map[string]string{
		"Exec": "AppRun %U", "Type": "Application", "Terminal": "false",
		"Icon": "device-control-desktop", "StartupWMClass": "device-control-desktop",
	}
	lines := strings.Split(entry, "\n")
	if strings.TrimSpace(lines[0]) != "[Desktop Entry]" {
		return fmt.Errorf("expected a desktop entry")
	}
	seen := make(map[string]bool)
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		if !found || seen[name] || strings.HasPrefix(name, "[") || name == "TryExec" || name == "DBusActivatable" {
			return fmt.Errorf("unexpected or ambiguous desktop shortcut")
		}
		seen[name] = true
		if expected, ok := want[name]; ok && value != expected {
			return fmt.Errorf("unexpected desktop %s", name)
		}
	}
	for key := range want {
		if !seen[key] {
			return fmt.Errorf("incomplete desktop shortcut")
		}
	}
	return nil
}
