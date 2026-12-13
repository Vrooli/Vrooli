package wordpress

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

func (o *Owner) inspectVolume(ctx context.Context, name string) (map[string]string, bool, error) {
	output, err := o.runner().Run(ctx, "volume", "inspect", "--format", "{{json .Labels}}", name)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "no such volume") || strings.Contains(message, "no such object") || strings.Contains(message, "volume "+strings.ToLower(name)+" not found") {
			return nil, false, nil
		}
		return nil, false, err
	}
	var labels map[string]string
	if json.Unmarshal(output, &labels) != nil {
		return nil, false, errors.New("Docker returned invalid WordPress volume labels")
	}
	return labels, true, nil
}

func (o *Owner) inspectNetwork(ctx context.Context, name string) (map[string]string, bool, error) {
	output, err := o.runner().Run(ctx, "network", "inspect", "--format", "{{json .Labels}}", name)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "no such network") || strings.Contains(message, "no such object") || strings.Contains(message, "network "+strings.ToLower(name)+" not found") {
			return nil, false, nil
		}
		return nil, false, err
	}
	var labels map[string]string
	if json.Unmarshal(output, &labels) != nil {
		return nil, false, errors.New("Docker returned invalid WordPress network labels")
	}
	return labels, true, nil
}

func (o *Owner) ensureContainer(ctx context.Context, name, siteID, kind string, createArgs []string) (containerInfo, error) {
	info, exists, err := o.inspectContainer(ctx, name)
	if err != nil {
		return containerInfo{}, err
	}
	if exists {
		if !ownsContainer(info, siteID, kind) {
			return containerInfo{}, ErrForeignObject
		}
		if info.State.Status != "running" {
			if _, err := o.runner().Run(ctx, "start", name); err != nil {
				return containerInfo{}, fmt.Errorf("start owned WordPress %s container: %w", kind, err)
			}
			info, exists, err = o.inspectContainer(ctx, name)
			if err != nil {
				return containerInfo{}, err
			}
			if !exists || !ownsContainer(info, siteID, kind) || info.State.Status != "running" {
				return containerInfo{}, fmt.Errorf("restarted WordPress %s container did not attest its owner labels and running state", kind)
			}
		}
		return info, nil
	}
	if _, err := o.runner().Run(ctx, createArgs...); err != nil {
		return containerInfo{}, fmt.Errorf("create owned WordPress %s container: %w", kind, err)
	}
	info, exists, err = o.inspectContainer(ctx, name)
	if err != nil {
		return containerInfo{}, err
	}
	if !exists || !ownsContainer(info, siteID, kind) {
		return containerInfo{}, fmt.Errorf("WordPress %s container did not attest its owner labels", kind)
	}
	return info, nil
}

// Stop stops only the matching site's verified containers and keeps its data,
// network and recipe state for the next start.
func (o *Owner) Stop(ctx context.Context, siteID string) (SiteStatus, error) {
	if err := validateSiteID(siteID); err != nil {
		return SiteStatus{}, err
	}
	_, databaseName, siteName := objectNames(siteID)
	for _, target := range []struct{ name, kind string }{{siteName, "site"}, {databaseName, "database"}} {
		info, exists, err := o.inspectContainer(ctx, target.name)
		if err != nil {
			return SiteStatus{}, err
		}
		if !exists {
			continue
		}
		if !ownsContainer(info, siteID, target.kind) {
			return SiteStatus{}, ErrForeignObject
		}
		if info.State.Status == "running" {
			if _, err := o.runner().Run(ctx, "stop", "--time", fmt.Sprint(ContainerStopSeconds), target.name); err != nil {
				return SiteStatus{}, fmt.Errorf("stop owned WordPress %s container: %w", target.kind, err)
			}
		}
	}
	return SiteStatus{SiteID: siteID, Status: "stopped", Database: "stopped", WordPress: "stopped"}, nil
}

// Reset removes only the site's owner-verified containers, network and exact
// dedicated data directory, then recreates a clean site. Snapshots are kept.
func (o *Owner) Reset(ctx context.Context, siteID string) (SiteStatus, error) {
	if err := validateSiteID(siteID); err != nil {
		return SiteStatus{}, err
	}
	if _, err := o.Stop(ctx, siteID); err != nil {
		return SiteStatus{}, err
	}
	networkName, databaseName, siteName := objectNames(siteID)
	for _, target := range []struct{ name, kind string }{{siteName, "site"}, {databaseName, "database"}} {
		info, exists, err := o.inspectContainer(ctx, target.name)
		if err != nil {
			return SiteStatus{}, err
		}
		if !exists {
			continue
		}
		if !ownsContainer(info, siteID, target.kind) {
			return SiteStatus{}, ErrForeignObject
		}
		if _, err := o.runner().Run(ctx, "rm", "--force", target.name); err != nil {
			return SiteStatus{}, fmt.Errorf("remove owned WordPress %s container: %w", target.kind, err)
		}
	}
	labels, exists, err := o.inspectNetwork(ctx, networkName)
	if err != nil {
		return SiteStatus{}, err
	}
	if exists {
		if labels[labelResource] != resourceLabelValue || labels[labelSiteID] != siteID {
			return SiteStatus{}, ErrForeignObject
		}
		if _, err := o.runner().Run(ctx, "network", "rm", networkName); err != nil {
			return SiteStatus{}, fmt.Errorf("remove owned WordPress site network: %w", err)
		}
	}
	for _, target := range []struct{ name, kind string }{{siteVolumePrefix + siteID, "site-data"}, {databaseVolumePrefix + siteID, "database-data"}} {
		labels, exists, err := o.inspectVolume(ctx, target.name)
		if err != nil {
			return SiteStatus{}, err
		}
		if !exists {
			continue
		}
		if labels[labelResource] != resourceLabelValue || labels[labelObjectKind] != target.kind || labels[labelSiteID] != siteID {
			return SiteStatus{}, ErrForeignObject
		}
		if _, err := o.runner().Run(ctx, "volume", "rm", target.name); err != nil {
			return SiteStatus{}, fmt.Errorf("remove owned WordPress %s volume: %w", target.kind, err)
		}
	}
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return SiteStatus{}, err
	}
	if err := o.resetSiteData(ctx, siteID, paths); err != nil {
		return SiteStatus{}, err
	}
	return o.Start(ctx, siteID)
}

func (o *Owner) resetSiteData(ctx context.Context, siteID string, paths sitePaths) error {
	for _, legacy := range []string{filepath.Join(paths.Root, "database"), filepath.Join(paths.Root, "site")} {
		info, err := os.Lstat(legacy)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("refusing to reset legacy WordPress data through unsafe path %s", legacy)
		}
		uid, gid, err := directoryOwnerID(info)
		if err != nil {
			return err
		}
		if _, err := o.runner().Run(ctx, "run", "--rm", "--user", fmt.Sprintf("%d:%d", uid, gid), "--network", "none", "--mount", "type=bind,src="+legacy+",dst=/legacy", "--entrypoint", "/bin/sh", o.Profile.CLI.Reference, "-c", "rm -rf /legacy/* /legacy/.[!.]* /legacy/..?*"); err != nil {
			return fmt.Errorf("clear legacy WordPress bind mount %s through the owner container: %w", legacy, err)
		}
		if err := os.Remove(legacy); err != nil {
			return fmt.Errorf("remove empty legacy WordPress data directory %s: %w", legacy, err)
		}
	}
	if err := rejectSymlinkAncestors(paths.Root); err != nil {
		return err
	}
	if err := verifyPathInside(o.DataRoot, paths.Root); err != nil {
		return err
	}
	if err := os.Remove(paths.Secrets); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove WordPress site credential file: %w", err)
	}
	if err := os.Remove(paths.Root); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove empty WordPress site metadata directory: %w", err)
	}
	return nil
}

// Status returns Docker and HTTP readiness for one site without exposing site
// configuration or database credentials.
func (o *Owner) Status(ctx context.Context, siteID string) (SiteStatus, error) {
	if err := validateSiteID(siteID); err != nil {
		return SiteStatus{}, err
	}
	_, databaseName, siteName := objectNames(siteID)
	db, dbExists, err := o.inspectContainer(ctx, databaseName)
	if err != nil {
		return SiteStatus{}, err
	}
	site, siteExists, err := o.inspectContainer(ctx, siteName)
	if err != nil {
		return SiteStatus{}, err
	}
	status := SiteStatus{SiteID: siteID, Status: "stopped", Database: "stopped", WordPress: "stopped"}
	if dbExists {
		if !ownsContainer(db, siteID, "database") {
			return SiteStatus{}, ErrForeignObject
		}
		status.Database = db.State.Status
	}
	if siteExists {
		if !ownsContainer(site, siteID, "site") {
			return SiteStatus{}, ErrForeignObject
		}
		status.WordPress = site.State.Status
	}
	if !dbExists || !siteExists || db.State.Status != "running" || site.State.Status != "running" {
		return status, nil
	}
	url, err := o.siteURL(ctx, siteName, site)
	if err != nil {
		return SiteStatus{}, err
	}
	if err := o.checkHTTP(ctx, url+"/wp-login.php"); err != nil {
		status.Status = "starting"
		status.URL = url
		return status, nil
	}
	status.Status, status.URL = "running", url
	return status, nil
}

// Snapshot captures a bounded MariaDB-consistent SQL export and WordPress
// plugin/content tree in one atomically published gzip tar archive.
func (o *Owner) Snapshot(ctx context.Context, siteID string) (receipt SnapshotReceipt, returnErr error) {
	if err := validateSiteID(siteID); err != nil {
		return SnapshotReceipt{}, err
	}
	status, err := o.Status(ctx, siteID)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	if status.Status != "running" {
		return SnapshotReceipt{}, fmt.Errorf("WordPress site %q must be running and ready to snapshot", siteID)
	}
	_, _, siteName := objectNames(siteID)
	paths, err := o.instancePaths(siteID, false)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	secrets, err := o.ensureSecrets(paths)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	if _, err := o.runner().Run(ctx, "pause", siteName); err != nil {
		return SnapshotReceipt{}, fmt.Errorf("pause owned WordPress site for a consistent snapshot: %w", err)
	}
	defer func() {
		unpauseCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := o.runner().Run(unpauseCtx, "unpause", siteName); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("resume owned WordPress site after snapshot: %w", err))
		}
	}()
	snapshotDir := filepath.Join(o.DataRoot, "snapshots")
	if err := ensureSafeDir(o.DataRoot, snapshotDir); err != nil {
		return SnapshotReceipt{}, err
	}
	stage, err := os.MkdirTemp(snapshotDir, ".wordpress-snapshot-*")
	if err != nil {
		return SnapshotReceipt{}, fmt.Errorf("create WordPress snapshot staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	dumpPath := filepath.Join(stage, "database.sql")
	dump, err := os.OpenFile(dumpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	boundedDump := &boundedWriter{Writer: dump, remaining: SnapshotMaxBytes}
	command := append(o.wpCLIArgs(siteName, secrets.DatabasePassword, true), "wp", "db", "export", "-")
	if writer, ok := o.runner().(outputRunner); ok {
		err = writer.RunOutput(ctx, boundedDump, command...)
	} else {
		var output []byte
		output, err = o.runner().Run(ctx, command...)
		if err == nil {
			_, err = boundedDump.Write(output)
		}
	}
	closeErr := dump.Close()
	if err != nil {
		return SnapshotReceipt{}, fmt.Errorf("export WordPress database through WP-CLI: %w", err)
	}
	if closeErr != nil {
		return SnapshotReceipt{}, closeErr
	}
	if boundedDump.exceeded {
		return SnapshotReceipt{}, fmt.Errorf("WordPress SQL dump exceeds %d-byte snapshot limit", SnapshotMaxBytes)
	}
	contentPath := filepath.Join(stage, "wp-content.tar")
	content, err := os.OpenFile(contentPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	boundedContent := &boundedWriter{Writer: content, remaining: SnapshotMaxBytes}
	contentCommand := []string{"run", "--rm", "--volumes-from", siteName + ":ro", o.Profile.CLI.Reference, "sh", "-c", "tar -C /var/www/html/wp-content -cf - ."}
	if writer, ok := o.runner().(outputRunner); ok {
		err = writer.RunOutput(ctx, boundedContent, contentCommand...)
	} else {
		var output []byte
		output, err = o.runner().Run(ctx, contentCommand...)
		if err == nil {
			_, err = boundedContent.Write(output)
		}
	}
	closeErr = content.Close()
	if err != nil {
		return SnapshotReceipt{}, fmt.Errorf("snapshot WordPress content through the owner container: %w", err)
	}
	if closeErr != nil {
		return SnapshotReceipt{}, closeErr
	}
	if boundedContent.exceeded {
		return SnapshotReceipt{}, fmt.Errorf("WordPress content exceeds %d-byte snapshot limit", SnapshotMaxBytes)
	}
	archivePath := filepath.Join(stage, "snapshot.tar.gz")
	archive, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	hash := sha256.New()
	limitWriter := &boundedWriter{Writer: io.MultiWriter(archive, hash), remaining: SnapshotMaxBytes}
	gz := gzip.NewWriter(limitWriter)
	tarWriter := tar.NewWriter(gz)
	meta, _ := json.Marshal(map[string]string{"siteId": siteID, "createdAt": time.Now().UTC().Format(time.RFC3339Nano), "siteImage": o.Profile.Site.Reference, "databaseImage": o.Profile.Database.Reference})
	writeErr := writeTarBytes(tarWriter, "meta.json", meta)
	if writeErr == nil {
		writeErr = writeTarFile(tarWriter, "database.sql", dumpPath)
	}
	if writeErr == nil {
		writeErr = writeTarFile(tarWriter, "wp-content.tar", contentPath)
	}
	if err := tarWriter.Close(); writeErr == nil {
		writeErr = err
	}
	if err := gz.Close(); writeErr == nil {
		writeErr = err
	}
	if err := archive.Close(); writeErr == nil {
		writeErr = err
	}
	if writeErr != nil {
		return SnapshotReceipt{}, fmt.Errorf("write WordPress snapshot: %w", writeErr)
	}
	if limitWriter.exceeded {
		return SnapshotReceipt{}, fmt.Errorf("WordPress snapshot exceeds %d-byte limit", SnapshotMaxBytes)
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	name := siteID + "-" + stamp + "-" + hex.EncodeToString(hash.Sum(nil)[:6]) + ".tar.gz"
	finalPath := filepath.Join(snapshotDir, name)
	if err := os.Rename(archivePath, finalPath); err != nil {
		return SnapshotReceipt{}, fmt.Errorf("publish WordPress snapshot: %w", err)
	}
	info, err := os.Stat(finalPath)
	if err != nil {
		return SnapshotReceipt{}, err
	}
	return SnapshotReceipt{SiteID: siteID, Path: finalPath, SHA256: hex.EncodeToString(hash.Sum(nil)), Bytes: info.Size()}, nil
}
