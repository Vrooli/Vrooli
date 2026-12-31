package delivery

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"

	"brand-manager/internal/appfiles"
)

var errRollback = appfiles.ErrRollback

// Keep the inputs to each read-modify-write, including a manifest that
// didn't exist when planning started. Never overwrite concurrent app edits.
type sourceFiles map[string][]byte

func (source sourceFiles) read(root *os.Root, name string) ([]byte, error) {
	data, err := root.ReadFile(name)
	source[name] = data
	return data, err
}

func commit(ctx context.Context, root *os.Root, names []string, files map[string][]byte, source sourceFiles) error {
	err := appfiles.Commit(root, names, files, func() error {
		for name, original := range source {
			current, err := root.ReadFile(name)
			if errors.Is(err, fs.ErrNotExist) {
				if original == nil {
					continue
				}
				return errConflict
			}
			if err != nil {
				return err
			}
			if original == nil || !bytes.Equal(current, original) {
				return errConflict
			}
		}
		return ctx.Err()
	})
	if errors.Is(err, appfiles.ErrInvalidTarget) {
		return invalidDelivery("Cannot replace a non-regular file. Check the app folder.")
	}
	return err
}
