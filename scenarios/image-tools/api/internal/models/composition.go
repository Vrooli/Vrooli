package models

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"image-tools/internal/fetch"
)

// priorInstallRecord is the durable install claim looked up once per install.
type priorInstallRecord struct {
	record InstallRecord
	found  bool
}

func (in *Installer) priorInstall(ctx context.Context, m Model) (priorInstallRecord, error) {
	if !m.RequiresWeights() {
		return priorInstallRecord{}, nil
	}
	if in.State == nil {
		rec, ok := in.installedRecord(ctx, m.ID)
		return priorInstallRecord{record: rec, found: ok}, nil
	}
	rec, ok, err := in.State.Get(ctx, m.ID)
	if err != nil {
		return priorInstallRecord{}, err
	}
	return priorInstallRecord{record: rec, found: ok}, nil
}

// validated returns the prior record when the weights on disk still validate
// against the source (and its build inputs are present): the idempotent path
// that writes no artifacts.
func (p priorInstallRecord) validated(m Model) (InstallRecord, bool) {
	if !m.RequiresWeights() || !p.found || !p.record.Installed || !pathExists(p.record.Path) {
		return InstallRecord{}, false
	}
	if (fetch.Acquirer{}).ValidateInstalled(m.Source, p.record.Path, p.record.Checksum) != nil {
		return InstallRecord{}, false
	}
	if m.BuildProfile != nil && !buildInputsReady(m.BuildProfile, p.record.Path) {
		return InstallRecord{}, false
	}
	return p.record, true
}

func buildOutputReadyAt(profile *BuildProfile, dir string) bool {
	_, ready := buildOutputReady(profile, dir)
	return ready
}

// acquireArtifacts has one publication boundary for downloaded, repo and local
// artifacts. Every path then passes the same build/smoke/lifecycle completion.
func (in *Installer) acquireArtifacts(ctx context.Context, m Model, repoFetch fetch.RepoFetcher, diskProgress func(context.Context, string, int64, int64) error, emit func(int, string)) (InstallRecord, error) {
	prior, err := in.priorInstall(ctx, m)
	if err != nil {
		return InstallRecord{}, err
	}
	if validated, ok := prior.validated(m); ok {
		return validated, nil
	}
	return in.acquireArtifactsFrom(ctx, m, prior, repoFetch, diskProgress, emit)
}

// acquireArtifactsFrom acquires after the caller found no valid prior install.
func (in *Installer) acquireArtifactsFrom(ctx context.Context, m Model, prior priorInstallRecord, repoFetch fetch.RepoFetcher, diskProgress func(context.Context, string, int64, int64) error, emit func(int, string)) (InstallRecord, error) {
	id := m.ID
	acquirer := fetch.Acquirer{Root: in.Root, Download: in.Download, RepoFetch: repoFetch, DiskAvail: in.DiskAvail, DiskProgressObserver: diskProgress}
	if !m.RequiresWeights() {
		rec, _ := in.installedRecord(ctx, id)
		return rec, nil
	}
	previous, hasPrevious := prior.record, prior.found
	if m.RequiresWeights() && m.Source.Manual && m.Source.LocalPath == "" {
		return InstallRecord{}, fmt.Errorf("%w: %q must be installed manually per its docs_url", ErrManualInstall, id)
	}
	pinnedChecksum := ""
	if hasPrevious {
		pinnedChecksum = previous.Checksum
	}
	acquired, err := acquirer.Acquire(ctx, m.Source, in.modelDir(id), pinnedChecksum, m.SizeMBApprox, emit)
	if err != nil {
		return InstallRecord{}, fmt.Errorf("models: acquire %q: %w", id, err)
	}
	rec := InstallRecord{ID: id, Installed: true, Path: acquired.Path, Checksum: acquired.Checksum, SizeBytes: acquired.SizeBytes, InstalledAt: in.now()}

	if in.State != nil {
		if err := in.State.Set(ctx, rec); err != nil {
			return rec, err
		}
	}
	return rec, nil
}

// VerifyInstalledComposition reads the managed installation under the model use gate.
func (in *Installer) VerifyInstalledComposition(ctx context.Context, id string) (string, error) {
	release, err := in.useGate().Acquire(id)
	if err != nil {
		return "", err
	}
	defer release()
	m, err := in.Resolve(ctx, id)
	if err != nil {
		return "", err
	}
	if in.State == nil || !m.RequiresWeights() || m.Source.LocalPath != "" {
		return "", errors.New("verified managed installation required")
	}
	if len(m.Source.HubCompanions) > 0 {
		return "", errors.New("models: composition includes companions outside the managed model tree")
	}
	record, ok := in.installedRecord(ctx, id)
	if !ok || filepath.Clean(record.Path) != filepath.Clean(in.modelDir(id)) {
		return "", errors.New("verified managed installation required")
	}
	if !m.Source.HasRepo() {
		assets, err := m.Source.ResolvedAssets()
		if err != nil {
			return "", err
		}
		for i, asset := range assets {
			if asset.SHA256 == "" && (i != 0 || m.Source.Checksum.Value == "") {
				return "", fmt.Errorf("models: artifact %q requires a catalog checksum", asset.Filename)
			}
		}
	} else if m.Source.Checksum.Value == "" {
		return "", errors.New("models: repository composition requires a catalog tree checksum")
	}
	digest, _, err := (fetch.Acquirer{}).ValidateInstalledTree(ctx, m.Source, record.Path)
	return digest, err
}

// AdoptExisting records the install receipt for a catalog model whose files
// already sit at its managed location (<Root>/models/<id>) without one, after
// checking them against the catalog source (pinned file hashes, repo file pins
// and a declared tree checksum). Nothing is moved or downloaded; the caller
// should run Install afterwards to revalidate the runtime.
func (in *Installer) AdoptExisting(ctx context.Context, id string) (InstallRecord, error) {
	release, err := in.useGate().AcquireExclusive(id)
	if err != nil {
		return InstallRecord{}, err
	}
	defer release()
	m, err := in.Resolve(ctx, id)
	if err != nil {
		return InstallRecord{}, err
	}
	if in.State == nil {
		return InstallRecord{}, errors.New("models: durable install state is required to record a receipt")
	}
	if existing, ok, err := in.State.Get(ctx, id); err != nil {
		return InstallRecord{}, err
	} else if ok && existing.Installed && pathExists(existing.Path) {
		return InstallRecord{}, fmt.Errorf("models: %q already has an install receipt", id)
	}
	dir := in.modelDir(id)
	if !dirExists(dir) {
		return InstallRecord{}, fmt.Errorf("models: no files for %q at %s", id, dir)
	}
	sum, size, err := (fetch.Acquirer{}).ValidateInstalledTree(ctx, m.Source, dir)
	if err != nil {
		return InstallRecord{}, fmt.Errorf("models: validate and hash %s for %q: %w", dir, id, err)
	}
	rec := InstallRecord{ID: id, Installed: true, Path: dir, Checksum: sum, SizeBytes: size, InstalledAt: in.now()}
	return rec, in.State.Set(ctx, rec)
}
