package releaseinstall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

func (r runtimeRelease) files() map[string]publicbundle.RuntimeAsset {
	files := map[string]publicbundle.RuntimeAsset{}
	for _, f := range r.metadata.Files() {
		files[f.Name] = r.metadata.Assets[f.Asset]
	}
	for path, raw := range r.metadata.Documents {
		files[path] = publicbundle.RuntimeAsset{SHA256: hashBytes(raw), Bytes: int64(len(raw))}
	}
	for name, raw := range r.proof {
		files[runtimeProof+"/"+name] = publicbundle.RuntimeAsset{SHA256: hashBytes(raw), Bytes: int64(len(raw))}
	}
	return files
}

// A versioned runtime is a closed set. Root and file metadata alone never
// authorize a changed binary, extra executable, missing schema or redirected
// contract. Workspaces and mutable data live outside this tree.
func (r runtimeRelease) verifyDirectory(ctx context.Context, root string) error {
	if err := checkRuntimePath(root); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(root, info, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	files := r.files()
	dirs := map[string]bool{".": true}
	for name := range files {
		for dir := filepath.Dir(filepath.FromSlash(name)); dir != "."; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}

	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// Re-open the named entry for a current file identity. Directory
		// enumeration can have an older or unavailable volume/file ID.
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode().Type() != d.Type() {
			return errors.New("file type changed during the runtime check")
		}
		if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
			return fmt.Errorf("check installed permissions %s: %w", rel, err)
		}
		if d.IsDir() && dirs[rel] {
			return nil
		}
		key := filepath.ToSlash(rel)
		asset, ok := files[key]
		if !ok || !info.Mode().IsRegular() || info.Size() != asset.Bytes {
			return fmt.Errorf("unexpected or changed managed runtime file %s", key)
		}
		if err := verifyRuntimeFile(ctx, path, info, asset); err != nil {
			return fmt.Errorf("check managed runtime file %s: %w", key, err)
		}
		delete(files, key)
		return nil
	})
	if err != nil {
		return err
	}
	if len(files) != 0 {
		return errors.New("the managed runtime is incomplete")
	}
	// A build can only be used if this is a real contract root.
	found, err := repocontract.FindRepoRoot(root)
	if err != nil || found != root {
		return errors.New("the managed runtime contract is invalid")
	}
	cli, _, _ := publicbundle.Paths(r.metadata.Target, false)
	raw, err := readRegular(filepath.Join(root, cli+publicbundle.SidecarSuffix), 128)
	if err != nil || !isHexSHA256(strings.TrimSpace(string(raw))) {
		return errors.New("the managed runtime has no usable build fingerprint")
	}
	return ctx.Err()
}

func verifyRuntimeFile(ctx context.Context, path string, info os.FileInfo, want publicbundle.RuntimeAsset) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("the file changed before verification")
	}
	hash := sha256.New()
	for rem := want.Bytes; rem > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(hash, f, min(rem, 1<<20))
		if err != nil {
			return err
		}
		rem -= n
	}
	end, err := f.Stat()
	if err != nil || end.Size() != want.Bytes || fmt.Sprintf("%x", hash.Sum(nil)) != want.SHA256 {
		return errors.New("the installed file does not match the signed release")
	}
	return nil
}

// readGeneration replays the original signature check against the verifier's
// pinned public key. A local receipt selects a generation but cannot sign it.
func readGeneration(ctx context.Context, root, digest string, target publicbundle.Target, anchor []byte) (runtimeRelease, error) {
	var r runtimeRelease
	if !isHexSHA256(digest) || filepath.Base(root) != digest || filepath.Base(filepath.Dir(root)) != runtimeDirectory || !publicbundle.RuntimeTarget(target) {
		return r, errors.New("invalid managed runtime location or target")
	}
	dir := filepath.Join(root, runtimeProof)
	if err := checkRuntimePath(dir); err != nil {
		return r, err
	}
	r.proof = map[string][]byte{}
	for name, limit := range map[string]int64{
		ManifestAsset: manifestLimit, SignatureAsset: signatureLimit,
		InfoAsset: provenanceLimit, publicbundle.RuntimeAssetName(target): publicbundle.MaxRuntimeInfoBytes,
	} {
		b, err := readRegular(filepath.Join(dir, name), limit)
		if err != nil {
			return r, err
		}
		r.proof[name] = b
	}
	if err := r.authenticate(target, anchor); err != nil {
		return r, err
	}
	if r.digest != digest {
		return r, errors.New("another release replaced this managed runtime")
	}
	info, err := loadReleaseInfo(r.proof[InfoAsset])
	if err != nil {
		return r, err
	}
	if err := r.readInfo(info.Version, target); err != nil {
		return r, err
	}
	if err := r.readIndex(target); err != nil {
		return r, err
	}
	return r, r.verifyDirectory(ctx, root)
}

// RuntimeCompanion is the verified, exact-release Windows Desktop Companion
// availability for one account. It grants no activation, capability or OS
// change.
type RuntimeCompanion struct {
	Path           string
	Asset          string
	SHA256         string
	Version        string
	Revision       string
	ManifestSHA256 string
}

// RuntimeIdentity binds the receipt to the agent digest from its signed
// release. Never derive expected process identity from a later disk read.
type RuntimeIdentity struct {
	Receipt
	AgentSHA256 string
	Companion   *RuntimeCompanion
}

// VerifiedRuntime checks the installation selected by the current account,
// including its binary set, contracts and signed provenance. It never changes
// the release or falls back to a checkout upon a verification failure.
func VerifiedRuntime(ctx context.Context, home string) (RuntimeIdentity, bool, error) {
	return verifiedRuntime(ctx, home, publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, installtrust.ReleasePublicKey())
}

// RetainedRuntime is the verified predecessor named by the current account's
// receipt. It is the only supported rollback source.
type RetainedRuntime struct {
	Version        string
	Revision       string
	ManifestSHA256 string
	BinaryPath     string
	AgentSHA256    string
}

// VerifiedPreviousRuntime checks the retained predecessor selected by the
// current account without changing the receipt or the active release. It still
// verifies the predecessor when the active generation is damaged.
func VerifiedPreviousRuntime(ctx context.Context, home string) (RetainedRuntime, bool, error) {
	return verifiedPreviousRuntime(ctx, home, publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, installtrust.ReleasePublicKey())
}

func verifiedPreviousRuntime(ctx context.Context, home string, target publicbundle.Target, anchor []byte) (RetainedRuntime, bool, error) {
	receipt, found, err := runtimeRecord(home, target, anchor)
	if err != nil || !found {
		return RetainedRuntime{}, false, err
	}
	previous := receipt.Runtime.PreviousSHA256
	if previous == "" {
		return RetainedRuntime{}, false, nil
	}
	base := filepath.Dir(filepath.Dir(receipt.InstallDir))
	root := filepath.Join(base, runtimeDirectory, previous)
	r, err := readGeneration(ctx, root, previous, target, anchor)
	if err != nil {
		return RetainedRuntime{}, true, err
	}
	cli, _, _ := publicbundle.Paths(target, false)
	return RetainedRuntime{
		Version: r.info.Version, Revision: r.info.Revision, ManifestSHA256: previous,
		BinaryPath: filepath.Join(root, cli), AgentSHA256: r.metadata.Assets[publicbundle.AgentAssetName(target)].SHA256,
	}, true, nil
}

// RuntimeExecutable recognizes an invocation from the managed installation
// layout before command dispatch. This selects the restricted command set.
// It confers no trust. RunningRuntime still needs to verify the active bytes.
func RuntimeExecutable() (string, error) {
	if runtime.GOOS != "windows" {
		return "", nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	root := filepath.Dir(exe)
	if !strings.EqualFold(filepath.Base(filepath.Dir(root)), runtimeDirectory) || !isHexSHA256(filepath.Base(root)) {
		return "", nil
	}
	return exe, nil
}

// RunningRuntime checks the physical executable, before reading any source
// override. A retained, moved or broken generation is never a checkout or
// an invitation to rebuild commands in the managed installation.
func RunningRuntime(ctx context.Context) (string, error) {
	exe, err := RuntimeExecutable()
	if err != nil || exe == "" {
		return "", err
	}
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	receipt, managed, err := VerifiedRuntime(ctx, home)
	if err != nil {
		return "", err
	}
	if !managed || !strings.EqualFold(exe, receipt.BinaryPath) ||
		!isHexSHA256(buildinfo.Fingerprint) || !buildinfo.SidecarMatches(exe, buildinfo.Fingerprint) {
		return "", errors.New("this program is not the active managed release. Use the selected version or recover the previous release")
	}
	if err := buildinfo.PinCompiledRuntimeHome(); err != nil {
		return "", err
	}
	return receipt.InstallDir, nil
}

func runtimeRecord(home string, target publicbundle.Target, anchor []byte) (Receipt, bool, error) {
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Runtime == nil {
		return Receipt{}, false, err
	}
	if err := validateRuntimeRecord(home, receipt, target, anchor); err != nil {
		return Receipt{}, true, err
	}
	return receipt, true, nil
}

// validateRuntimeRecord authenticates the durable selection itself without
// reading a generation. Repair uses it to approve replacing damaged bytes
// only for the exact account, location and release the receipt selected.
func validateRuntimeRecord(home string, receipt Receipt, target publicbundle.Target, anchor []byte) error {
	if receipt.Runtime == nil {
		return errors.New("this account has a different installation. The managed connection cannot replace it")
	}
	path := ReceiptPath(home)
	if err := checkRuntimePath(filepath.Dir(path)); err != nil {
		return err
	}
	for _, name := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if err := config.VerifyPrivatePath(name, info, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(repocontract.SourceRootPointerPath(home)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("conflicting source installation")
	}
	record := receipt.Runtime
	base := filepath.Dir(filepath.Dir(receipt.InstallDir))
	binding, err := runtimeBinding(home, base, target, anchor)
	if err != nil {
		return err
	}
	cli, _, _ := publicbundle.Paths(target, false)
	if !isHexSHA256(record.ManifestSHA256) || record.PreviousSHA256 != "" && (!isHexSHA256(record.PreviousSHA256) || record.ManifestSHA256 == record.PreviousSHA256) ||
		!receipt.DataOutside || receipt.DataLeftIn != "" || record.Binding != binding || record.OS != target.OS || record.Arch != target.Arch ||
		receipt.InstallDir != filepath.Join(base, runtimeDirectory, record.ManifestSHA256) ||
		receipt.BinaryPath != filepath.Join(receipt.InstallDir, cli) || receipt.RunsFrom != receipt.InstallDir ||
		receipt.SourceRoot != "" || receipt.SourceDigest != "" || receipt.CLIOnly || receipt.SetupProfile != setupcontract.ProfileMinimal {
		return errors.New("this runtime record belongs to a different account, installation or profile")
	}
	return nil
}

func sameReleaseIdentity(receipt Receipt, r runtimeRelease) error {
	if receipt.Runtime == nil || receipt.Version != r.info.Version || receipt.Revision != r.info.Revision ||
		receipt.Channel != r.info.Channel || receipt.Dirty != r.info.Dirty || receipt.BuiltAt != r.info.BuiltAt {
		return errors.New("repair requires the exact release selected by this account. Review the selected fixed release")
	}
	return nil
}

func verifiedRuntimeIdentity(ctx context.Context, receipt Receipt, target publicbundle.Target, anchor []byte) (RuntimeIdentity, error) {
	if receipt.Runtime == nil {
		return RuntimeIdentity{}, errors.New("this account has no managed runtime selection")
	}
	record := receipt.Runtime
	r, err := readGeneration(ctx, receipt.InstallDir, record.ManifestSHA256, target, anchor)
	if err != nil {
		return RuntimeIdentity{}, err
	}
	if receipt.Version != r.info.Version || receipt.Revision != r.info.Revision || receipt.Channel != r.info.Channel || receipt.Dirty || receipt.BuiltAt != r.info.BuiltAt {
		return RuntimeIdentity{}, errors.New("installed runtime and signed release identity do not match")
	}
	if err := repocontract.PinRuntimeHomeSnapshot(r.layout); err != nil {
		return RuntimeIdentity{}, err
	}
	identity := RuntimeIdentity{Receipt: receipt, AgentSHA256: r.metadata.Assets[publicbundle.AgentAssetName(target)].SHA256}
	if r.metadata.SchemaVersion == publicbundle.RuntimeSchema && publicbundle.RuntimeTarget(target) {
		asset := publicbundle.CompanionAssetName(target)
		if digest, ok := r.metadata.Assets[asset]; ok {
			identity.Companion = &RuntimeCompanion{
				Path: filepath.Join(receipt.InstallDir, publicbundle.WindowsCompanion), Asset: asset, SHA256: digest.SHA256,
				Version: r.info.Version, Revision: r.info.Revision, ManifestSHA256: r.digest,
			}
		}
	}
	return identity, nil
}

func verifiedRuntime(ctx context.Context, home string, target publicbundle.Target, anchor []byte) (RuntimeIdentity, bool, error) {
	receipt, found, err := runtimeRecord(home, target, anchor)
	if err != nil || !found || receipt.Runtime == nil {
		return RuntimeIdentity{}, false, err
	}
	identity, err := verifiedRuntimeIdentity(ctx, receipt, target, anchor)
	if err != nil {
		return RuntimeIdentity{}, true, err
	}
	return identity, true, nil
}
