package candidateartifact

import (
	"context"
	"errors"
	"fmt"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"scenario-to-desktop-api/artifactcustody"
)

func readInstaller(ctx context.Context, installer, product string, payloadFiles artifactcustody.WindowsPayload, observe func(string, string, string) error) error {
	if payloadFiles == nil || observe == nil {
		return errors.New("a Windows installation observer is required")
	}
	payload, err := windowsinstaller.Inspect(ctx, installer, product, func(name, path string) error {
		digest, _, err := digestFile(path)
		if err != nil {
			return err
		}
		return observe(name, path, digest)
	}, nil)
	if err != nil {
		return err
	}
	if err := comparePayload(ctx, filepath.Join(filepath.Dir(installer), "win-unpacked"), payload, observe); err != nil {
		return err
	}
	maps.Copy(payloadFiles, payload)
	return nil
}

// Iterate staged files, never paths constructed from untrusted archive names.
func comparePayload(ctx context.Context, dir string, payload artifactcustody.WindowsPayload, observe func(string, string, string) error) error {
	count := 0
	err := filepath.WalkDir(dir, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if item.IsDir() {
			return nil
		}
		if !item.Type().IsRegular() {
			return errors.New("the staged Windows payload contains a link or special file")
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		expected, ok := payload[name]
		if !ok {
			return fmt.Errorf("installer omitted staged file %q", name)
		}
		got, n, err := digestFile(path)
		if err != nil || n != expected.Bytes || got != "sha256:"+expected.SHA256 {
			return fmt.Errorf("installer differs from staged file %q", name)
		}
		count++
		executable, err := isWindowsExecutable(path)
		if err != nil {
			return err
		}
		if executable {
			return observe(name, path, got)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if count == 0 || count != len(payload) {
		return errors.New("extra or empty content in the Windows installer")
	}
	return nil
}

func isWindowsExecutable(path string) (bool, error) {
	if windowsinstaller.RequiresSignature(path) {
		return true, nil
	}
	f, err := openRegularFile(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var first [2]byte
	_, err = io.ReadFull(f, first[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	return string(first[:]) == "MZ", nil
}
