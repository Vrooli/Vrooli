package runtimeapp

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
)

func copyFile(source, dest string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return err
	}
	return out.Close()
}

func verifySnapshotFile(captured string, file ForceSnapshotFile) error {
	if file.Digest == "" {
		// Receipts written before digests were recorded cannot be verified;
		// their capture was already integrity-checked when it was written.
		return nil
	}
	digest, _, err := digestFile(captured)
	if err != nil {
		return fmt.Errorf("read the snapshot copy: %w", err)
	}
	if digest != file.Digest {
		return fmt.Errorf("snapshot copy does not match its recorded digest (recorded %s, found %s)", file.Digest, digest)
	}
	return nil
}

func restoreOne(captured, target string, mode uint32) error {
	// A restored store file may live in a directory the candidate removed, so
	// the restore creates it rather than failing on a missing parent.
	if _, err := config.EnsureOwnedDir(filepath.Dir(target)); err != nil {
		return err
	}
	// Stage the restored bytes first so a failed copy cannot destroy the file
	// it was meant to replace, then replace it in one step.
	staged, err := stageCopy(captured, filepath.Dir(target))
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	if mode != 0 {
		if err := os.Chmod(staged, os.FileMode(mode)); err != nil {
			return err
		}
	}
	if path.Ext(target) == ".db" {
		// A surviving write-ahead log or rollback journal would be replayed
		// over the restored database, so neither may outlive the main file.
		// The journal is the older mechanism but still appears after a crash
		// mid-transaction.
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			os.RemoveAll(target + suffix)
		}
	}
	if err := platform.AtomicReplace(staged, target); err != nil {
		return err
	}
	return nil
}

// stageCopy writes source's bytes into a new temporary file in dir and returns
// its path. The caller publishes it with an atomic replace.
func stageCopy(source, dir string) (string, error) {
	staged, err := os.CreateTemp(dir, ".restore-*")
	if err != nil {
		return "", err
	}
	name := staged.Name()
	fail := func(err error) (string, error) {
		staged.Close()
		os.Remove(name)
		return "", err
	}
	in, err := os.Open(source)
	if err != nil {
		return fail(err)
	}
	defer in.Close()
	if _, err := io.Copy(staged, in); err != nil {
		return fail(err)
	}
	if err := staged.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := staged.Sync(); err != nil {
		return fail(err)
	}
	if err := staged.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

func writeFileExclusive(name string, data []byte) error {
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
