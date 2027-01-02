package windowsinstaller

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf16"
)

// RemovalInventory is emitted after signing. Its file and directory counts
// must still describe the final archive after all builder hooks have run.
const RemovalInventory = "resources/desktop-files.v1"

// The same UTF-16LE line format is consumed by the NSIS removal script and
// independently measured by the Electron installation reader. Only the
// generated uninstaller is outside the archive. The list does not hash itself.
func checkRemovalInventory(files Payload, folders []string) error {
	guard, ok := files[RemovalInventory]
	if !ok {
		return nil
	}
	counts := map[string]int{".": 1}
	add := func(file string) error {
		for depth := 0; file != "."; depth++ {
			if depth > 64 {
				return errors.New("Windows installation is too deeply nested")
			}
			parent := path.Dir(file)
			_, known := counts[parent]
			counts[parent]++
			if known {
				return nil
			}
			file = parent
		}
		return nil
	}
	for _, name := range folders {
		if _, known := counts[name]; known {
			continue
		}
		counts[name] = 0
		if err := add(name); err != nil {
			return err
		}
	}
	for name := range files {
		if err := add(name); err != nil {
			return err
		}
	}
	digest := sha256.New()
	var size int64
	line := func(value string) error {
		chars := utf16.Encode([]rune(value + "\r\n"))
		if len(chars) >= 1002 {
			return errors.New("Windows removal record exceeds the NSIS line limit")
		}
		buf := make([]byte, 0, len(chars)*2)
		for _, c := range chars {
			buf = binary.LittleEndian.AppendUint16(buf, c)
		}
		_, _ = digest.Write(buf)
		size += int64(len(buf))
		return nil
	}
	// The root's sort key is empty. Its serialized path is a single dot.
	root := counts["."]
	delete(counts, ".")
	if err := line(fmt.Sprintf("D\t%d\t.", root)); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		if err := line(fmt.Sprintf("D\t%d\t%s", counts[name], strings.ReplaceAll(name, "/", "\\"))); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if name == RemovalInventory {
			continue
		}
		value := files[name]
		if err := line(fmt.Sprintf("%s\t%d\t%s", value.SHA256, value.Bytes, strings.ReplaceAll(name, "/", "\\"))); err != nil {
			return err
		}
	}
	if err := line("END"); err != nil {
		return err
	}
	if size != guard.Bytes || fmt.Sprintf("%x", digest.Sum(nil)) != guard.SHA256 {
		return errors.New("final Windows payload differs from its removal inventory")
	}
	return nil
}
