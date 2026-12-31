// Package appfiles stages and commits changes to scenario files.
package appfiles

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"sync"
)

var (
	ErrRollback      = errors.New("incomplete app file rollback")
	ErrInvalidTarget = errors.New("invalid app file target")
	commitMu         sync.Mutex
)

type replacements struct {
	root                       *os.Root
	suffix                     string
	staged, backups, installed []string
	existing                   map[string]bool
}

// Commit stages files before validating the snapshot. Calls from catalog and
// delivery are serialized so neither can replace a file mid-commit. The caller
// provides unique names in install order. A nil value marks a deletion.
func Commit(root *os.Root, names []string, files map[string][]byte, validate func() error) error {
	return CommitAndRecord(root, names, files, validate, nil)
}

// CommitAndRecord keeps the previous files until record confirms the change.
// The callbacks run under the commit lock and must not start another commit.
func CommitAndRecord(root *os.Root, names []string, files map[string][]byte, validate, record func() error) (err error) {
	commitMu.Lock()
	defer commitMu.Unlock()
	tx := replacements{root: root, suffix: ".delivery-" + rand.Text(), existing: map[string]bool{}}
	defer func() { err = tx.finish(err) }()
	for _, name := range names {
		if err := tx.stage(name, files[name]); err != nil {
			return err
		}
	}
	if err := validate(); err != nil {
		return err
	}
	for _, name := range names {
		if err := tx.install(name, files[name] != nil); err != nil {
			return err
		}
	}
	if record != nil {
		return record()
	}
	return nil
}

func (tx *replacements) stage(name string, data []byte) error {
	mode := fs.FileMode(0644)
	info, err := tx.root.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", ErrInvalidTarget, name)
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
		var rollback error
		for _, name := range tx.installed {
			rollback = errors.Join(rollback, tx.root.Remove(name))
		}
		for _, name := range slices.Backward(tx.backups) {
			rollback = errors.Join(rollback, tx.root.Rename(name+tx.suffix+".bak", name))
		}
		if rollback != nil {
			err = errors.Join(ErrRollback, err, rollback)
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
