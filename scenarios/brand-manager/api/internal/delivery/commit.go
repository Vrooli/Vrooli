package delivery

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
)

type replacements struct {
	root                       *os.Root
	suffix                     string
	staged, backups, installed []string
	existing                   map[string]bool
}

// Prepare every replacement first. Keep the old files until the receipt is
// in place and restore them in reverse order if a rename fails.
func commit(root *os.Root, names []string, files map[string][]byte, original []byte) (err error) {
	tx := replacements{root: root, suffix: ".delivery-" + rand.Text(), existing: map[string]bool{}}
	defer func() { err = tx.finish(err) }()
	for _, name := range names {
		if err := tx.stage(name, files[name]); err != nil {
			return err
		}
	}
	current, err := root.ReadFile(service)
	if err != nil || !bytes.Equal(current, original) {
		return errors.New("service.json changed during delivery, try again")
	}
	for _, name := range names {
		if err := tx.install(name, files[name] != nil); err != nil {
			return err
		}
	}
	return nil
}

func (tx *replacements) stage(name string, data []byte) error {
	mode := fs.FileMode(0644)
	info, err := tx.root.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace non-regular file %s", name)
		}
		mode = info.Mode().Perm()
		tx.existing[name] = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if data == nil {
		return nil
	}
	if err := tx.root.MkdirAll(path.Dir(name), 0755); err != nil {
		return err
	}
	tx.staged = append(tx.staged, name)
	return tx.root.WriteFile(name+tx.suffix, data, mode)
}

func (tx *replacements) install(name string, replace bool) error {
	if tx.existing[name] {
		if err := tx.root.Rename(name, name+tx.suffix+".bak"); err != nil {
			return err
		}
		tx.backups = append(tx.backups, name)
	}
	if replace {
		if err := tx.root.Rename(name+tx.suffix, name); err != nil {
			return err
		}
		tx.installed = append(tx.installed, name)
	}
	return nil
}

func (tx *replacements) finish(err error) error {
	if err != nil {
		for _, name := range tx.installed {
			err = errors.Join(err, tx.root.Remove(name))
		}
		for _, name := range slices.Backward(tx.backups) {
			err = errors.Join(err, tx.root.Rename(name+tx.suffix+".bak", name))
		}
	} else {
		for _, name := range tx.backups {
			tx.root.Remove(name + tx.suffix + ".bak")
		}
	}
	for _, name := range tx.staged {
		tx.root.Remove(name + tx.suffix)
	}
	return err
}
