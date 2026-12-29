package releaseinstall

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	"golang.org/x/mod/semver"
)

func (o Options) runtimeRoot(digest string) string {
	return filepath.Join(o.InstallDir, runtimeDirectory, digest)
}

func (o Options) planRuntime(ctx context.Context, r runtimeRelease, anchor []byte) (RuntimePlan, error) {
	target := r.metadata.Target
	p := RuntimePlan{SchemaVersion: 1, Target: target, Profile: r.metadata.Profile, Version: r.info.Version, Revision: r.info.Revision, ManifestSHA256: r.digest}
	binding, err := runtimeBinding(o.Home, o.InstallDir, target, anchor)
	if err != nil {
		return p, err
	}
	p.Binding = binding
	p.RepositorySHA256 = hashBytes([]byte(o.ReleaseBaseURL + "\n" + o.Runtime.Files))
	if _, err := os.Lstat(repocontract.SourceRootPointerPath(o.Home)); !errors.Is(err, os.ErrNotExist) {
		return p, errors.New("this account already has a source installation. Keep it separate from the managed connection")
	}
	current, found, err := ReadReceipt(o.Home)
	if err != nil {
		return p, err
	}
	var identityErr error
	if found {
		if current.Runtime == nil {
			return p, errors.New("this account has a different installation. The managed connection cannot replace it")
		}
		if err := validateRuntimeRecord(o.Home, current, target, anchor); err != nil {
			return p, err
		}
		if o.Runtime.Repair && current.Runtime.ManifestSHA256 != r.digest {
			return p, errors.New("Repair requires the exact release selected by this account. Review the selected fixed release")
		}
		identity, verifyErr := verifiedRuntimeIdentity(ctx, current, target, anchor)
		if verifyErr == nil {
			p.PreviousSHA256 = current.Runtime.ManifestSHA256
			if p.PreviousSHA256 != r.digest && semver.Compare(r.info.Version, identity.Version) <= 0 {
				return p, errors.New("this release would replace a newer or different build. Use a verified recovery copy instead")
			}
		} else {
			if !o.Runtime.Repair || current.Runtime.ManifestSHA256 != r.digest {
				return p, fmt.Errorf("the installed release is missing or damaged. Repair that same fixed release and review it again: %w", verifyErr)
			}
			if err := sameReleaseIdentity(current, r); err != nil {
				return p, err
			}
			p.PreviousSHA256 = r.digest
			identityErr = verifyErr
		}
	}

	if p.PreviousSHA256 != r.digest || identityErr != nil {
		if err := r.checkDetached(o.Home); err != nil {
			return p, err
		}
	}
	root := o.runtimeRoot(r.digest)
	if err := checkRuntimePath(root); err != nil {
		return p, err
	}
	if err := checkRuntimePath(filepath.Dir(ReceiptPath(o.Home))); err != nil {
		return p, err
	}
	files := r.files()
	for _, asset := range files {
		p.RetainedBytes += uint64(asset.Bytes)
	}
	for _, data := range r.proof {
		p.AcquiredBytes += uint64(len(data))
	}
	for _, f := range publicbundle.RuntimeFiles(target) {
		size := uint64(r.metadata.Assets[f.Asset].Bytes)
		if o.bootstrapPath(f.Asset) != "" {
			p.AcquiredBytes += size
		} else if o.Runtime.Files != "" {
			p.LocalBytes += size
		} else {
			p.DownloadBytes += size
		}
	}
	if _, err := os.Lstat(root); err == nil {
		if err := r.verifyDirectory(ctx, root); err != nil {
			if !o.Runtime.Repair {
				return p, err
			}
			p.Repair = true
		} else if identityErr != nil {
			return p, identityErr
		} else {
			p.ReuseBytes, p.DownloadBytes, p.LocalBytes = p.RetainedBytes, 0, 0
			p.Repair = false
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, err
	} else if identityErr != nil {
		p.Repair = true
	}
	// Assets stream directly to their final names in a sibling staging
	// directory. No unpack takes place. Include directories, per-file
	// allocation and space for atomic updates to the ownership records.
	if err := p.addVolume(root, "the managed runtime", p.RetainedBytes-p.ReuseBytes, uint64(len(files)+16)); err != nil {
		return p, err
	}
	if err := p.addVolume(filepath.Dir(ReceiptPath(o.Home)), "installation records", 4<<20, 16); err != nil {
		return p, err
	}
	p.ReviewSHA256, err = p.digest()
	return p, err
}

func installRuntime(ctx context.Context, o Options, anchor []byte) (Result, error) {
	r, err := o.runtimeBootstrap(ctx, anchor)
	if err != nil {
		return Result{}, err
	}
	p, err := o.planRuntime(ctx, r, anchor)
	if err != nil {
		return Result{}, err
	}
	result := Result{Plan: &p, Release: &r.info}
	if expected := o.Runtime.ReviewedSHA256; expected != "" && expected != p.ReviewSHA256 {
		return result, errors.New("the reviewed runtime, location or installed release has changed. Review the new plan")
	}
	if err := p.fits(); err != nil {
		return result, err
	}
	if o.Runtime.ReviewOnly {
		return result, nil
	}

	// One account lock covers both the install and data volumes. Recheck
	// approval after waiting, before any executable is acquired.
	unlock, err := runtimeLock(ctx, o.Home)
	if err != nil {
		return result, err
	}
	defer unlock()
	// Finish or discard an operation interrupted before publication. This
	// runs under the account lock before the approved plan is rechecked.
	reconcileRuntimeDirectory(filepath.Dir(o.runtimeRoot(r.digest)))
	again, err := o.planRuntime(ctx, r, anchor)
	if err != nil {
		return result, err
	}
	if again.ReviewSHA256 != p.ReviewSHA256 {
		return result, errors.New("the installation changed during review. Review it again")
	}
	if err := again.fits(); err != nil {
		return result, err
	}
	if p.ReuseBytes == 0 {
		if err := o.stageRuntime(ctx, r, p.Repair); err != nil {
			return result, err
		}
	}
	root := o.runtimeRoot(r.digest)
	if err := r.verifyDirectory(ctx, root); err != nil {
		return result, err
	}
	cli, _, _ := publicbundle.Paths(p.Target, false)
	// Only expose a command path after the account's receipt selects it.
	// A valid staging directory can survive a blocked or interrupted switch.
	selected := result
	selected.InstallDir, selected.BinaryPath, selected.ReceiptPath = root, filepath.Join(root, cli), ReceiptPath(o.Home)
	if p.PreviousSHA256 == r.digest {
		return selected, nil
	}
	if err := o.recordRuntime(r); err != nil {
		return result, err
	}
	if err := o.activateRuntime(ctx, p, r, selected); err != nil {
		return result, err
	}
	return selected, nil
}

func runtimeLock(ctx context.Context, home string) (func(), error) {
	lock := filepath.Join(filepath.Dir(ReceiptPath(home)), "runtime-install.lock")
	return config.AcquirePrivateFileLock(ctx, lock, config.PrivatePathPolicy{})
}

// Install one immutable generation alongside any existing one. On failure
// only this invocation's private staging directory is discarded. A crash
// after the rename leaves a complete generation which the next run checks
// byte-for-byte before using. No source or data pointer is ever moved.
func (o Options) stageRuntime(ctx context.Context, r runtimeRelease, replace bool) error {
	final := o.runtimeRoot(r.digest)
	parent := filepath.Dir(final)
	if err := config.EnsurePrivateDirectory(parent, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	stage := filepath.Join(parent, ".staging-"+rand.Text())
	if err := config.EnsurePrivateDirectory(stage, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	for _, f := range publicbundle.RuntimeFiles(r.metadata.Target) {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(stage, f.Name)
		size := r.metadata.Assets[f.Asset].Bytes
		if src := o.bootstrapPath(f.Asset); src != "" {
			if err := copyBootstrap(src, path, size); err != nil {
				return err
			}
		} else if err := o.fetchRuntime(ctx, f.Asset, path, size); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if f.Executable {
			mode = 0700
		}
		if err := syncAsset(path, mode, size); err != nil {
			return err
		}
	}
	write := func(name string, data []byte) error {
		path := filepath.Join(stage, filepath.FromSlash(name))
		if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
		if err := syncAsset(path, 0600, int64(len(data))); err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			return nil
		}
		return config.SyncOwnedDirectoryChain(filepath.Dir(path))
	}
	for _, name := range publicbundle.RuntimeDocuments() {
		if err := write(name, r.metadata.Documents[name]); err != nil {
			return err
		}
	}
	for name, data := range r.proof {
		if err := write(runtimeProof+"/"+name, data); err != nil {
			return err
		}
	}
	if err := r.verifyDirectory(ctx, stage); err != nil {
		return err
	}
	if err := publishRuntimeStage(stage, final, replace); err != nil {
		return fmt.Errorf("cannot stage this release. Check write access, close programs using its files and retry: %w", err)
	}
	return nil
}

const (
	runtimeStagePrefix  = ".staging-"
	runtimeRepairPrefix = ".repair-"
)

// publishRuntimeStage puts a complete stage in place. Repair may replace the
// selected generation, but keeps the old tree until publication succeeds so a
// failed or interrupted swap can restore it instead of leaving no program.
func publishRuntimeStage(stage, final string, replace bool) error {
	if !replace {
		return config.PublishOwnedDirectory(stage, final)
	}
	quarantine := filepath.Join(filepath.Dir(final), runtimeRepairPrefix+filepath.Base(final))
	moved := false
	if _, err := os.Lstat(final); err == nil {
		if err := os.RemoveAll(quarantine); err != nil {
			return err
		}
		if err := os.Rename(final, quarantine); err != nil {
			return err
		}
		moved = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := config.PublishOwnedDirectory(stage, final); err != nil {
		if moved {
			if restoreErr := os.Rename(quarantine, final); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore the previous generation: %w", restoreErr))
			}
		}
		return err
	}
	if moved {
		_ = os.RemoveAll(quarantine)
	}
	return nil
}

// reconcileRuntimeDirectory recovers unfinished repairs and removes abandoned
// stages. Only private managed entries with our own prefixes are touched; no
// installed generation, user work or receipt is removed.
func reconcileRuntimeDirectory(parent string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(parent, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		switch {
		case strings.HasPrefix(name, runtimeRepairPrefix):
			digest := strings.TrimPrefix(name, runtimeRepairPrefix)
			if !isHexSHA256(digest) {
				continue
			}
			final := filepath.Join(parent, digest)
			if _, err := os.Lstat(final); errors.Is(err, os.ErrNotExist) {
				_ = os.Rename(path, final)
			} else if err == nil {
				_ = os.RemoveAll(path)
			}
		case strings.HasPrefix(name, runtimeStagePrefix):
			if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
				continue
			}
			_ = os.RemoveAll(path)
		}
	}
}

func copyBootstrap(from, to string, size int64) error {
	info, err := os.Lstat(from)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return errors.New("the reviewed installer file changed")
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyN(out, in, size)
	return errors.Join(copyErr, out.Close())
}

func syncAsset(path string, mode os.FileMode, size int64) error {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		return fmt.Errorf("incomplete managed release file %s", filepath.Base(path))
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return errors.Join(file.Chmod(mode), file.Sync(), file.Close())
}

// Register individual paths so unrelated additions to an installation are
// not claimed as removable. A node disconnect does not remove this runtime.
func (o Options) recordRuntime(r runtimeRelease) error {
	root := o.runtimeRoot(r.digest)
	// Resolve record paths from this verified release. Ambient checkout
	// discovery is inappropriate during a source-independent installation.
	if err := repocontract.PinRuntimeHomeSnapshot(r.layout); err != nil {
		return err
	}
	entries := []cliinstall.InstallEntry{}
	binary := map[string]bool{}
	for _, f := range publicbundle.RuntimeFiles(r.metadata.Target) {
		binary[f.Name] = f.Executable
	}
	for name := range r.files() {
		kind := cliinstall.EntryFile
		if binary[name] {
			kind = cliinstall.EntryBinary
		}
		entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: kind, Path: filepath.Join(root, filepath.FromSlash(name)), Prefix: root})
	}
	receipt := ReceiptPath(o.Home)
	entries = append(entries, cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: receipt, Prefix: filepath.Dir(receipt)})
	if err := o.recordInstall(entries...); err != nil {
		return fmt.Errorf("could not record the managed installation. Check write access, close programs using its records and review the release again: %w", err)
	}
	return nil
}

// The durable receipt is the only activation pointer. Keep the previous
// verified generation for explicit rollback without a second checkout.
func (o Options) activateRuntime(ctx context.Context, p RuntimePlan, r runtimeRelease, result Result) error {
	if err := r.checkDetached(o.Home); err != nil {
		return err
	}
	record := Receipt{
		SchemaVersion: ReceiptSchemaVersion, InstalledAt: time.Now().UTC().Format(time.RFC3339),
		Version: p.Version, Channel: r.info.Channel, Revision: r.info.Revision, BuiltAt: r.info.BuiltAt,
		InstallDir: result.InstallDir, BinaryPath: result.BinaryPath, RunsFrom: result.InstallDir,
		DataOutside: true, SetupProfile: p.Profile,
		Runtime: &repocontract.InstalledRuntime{ManifestSHA256: p.ManifestSHA256, PreviousSHA256: p.PreviousSHA256,
			Binding: p.Binding, OS: p.Target.OS, Arch: p.Target.Arch},
	}

	prior, found, err := ReadReceipt(o.Home)
	if err != nil {
		return err
	}
	if found != (p.PreviousSHA256 != "") || found && (prior.Runtime == nil || prior.Runtime.Binding != p.Binding || prior.Runtime.ManifestSHA256 != p.PreviousSHA256) {
		return errors.New("the active runtime changed before publication. Review it again")
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := config.WritePrivateFileDurable(result.ReceiptPath, append(data, '\n'), 0600, config.PrivatePathPolicy{}); err != nil {
		return fmt.Errorf("could not confirm the release switch. Check write access, close programs using the installation record and review the release again: %w", err)
	}
	return nil
}
