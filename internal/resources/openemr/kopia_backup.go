package openemr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/kopiastorage"
)

// BackupKopiaSnapshot stores an already verified, quiesced resource snapshot in
// a caller-selected encrypted filesystem repository. It does not stop or alter
// the live OpenEMR instance.
func (o *Owner) BackupKopiaSnapshot(ctx context.Context, id, snapshot, destination string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	absSnapshot, err := filepath.Abs(snapshot)
	if err != nil {
		return Receipt{}, err
	}
	if !inside(p.Snapshots, absSnapshot) {
		return Receipt{}, errors.New("Kopia backup requires a snapshot inside this instance's recovery directory")
	}
	if err = verifySnapshotBundle(absSnapshot, id); err != nil {
		return Receipt{}, err
	}
	dest, err := filepath.Abs(destination)
	if err != nil {
		return Receipt{}, err
	}
	if inside(o.DataRoot, dest) || inside(o.pathsRootCredential(), dest) {
		return Receipt{}, errors.New("Kopia repository must be outside OpenEMR resource state")
	}
	if err = rejectSymlinkPath(dest); err != nil {
		return Receipt{}, err
	}
	reservePath, err := existingAdmissionPath(dest)
	if err != nil {
		return Receipt{}, err
	}
	var result Receipt
	err = o.withAdmissionExtra(ctx, "kopia-backup-"+id, 1<<30, 1<<30, []capacity.DiskJobPath{{Path: reservePath, Role: "OpenEMR Kopia filesystem repository", PeakBytes: 1 << 30}}, func(opCtx context.Context) error {
		var e error
		result, e = o.backupKopiaSnapshot(opCtx, id, absSnapshot, dest)
		return e
	})
	return result, err
}

func verifySnapshotBundle(snapshot, id string) error {
	if err := rejectSymlinkPath(snapshot); err != nil {
		return err
	}
	for _, name := range []string{"database.tar.gz", "site.tar.gz"} {
		if err := validateArchive(filepath.Join(snapshot, name)); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(filepath.Join(snapshot, "manifest.json"))
	if err != nil {
		return err
	}
	var m snapshotManifest
	if json.Unmarshal(b, &m) != nil || m.Schema != 1 || m.InstanceID != id {
		return errors.New("snapshot manifest is invalid or belongs to another instance")
	}
	if m.Version != "8.4.1" && m.Version != "8.5.0" {
		return errors.New("snapshot manifest has an unsupported OpenEMR version")
	}
	for _, f := range []struct{ name, want string }{{"database.tar.gz", m.DatabaseSHA256}, {"site.tar.gz", m.SiteSHA256}} {
		got, err := hashFile(filepath.Join(snapshot, f.name))
		if err != nil {
			return err
		}
		if got != f.want {
			return fmt.Errorf("snapshot hash mismatch: %s", f.name)
		}
	}
	return nil
}

func (o *Owner) backupKopiaSnapshot(ctx context.Context, id, snapshot, destination string) (Receipt, error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	destHash := sha256.Sum256([]byte(destination))
	repoKey := "kopia-" + hex.EncodeToString(destHash[:8])
	config := filepath.Join(p.KopiaRoot, repoKey+".config")
	legacyConfig := filepath.Join(p.Root, repoKey+".config")
	cache := filepath.Join(p.KopiaRoot, "cache")
	policy := kopiastorage.LoadForHost(o.Home)
	if err = policy.CheckBackend("filesystem"); err != nil {
		return Receipt{}, err
	}
	var commonArgs []string
	env := map[string]string{"KOPIA_CONFIG_PATH": config, "KOPIA_CHECK_FOR_UPDATES": "false"}
	connectionArgs := []string{"filesystem", "--path", destination, "--no-check-for-updates", "--no-progress"}
	if policy.Enabled() {
		cache = filepath.Join(policy.CacheRoot, "openemr", id, repoKey)
		logs := filepath.Join(policy.CacheRoot, "logs")
		scratch := policy.ScratchRoot()
		release, guardErr := policy.Guard(ctx, destination, cache, logs, scratch)
		if guardErr != nil {
			return Receipt{}, guardErr
		}
		defer release()
		for _, dir := range []string{logs, scratch} {
			if err = os.MkdirAll(dir, 0o700); err != nil {
				return Receipt{}, err
			}
		}
		commonArgs = []string{"--config-file", config, "--log-dir", logs, "--disable-file-logging", "--disable-content-log", "--no-persist-credentials", "--no-use-keyring"}
		connectionArgs = append(connectionArgs, "--cache-directory", cache)
		env["TMPDIR"] = scratch
	} else {
		connectionArgs = append(connectionArgs, "--disable-file-logging", "--disable-content-log")
	}
	if err = o.migrateKopiaConfig(p, repoKey, config, legacyConfig); err != nil {
		return Receipt{}, err
	}
	password, err := o.ensureKopiaSecret(p.KopiaSecret, p.LegacyKopiaSecret)
	if err != nil {
		return Receipt{}, err
	}
	if err = os.MkdirAll(destination, 0o700); err != nil {
		return Receipt{}, err
	}
	if err = rejectSymlinkPath(destination); err != nil {
		return Receipt{}, err
	}
	if err = os.MkdirAll(p.KopiaRoot, 0o700); err != nil {
		return Receipt{}, err
	}
	if err = os.MkdirAll(cache, 0o700); err != nil {
		return Receipt{}, err
	}
	cfgInfo, cfgErr := os.Lstat(config)
	if errors.Is(cfgErr, os.ErrNotExist) {
		if legacyInfo, legacyErr := os.Lstat(legacyConfig); legacyErr == nil && legacyInfo.Mode().IsRegular() && legacyInfo.Mode().Perm()&0o077 == 0 {
			b, readErr := os.ReadFile(legacyConfig)
			if readErr != nil {
				return Receipt{}, readErr
			}
			if writeErr := os.WriteFile(config, b, 0o600); writeErr != nil {
				return Receipt{}, writeErr
			}
			cfgInfo, cfgErr = os.Lstat(config)
		}
	}
	if cfgErr == nil && (!cfgInfo.Mode().IsRegular() || cfgInfo.Mode().Perm()&0o077 != 0) {
		return Receipt{}, errors.New("Kopia config must be a private regular file")
	}
	if cfgErr != nil && !errors.Is(cfgErr, os.ErrNotExist) {
		return Receipt{}, cfgErr
	}
	env["KOPIA_PASSWORD"] = password
	env["KOPIA_CACHE_DIRECTORY"] = cache
	run := func(args ...string) ([]byte, error) {
		return runKopia(ctx, env, append(commonArgs, args...)...)
	}
	verb := "connect"
	if errors.Is(cfgErr, os.ErrNotExist) {
		entries, e := os.ReadDir(destination)
		if e != nil {
			return Receipt{}, e
		}
		if len(entries) != 0 {
			return Receipt{}, errors.New("Kopia destination is non-empty but has no resource-owned config")
		}
		verb = "create"
	}
	if _, err = run(append([]string{"repository", verb}, connectionArgs...)...); err != nil {
		return Receipt{}, fmt.Errorf("%s OpenEMR Kopia repository: %w", verb, err)
	}
	if verb == "create" {
		if err = os.Chmod(config, 0o600); err != nil {
			return Receipt{}, err
		}
	}
	if policy.Enabled() {
		connection, readErr := kopiastorage.ReadNativeConnection(config)
		if readErr != nil {
			return Receipt{}, fmt.Errorf("read back OpenEMR Kopia storage configuration: %w", readErr)
		}
		if connection.RepositoryPath != destination || connection.CachePath != cache || connection.ReadOnly {
			return Receipt{}, errors.New("OpenEMR Kopia connection did not bind the approved writable repository and cache paths")
		}
	}
	created, err := run("snapshot", "create", snapshot, "--description", "OpenEMR synthetic instance "+id+" recovery snapshot", "--json", "--no-progress")
	if err != nil {
		return Receipt{}, fmt.Errorf("create Kopia snapshot: %w", err)
	}
	verified, err := run("snapshot", "verify", "--sources", snapshot, "--no-progress")
	if err != nil {
		return Receipt{}, fmt.Errorf("verify Kopia snapshot contents: %w", err)
	}
	listed, err := run("snapshot", "list", snapshot, "--json", "--no-progress")
	if err != nil || len(strings.TrimSpace(string(listed))) == 0 {
		return Receipt{}, fmt.Errorf("Kopia snapshot readback failed: %w", err)
	}
	return Receipt{InstanceID: id, Status: "backup-verified", Version: snapshotVersion(snapshot), Snapshot: snapshot, Details: "encrypted filesystem Kopia snapshot created and verified; create output bytes=" + fmt.Sprint(len(created)) + "; verification output bytes=" + fmt.Sprint(len(verified)) + "; list readback bytes=" + fmt.Sprint(len(listed))}, nil
}

func snapshotVersion(snapshot string) string {
	b, err := os.ReadFile(filepath.Join(snapshot, "manifest.json"))
	if err != nil {
		return "unknown"
	}
	var m snapshotManifest
	if json.Unmarshal(b, &m) != nil || m.Version == "" {
		return "unknown"
	}
	return m.Version
}

func (o *Owner) ensureKopiaSecret(path, legacyPath string) (string, error) {
	if err := ensurePrivateDirectoryTree(o.pathsRootCredential(), filepath.Dir(path)); err != nil {
		return "", err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
			return "", errors.New("Kopia password file must be a private regular file")
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return "", e
		}
		return strings.TrimSpace(string(b)), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if copied, copyErr := copyPrivateFileIfPresent(legacyPath, path); copyErr != nil {
		return "", fmt.Errorf("migrate legacy Kopia password: %w", copyErr)
	} else if copied {
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", readErr
		}
		return strings.TrimSpace(string(b)), nil
	}
	value, err := secret()
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
		return "", err
	}
	return value, nil
}

func (o *Owner) migrateKopiaConfig(p paths, repoKey, destination, previousInstanceConfig string) error {
	if err := ensurePrivateDirectoryTree(o.pathsRootCredential(), p.KopiaRoot); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, source := range []string{filepath.Join(p.LegacyKopiaRoot, repoKey+".config"), previousInstanceConfig} {
		copied, err := copyPrivateFileIfPresent(source, destination)
		if err != nil {
			return fmt.Errorf("migrate legacy Kopia config: %w", err)
		}
		if copied {
			return nil
		}
	}
	return nil
}

func runKopia(ctx context.Context, overrides map[string]string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "kopia", args...)
	cmd.Env = make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		cmd.Env = append(cmd.Env, entry)
	}
	for k, v := range overrides {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("kopia %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}
