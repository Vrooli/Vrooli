package openemr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type snapshotManifest struct {
	Schema          int    `json:"schema"`
	InstanceID      string `json:"instance_id"`
	Version         string `json:"version"`
	CreatedAt       string `json:"created_at"`
	DatabaseArchive string `json:"database_archive"`
	SiteArchive     string `json:"site_archive"`
	DatabaseSHA256  string `json:"database_sha256"`
	SiteSHA256      string `json:"site_sha256"`
}

func (o *Owner) Snapshot(ctx context.Context, id string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "snapshot-"+id, func(opCtx context.Context) error { var e error; result, e = o.snapshot(opCtx, id); return e })
	return result, err
}

func (o *Owner) snapshot(ctx context.Context, id string) (receipt Receipt, resultErr error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	if err = rejectSymlinkPath(p.Root); err != nil {
		return Receipt{}, err
	}
	if _, err = os.Stat(p.Root); err != nil {
		return Receipt{}, err
	}
	was, err := o.Status(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if was.Status != "healthy" && was.Status != "stopped" {
		return Receipt{}, fmt.Errorf("snapshot requires healthy or stopped instance, found %s", was.Status)
	}
	if was.Status == "healthy" && was.Database != "healthy" {
		return Receipt{}, fmt.Errorf("snapshot requires a healthy database, found %s", was.Database)
	}
	ver := "unknown"
	if c, ok, inspectErr := o.inspect(ctx, appName(id)); inspectErr != nil {
		return Receipt{}, inspectErr
	} else if ok {
		for v, image := range o.Images.OpenEMR {
			if c.Config.Image == image {
				ver = v
			}
		}
	}
	if ver == "unknown" {
		return Receipt{}, errors.New("snapshot refuses an instance whose OpenEMR image is not in the pinned version profile")
	}
	if was.Status == "healthy" {
		if _, err = o.Stop(ctx, id); err != nil {
			return Receipt{}, err
		}
		defer func() {
			restartCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			if _, restartErr := o.start(restartCtx, id, ver); restartErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("restart OpenEMR after snapshot: %w", restartErr))
			}
		}()
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	dir := filepath.Join(p.Snapshots, stamp)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return Receipt{}, err
	}
	dbFile := filepath.Join(dir, "database.tar.gz")
	siteFile := filepath.Join(dir, "site.tar.gz")
	if err = o.archiveDatabase(ctx, p.Database, dbFile, dir); err != nil {
		return Receipt{}, err
	}
	if err = archiveDir(p.Site, siteFile); err != nil {
		return Receipt{}, err
	}
	dbHash, err := hashFile(dbFile)
	if err != nil {
		return Receipt{}, err
	}
	siteHash, err := hashFile(siteFile)
	if err != nil {
		return Receipt{}, err
	}
	m := snapshotManifest{Schema: 1, InstanceID: id, Version: ver, CreatedAt: stamp, DatabaseArchive: "database.tar.gz", SiteArchive: "site.tar.gz", DatabaseSHA256: dbHash, SiteSHA256: siteHash}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), append(b, '\n'), 0o600); err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "snapshot-verified", Version: ver, Snapshot: dir, SHA256: dbHash + ":" + siteHash}, nil
}
func appName(id string) string { return "vrooli-openemr-app-" + id }

func (o *Owner) archiveDatabase(ctx context.Context, src, dst, snapshotDir string) error {
	if o.Runner != nil { // Fake runners model readable synthetic files in owner tests.
		return archiveDir(src, dst)
	}
	if err := os.Chmod(snapshotDir, 0o777); err != nil {
		return err
	}
	defer os.Chmod(snapshotDir, 0o700)
	// MariaDB's data is owned by its mapped mysql UID, which is not the host
	// caller. Let the pinned DB image read its own files and write the archive
	// into the private snapshot directory; no permissions on the live data tree
	// are widened.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "999:999", "--mount", "type=bind,src="+src+",dst=/source,readonly", "--mount", "type=bind,src="+snapshotDir+",dst=/target", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "tar -czf /target/database.tar.gz -C /source . && chmod 0644 /target/database.tar.gz")
	if err != nil {
		return fmt.Errorf("archive owned MariaDB data: %w", err)
	}
	return nil
}

func archiveDir(src, dst string) error {
	if err := validateTree(src); err != nil {
		return err
	}
	cmd := exec.Command("tar", "-czf", dst, "-C", src, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("archive OpenEMR data: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Chmod(dst, 0o600)
}
func hashFile(path string) (string, error) {
	if err := rejectSymlinkPath(path); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular OpenEMR evidence file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (o *Owner) Restore(ctx context.Context, id, snapshot string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "restore-"+id, func(opCtx context.Context) error { var e error; result, e = o.restore(opCtx, id, snapshot); return e })
	return result, err
}

// VerifySnapshot checks the manifest, archive hashes, and archive entry safety
// without stopping or otherwise contacting the instance. It proves snapshot
// integrity only; it does not prove that the host can mount or restore it.
func (o *Owner) VerifySnapshot(id, snapshot string) (Receipt, error) {
	manifest, abs, err := o.verifySnapshot(id, snapshot)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{InstanceID: id, Status: "snapshot-verified", Version: manifest.Version, Snapshot: abs, SHA256: manifest.DatabaseSHA256 + ":" + manifest.SiteSHA256, Details: "manifest, archive hashes, and archive paths verified offline; restore access and live state are not tested"}, nil
}

func (o *Owner) verifySnapshot(id, snapshot string) (snapshotManifest, string, error) {
	p, err := o.paths(id)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	abs, err := filepath.Abs(snapshot)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	root, err := filepath.Abs(p.Snapshots)
	if err != nil || !inside(root, abs) {
		return snapshotManifest{}, "", errors.New("snapshot must be inside this instance's snapshot directory")
	}
	if err = rejectSymlinkPath(abs); err != nil {
		return snapshotManifest{}, "", err
	}
	manifestPath := filepath.Join(abs, "manifest.json")
	if err = rejectSymlinkPath(manifestPath); err != nil {
		return snapshotManifest{}, "", err
	}
	mb, err := os.ReadFile(manifestPath)
	if err != nil {
		return snapshotManifest{}, "", err
	}
	var m snapshotManifest
	if json.Unmarshal(mb, &m) != nil || m.Schema != 1 || m.InstanceID != id || (m.Version != "8.4.1" && m.Version != "8.5.0") || m.DatabaseArchive != "database.tar.gz" || m.SiteArchive != "site.tar.gz" {
		return snapshotManifest{}, "", errors.New("snapshot manifest is invalid or belongs to another instance")
	}
	for _, item := range []struct{ name, want string }{{m.DatabaseArchive, m.DatabaseSHA256}, {m.SiteArchive, m.SiteSHA256}} {
		archive := filepath.Join(abs, item.name)
		if err = rejectSymlinkPath(archive); err != nil {
			return snapshotManifest{}, "", err
		}
		if err = validateArchive(archive); err != nil {
			return snapshotManifest{}, "", err
		}
		h, hashErr := hashFile(archive)
		if hashErr != nil {
			return snapshotManifest{}, "", hashErr
		}
		if h != item.want {
			return snapshotManifest{}, "", fmt.Errorf("snapshot hash mismatch: %s", item.name)
		}
	}
	return m, abs, nil
}

func (o *Owner) restore(ctx context.Context, id, snapshot string) (Receipt, error) {
	m, abs, err := o.verifySnapshot(id, snapshot)
	if err != nil {
		return Receipt{}, err
	}
	// A restore replaces both live trees in place. Capture a verified recovery
	// point first so an interrupted extraction or failed application start does
	// not silently leave the caller with an unknown target state. Keep that
	// recovery point: it is useful evidence and the only rollback source.
	rollback, err := o.snapshot(ctx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("refusing restore without a verified pre-restore recovery point: %w", err)
	}
	result, applyErr := o.applySnapshot(ctx, id, m, abs)
	if applyErr != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		return recoverFailedRestore(id, rollback, applyErr,
			func(path string) (snapshotManifest, string, error) { return o.verifySnapshot(id, path) },
			func(ctx context.Context, manifest snapshotManifest, path string) (Receipt, error) {
				return o.applySnapshot(ctx, id, manifest, path)
			},
			rollbackCtx)
	}
	result.RecoverySnapshot = rollback.Snapshot
	result.Details = "restore completed; verified pre-restore recovery point retained"
	return result, nil
}

// recoverFailedRestore is the transaction boundary for an interrupted restore.
// The callbacks keep failure injection at the source level: tests can model a
// failed requested apply and observe whether the retained recovery point is
// reapplied, without starting Docker or touching a live instance.
func recoverFailedRestore(id string, recovery Receipt, original error,
	verify func(string) (snapshotManifest, string, error),
	apply func(context.Context, snapshotManifest, string) (Receipt, error), ctx context.Context,
) (Receipt, error) {
	unknown := func(cause error) (Receipt, error) {
		r := Receipt{InstanceID: id, Status: "state-unknown", RecoverySnapshot: recovery.Snapshot,
			Details: "requested restore failed and retained pre-restore state could not be reapplied; target state is unknown"}
		return r, errors.Join(fmt.Errorf("restore failed; target state is unknown: %w", original), cause)
	}
	manifest, path, err := verify(recovery.Snapshot)
	if err != nil {
		return unknown(fmt.Errorf("verify pre-restore recovery point: %w", err))
	}
	recovered, err := apply(ctx, manifest, path)
	if err != nil {
		return unknown(fmt.Errorf("pre-restore recovery failed: %w", err))
	}
	recovered.InstanceID = id
	recovered.Status = "recovered"
	recovered.RecoverySnapshot = recovery.Snapshot
	recovered.Details = "requested restore failed; retained pre-restore snapshot was reapplied and original state recovered"
	return recovered, fmt.Errorf("restore failed; the pre-restore snapshot was reapplied and original state recovered at %s: %w", path, original)
}

func (o *Owner) applySnapshot(ctx context.Context, id string, m snapshotManifest, abs string) (Receipt, error) {
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	if _, err = o.Stop(ctx, id); err != nil {
		return Receipt{}, err
	}
	if err = o.restoreDatabaseArchive(ctx, filepath.Join(abs, "database.tar.gz"), p.Database); err != nil {
		return Receipt{}, err
	}
	if err = o.restoreSiteArchive(ctx, filepath.Join(abs, "site.tar.gz"), p.Site); err != nil {
		return Receipt{}, err
	}
	r, err := o.start(ctx, id, m.Version)
	if err != nil {
		return r, err
	}
	r.Status = "restored"
	r.Snapshot = abs
	r.SHA256 = m.DatabaseSHA256 + ":" + m.SiteSHA256
	return r, nil
}

func (o *Owner) restoreDatabaseArchive(ctx context.Context, archive, dst string) error {
	if o.Runner != nil {
		return replaceFromArchive(archive, dst)
	}
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	// The mapped mysql UID owns the live database tree; restore as that same
	// UID so host remapping and MariaDB's private file modes remain valid.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "999:999", "--mount", "type=bind,src="+archive+",dst=/archive/database.tar.gz,readonly", "--mount", "type=bind,src="+dst+",dst=/database", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "find /database -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf /archive/database.tar.gz -C /database")
	if err != nil {
		return fmt.Errorf("restore owned MariaDB data archive: %w", err)
	}
	return nil
}

func (o *Owner) restoreSiteArchive(ctx context.Context, archive, dst string) error {
	if o.Runner != nil {
		return replaceFromArchive(archive, dst)
	}
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	// Container root is mapped to the host owner of this private path. Restore
	// as that owner, making only this stopped instance tree removable first;
	// extraction writes files back with the host owner that Apache maps to.
	_, err := o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "0", "--mount", "type=bind,src="+archive+",dst=/archive/site.tar.gz,readonly", "--mount", "type=bind,src="+dst+",dst=/site", "--entrypoint", "/bin/sh", o.Images.OpenEMR["8.5.0"], "-c", "chmod -R u+rwX /site && find /site -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf /archive/site.tar.gz -C /site")
	if err != nil {
		return fmt.Errorf("restore owned OpenEMR site archive: %w", err)
	}
	return nil
}

func replaceFromArchive(archive, dst string) error {
	if err := validateArchive(archive); err != nil {
		return err
	}
	if err := rejectSymlinkPath(filepath.Dir(dst)); err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	cmd := exec.Command("tar", "-xzf", archive, "--no-same-owner", "--no-same-permissions", "-C", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("restore OpenEMR data archive: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
