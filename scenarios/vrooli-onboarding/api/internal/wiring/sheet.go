package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// sheetTime is how long the key store may take to write its file and open it.
const sheetTime = time.Minute

// keyFile is the key store's own export. The words go to it on its input, never
// on its command line, and the file is locked from the moment it exists.
type keyFile struct{}

func (keyFile) Write(ctx context.Context, words, name string) ([]byte, int, error) {
	// A sheet has its own record, so the age of an escrow copy stays as it is.
	return export(ctx, words, name, "--all", "--record", "sheet")
}

// packKeys locks the named keys for a computer that brings them over. Nothing
// is noted: the file is gone as soon as it is used.
func packKeys(ctx context.Context, keys []string, words string) ([]byte, error) {
	which := []string{"--record", "none"}
	for _, key := range keys {
		which = append(which, "--entry", key)
	}
	file, _, err := export(ctx, words, "keys.recovery", which...)
	return file, err
}

// putKeys adds the keys of a file that are not here, and names those that were.
func putKeys(ctx context.Context, file []byte, words string) ([]string, error) {
	var kept []string
	err := inFolder(ctx, words, "keys.recovery", func(path string, ask asked) error {
		if err := os.WriteFile(path, file, 0o600); err != nil {
			return err
		}
		var answer struct {
			Kept []string `json:"kept"`
		}
		err := ask(&answer, "restore", "--only-missing", "--input", path, "--format", "json")
		kept = answer.Kept
		return err
	})
	return kept, err
}

func export(ctx context.Context, words, name string, which ...string) (file []byte, keys int, err error) {
	err = inFolder(ctx, words, name, func(path string, ask asked) error {
		var written struct {
			Written int `json:"written"`
		}
		args := append([]string{"export"}, which...)
		if err := ask(&written, append(args, "--output", path, "--format", "json")...); err != nil {
			return err
		}
		// A file that was never opened proves nothing.
		if err := ask(nil, "verify", "--input", path); err != nil {
			return err
		}
		if file, err = os.ReadFile(path); err == nil && (len(file) == 0 || written.Written == 0) {
			err = errors.New("the file holds no key")
		}
		keys = written.Written
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return file, keys, nil
}

// keyFolder starts the names of the folders that a key file is made in.
const keyFolder = "vrooli-onboarding-keys-"

// clearLeftovers removes the folders that a process which died left behind, once
// they are older than any step can take. It removes folders of its own name
// only, and follows no link.
func clearLeftovers(older time.Duration) {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), keyFolder) {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) >= older {
			_ = os.RemoveAll(filepath.Join(os.TempDir(), entry.Name()))
		}
	}
}

// asked runs one step of the key store's recovery, with the words on its input.
type asked func(answer any, args ...string) error

// inFolder works on one file in a folder of its own, which is gone afterwards.
func inFolder(ctx context.Context, words, name string, work func(path string, ask asked) error) error {
	ctx, cancel := context.WithTimeout(ctx, sheetTime)
	defer cancel()
	clearLeftovers(sheetTime)
	folder, err := os.MkdirTemp("", keyFolder)
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	return work(filepath.Join(folder, name), func(answer any, args ...string) error {
		command := doors.Command(ctx, "vrooli", append([]string{"credentials", "recovery"}, args...)...)
		command.Stdin = strings.NewReader(words)
		output, err := command.Output()
		if err != nil {
			// A vrooli from before these flags refuses them. The plain export is no
			// substitute: it would stand in for the last one that was checked.
			var exit *exec.ExitError
			if errors.As(err, &exit) && strings.Contains(string(exit.Stderr)+string(output), "unknown option: --") {
				return setup.ErrOldVrooli
			}
			return fmt.Errorf("vrooli credentials recovery %s: %w", args[0], err)
		}
		if answer == nil {
			return nil
		}
		return json.Unmarshal(output, answer)
	})
}
