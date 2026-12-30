package accounttool

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
)

type diskState int

const (
	stateAbsent diskState = iota
	stateVerified
	stateOccupied
	stateChanged
)

type pendingRecord struct {
	Schema         int    `json:"schema"`
	Name           string `json:"name"`
	Layout         string `json:"layout"`
	Command        string `json:"command"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifest_sha256"`
	TargetSHA256   string `json:"target_sha256"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	LauncherSHA256 string `json:"launcher_sha256"`
	StageDir       string `json:"stage_dir"`
}

type ownedRecord struct {
	Schema         int    `json:"schema"`
	Name           string `json:"name"`
	Layout         string `json:"layout"`
	Command        string `json:"command"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifest_sha256"`
	TargetSHA256   string `json:"target_sha256"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	LauncherSHA256 string `json:"launcher_sha256"`
}

const stateSchema = 1

func accountStateRoot(home string) (string, error) {
	stateRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", err
	}
	return filepath.Join(stateRoot, "accounttool"), nil
}

func pendingPathFor(root, name string) string { return filepath.Join(root, "pending", name+".json") }
func ownedPathFor(root, name string) string   { return filepath.Join(root, "owned", name+".json") }
func stageRootFor(root string) string         { return filepath.Join(root, "stage") }

type pathObservation struct {
	exists bool
	unsafe bool
}

// observePath checks every component below home without following symlinks.
// unsafe reports an alias or an unexpected type at an existing component.
func observePath(home, path string, wantDir bool) (pathObservation, error) {
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return pathObservation{unsafe: true}, nil
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	current := home
	for idx, part := range parts {
		if part == "" || part == "." || part == ".." {
			return pathObservation{unsafe: true}, nil
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return pathObservation{}, nil
		}
		if err != nil {
			return pathObservation{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return pathObservation{exists: true, unsafe: true}, nil
		}
		last := idx == len(parts)-1
		if !last || wantDir {
			if !info.IsDir() {
				return pathObservation{exists: true, unsafe: true}, nil
			}
		} else if !info.Mode().IsRegular() {
			return pathObservation{exists: true, unsafe: true}, nil
		}
	}
	return pathObservation{exists: true}, nil
}

func readPrivateRecord(home, path string) ([]byte, bool, bool) {
	obs, err := observePath(home, path, false)
	if err != nil || obs.unsafe {
		return nil, false, true
	}
	if !obs.exists {
		return nil, true, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false, true
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return nil, false, true
	}
	return data, false, false
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("trailing record content")
	}
	return nil
}

func isHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validStageDirName(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return false
	}
	return len(name) < 200 && strings.HasPrefix(name, "stage-")
}

type recordStatus int

const (
	recordAbsent recordStatus = iota
	recordValid
	recordInvalid
)

func loadPending(home string, info manifestInfo) (pendingRecord, recordStatus) {
	root, err := accountStateRoot(home)
	if err != nil {
		return pendingRecord{}, recordInvalid
	}
	data, absent, unsafe := readPrivateRecord(home, pendingPathFor(root, info.name))
	if unsafe {
		return pendingRecord{}, recordInvalid
	}
	if absent {
		return pendingRecord{}, recordAbsent
	}
	var record pendingRecord
	if err := decodeStrict(data, &record); err != nil {
		return pendingRecord{}, recordInvalid
	}
	if !pendingMatches(record, info) {
		return pendingRecord{}, recordInvalid
	}
	return record, recordValid
}

func pendingMatches(record pendingRecord, info manifestInfo) bool {
	if record.Schema != stateSchema || record.Name != info.name || record.Layout != info.layout ||
		record.Command != info.command || record.Version != info.version ||
		record.ManifestSHA256 != info.manifestSHA256 || record.TargetSHA256 != info.targetSHA256 ||
		!isHexDigest(record.ArtifactSHA256) || !validStageDirName(record.StageDir) {
		return false
	}
	if info.layout == "dir" {
		if !isHexDigest(record.LauncherSHA256) || record.LauncherSHA256 != sha256Hex(info.launcherBytes) {
			return false
		}
	} else if record.LauncherSHA256 != "" || record.ArtifactSHA256 != info.sha256 {
		return false
	}
	return true
}

func loadOwned(home string, info manifestInfo) (ownedRecord, recordStatus) {
	root, err := accountStateRoot(home)
	if err != nil {
		return ownedRecord{}, recordInvalid
	}
	data, absent, unsafe := readPrivateRecord(home, ownedPathFor(root, info.name))
	if unsafe {
		return ownedRecord{}, recordInvalid
	}
	if absent {
		return ownedRecord{}, recordAbsent
	}
	var record ownedRecord
	if err := decodeStrict(data, &record); err != nil {
		return ownedRecord{}, recordInvalid
	}
	if !ownedMatches(record, info) {
		return ownedRecord{}, recordInvalid
	}
	return record, recordValid
}

func ownedMatches(record ownedRecord, info manifestInfo) bool {
	if record.Schema != stateSchema || record.Name != info.name || record.Layout != info.layout ||
		record.Command != info.command || record.Version != info.version ||
		record.ManifestSHA256 != info.manifestSHA256 || record.TargetSHA256 != info.targetSHA256 ||
		!isHexDigest(record.ArtifactSHA256) {
		return false
	}
	if info.layout == "dir" {
		if !isHexDigest(record.LauncherSHA256) || record.LauncherSHA256 != sha256Hex(info.launcherBytes) {
			return false
		}
	} else if record.LauncherSHA256 != "" || record.ArtifactSHA256 != info.sha256 {
		return false
	}
	return true
}

type artifactMatch int

const (
	artifactAbsent artifactMatch = iota
	artifactMatchOK
	artifactMismatch
)

type artifactObservation struct {
	target   artifactMatch
	launcher artifactMatch
}

// observeArtifacts compares the exact expected owned paths against an expected
// digest. It never follows a symlink and treats any alias or special file as a
// mismatch.
func (e *engine) observeArtifacts(ctx context.Context, home string, info manifestInfo, artifactSHA, launcherSHA string) (artifactObservation, error) {
	if err := ctx.Err(); err != nil {
		return artifactObservation{}, err
	}
	var result artifactObservation
	if info.layout == "dir" {
		targetObs, err := observePath(home, info.installPath, true)
		if err != nil {
			return result, err
		}
		switch {
		case targetObs.unsafe:
			result.target = artifactMismatch
		case !targetObs.exists:
			result.target = artifactAbsent
		default:
			if err := verifyOwnedTree(ctx, info.installPath, info.binPath, artifactSHA); err != nil {
				result.target = artifactMismatch
			} else {
				result.target = artifactMatchOK
			}
		}
		launcherObs, err := observePath(home, info.launcherPath, false)
		if err != nil {
			return result, err
		}
		switch {
		case launcherObs.unsafe:
			result.launcher = artifactMismatch
		case !launcherObs.exists:
			result.launcher = artifactAbsent
		default:
			actual, err := os.ReadFile(info.launcherPath)
			if err != nil || !bytes.Equal(actual, info.launcherBytes) || sha256Hex(actual) != launcherSHA {
				result.launcher = artifactMismatch
			} else {
				result.launcher = artifactMatchOK
			}
		}
		return result, nil
	}
	fileObs, err := observePath(home, info.installPath, false)
	if err != nil {
		return result, err
	}
	switch {
	case fileObs.unsafe:
		result.target = artifactMismatch
	case !fileObs.exists:
		result.target = artifactAbsent
	default:
		fileInfo, statErr := os.Lstat(info.installPath)
		actual, err := binaryfetch.FileDigestContext(ctx, info.installPath)
		if err != nil || statErr != nil || !fileInfo.Mode().IsRegular() || fileInfo.Size() != int64(info.downloadBytes) || actual != artifactSHA {
			result.target = artifactMismatch
		} else {
			result.target = artifactMatchOK
		}
	}
	return result, nil
}

func (e *engine) classify(ctx context.Context, home string, info manifestInfo) (diskState, string) {
	pending, pstatus := loadPending(home, info)
	owned, ostatus := loadOwned(home, info)

	if pstatus == recordInvalid || ostatus == recordInvalid {
		return stateChanged, reasonChanged
	}
	if pstatus == recordValid {
		obs, err := e.observeArtifacts(ctx, home, info, pending.ArtifactSHA256, pending.LauncherSHA256)
		if err != nil {
			if ctx.Err() != nil {
				return stateChanged, reasonChanged
			}
			return stateOccupied, reasonOccupied
		}
		if obs.target == artifactMismatch || (info.layout == "dir" && obs.launcher == artifactMismatch) {
			return stateOccupied, reasonOccupied
		}
		bothMatch := obs.target == artifactMatchOK && (info.layout != "dir" || obs.launcher == artifactMatchOK)
		if bothMatch {
			if ostatus == recordAbsent {
				return stateVerified, ""
			}
			if ostatus == recordValid {
				if owned.ArtifactSHA256 == pending.ArtifactSHA256 && owned.LauncherSHA256 == pending.LauncherSHA256 {
					return stateVerified, ""
				}
				return stateChanged, reasonChanged
			}
		}
		// Any remaining combination is a partial artifact set proven to be
		// ours by the pending record. Recovery rolls it back before install.
		return stateAbsent, ""
	}

	if ostatus == recordValid {
		obs, err := e.observeArtifacts(ctx, home, info, owned.ArtifactSHA256, owned.LauncherSHA256)
		if err != nil {
			if ctx.Err() != nil {
				return stateChanged, reasonChanged
			}
			return stateChanged, reasonChanged
		}
		if obs.target == artifactMatchOK && (info.layout != "dir" || obs.launcher == artifactMatchOK) {
			return stateVerified, ""
		}
		return stateChanged, reasonChanged
	}

	// No record owns anything here. Existing unrelated files, aliases or
	// unexpected types are preserved as occupied.
	if info.layout == "dir" {
		targetObs, err := observePath(home, info.installPath, true)
		if err != nil || targetObs.exists || targetObs.unsafe {
			return stateOccupied, reasonOccupied
		}
		launcherObs, err := observePath(home, info.launcherPath, false)
		if err != nil || launcherObs.exists || launcherObs.unsafe {
			return stateOccupied, reasonOccupied
		}
		return stateAbsent, ""
	}
	fileObs, err := observePath(home, info.installPath, false)
	if err != nil || fileObs.exists || fileObs.unsafe {
		return stateOccupied, reasonOccupied
	}
	return stateAbsent, ""
}

func ensurePrivateState(home string) (string, error) {
	root, err := accountStateRoot(home)
	if err != nil {
		return "", err
	}
	if _, err := config.EnsureOwnedDirMode(root, 0o700); err != nil {
		return "", err
	}
	for _, dir := range []string{root, filepath.Join(root, "pending"), filepath.Join(root, "owned"), stageRootFor(root)} {
		if _, err := config.EnsureOwnedDirMode(dir, 0o700); err != nil {
			return "", err
		}
		obs, err := observePath(home, dir, true)
		if err != nil || obs.unsafe || !obs.exists {
			return "", errors.New("accounttool: private state path is unsafe")
		}
		if runtime.GOOS != "windows" {
			info, err := os.Lstat(dir)
			if err != nil || info.Mode().Perm()&0o077 != 0 {
				return "", errors.New("accounttool: private state path is not private")
			}
		}
	}
	return root, nil
}

func writePrivateDurable(path string, data []byte) error {
	return config.WriteOwnedFileDurable(path, data, 0o600)
}

func encodeRecord(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writePending(home string, info manifestInfo, record pendingRecord) error {
	data, err := encodeRecord(record)
	if err != nil {
		return err
	}
	root, err := accountStateRoot(home)
	if err != nil {
		return err
	}
	return writePrivateDurable(pendingPathFor(root, info.name), data)
}

func writeOwned(home string, info manifestInfo, record ownedRecord) error {
	data, err := encodeRecord(record)
	if err != nil {
		return err
	}
	root, err := accountStateRoot(home)
	if err != nil {
		return err
	}
	return writePrivateDurable(ownedPathFor(root, info.name), data)
}

func removeIfExists(path string) error {
	err := os.Remove(path)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	return err
}

func cleanupStage(home, stageDir string) error {
	if !validStageDirName(stageDir) {
		return errors.New("accounttool: invalid staging directory")
	}
	root, err := accountStateRoot(home)
	if err != nil {
		return err
	}
	path := filepath.Join(stageRootFor(root), stageDir)
	obs, err := observePath(home, path, true)
	if err != nil {
		return err
	}
	if !obs.exists {
		return nil
	}
	if obs.unsafe {
		return errors.New("accounttool: staging path is unsafe")
	}
	return removeTreeNoFollow(path)
}

func cliinstallEntries(info manifestInfo) []cliinstall.InstallEntry {
	if info.layout == "dir" {
		return []cliinstall.InstallEntry{
			{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: info.optDir, Prefix: info.optDir},
			{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: info.launcherPath, Prefix: info.binDir},
		}
	}
	return []cliinstall.InstallEntry{
		{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: info.installPath, Prefix: info.binDir},
	}
}

func (e *engine) recordOwnership(home string, info manifestInfo) error {
	if e.record == nil {
		e.record = cliinstall.RecordToolArtifacts
	}
	return e.record(home, cliinstallEntries(info)...)
}

func ownedFromPending(pending pendingRecord) ownedRecord {
	return ownedRecord{
		Schema: stateSchema, Name: pending.Name, Layout: pending.Layout, Command: pending.Command,
		Version: pending.Version, ManifestSHA256: pending.ManifestSHA256, TargetSHA256: pending.TargetSHA256,
		ArtifactSHA256: pending.ArtifactSHA256, LauncherSHA256: pending.LauncherSHA256,
	}
}

// removeOwnedArtifact removes only an exact artifact proven by a pending
// record. It refuses a symlink, alias or modified bytes.
func (e *engine) removeOwnedArtifact(ctx context.Context, home string, info manifestInfo, artifactSHA, launcherSHA string) error {
	obs, err := e.observeArtifacts(ctx, home, info, artifactSHA, launcherSHA)
	if err != nil {
		return err
	}
	if obs.target == artifactMatchOK {
		pathObs, err := observePath(home, info.installPath, info.layout == "dir")
		if err != nil || pathObs.unsafe || !pathObs.exists {
			return errors.New("accounttool: owned artifact path changed")
		}
		if info.layout == "dir" {
			if err := removeTreeNoFollow(info.installPath); err != nil {
				return err
			}
		} else if err := os.Remove(info.installPath); err != nil {
			return err
		}
		_ = config.SyncOwnedDirectoryChain(filepath.Dir(info.installPath))
	}
	if info.layout == "dir" && obs.launcher == artifactMatchOK {
		pathObs, err := observePath(home, info.launcherPath, false)
		if err != nil || pathObs.unsafe || !pathObs.exists {
			return errors.New("accounttool: owned launcher path changed")
		}
		if err := os.Remove(info.launcherPath); err != nil {
			return err
		}
		_ = config.SyncOwnedDirectoryChain(filepath.Dir(info.launcherPath))
	}
	return nil
}

// recover handles only this package's own pending record. It never deletes or
// adopts a file it cannot prove it created and still holds byte-for-byte.
func (e *engine) recover(ctx context.Context, home, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, ok := e.resolve(name)
	if !ok {
		return nil
	}
	info, err := e.withPaths(info, home)
	if err != nil {
		// An unsupported path setup cannot have a valid pending transaction;
		// its plan is reported as blocked with the tool identity preserved.
		return nil
	}
	pending, status := loadPending(home, info)
	if status != recordValid {
		return nil
	}
	obs, err := e.observeArtifacts(ctx, home, info, pending.ArtifactSHA256, pending.LauncherSHA256)
	if err != nil {
		return err
	}
	hasMismatch := obs.target == artifactMismatch || (info.layout == "dir" && obs.launcher == artifactMismatch)
	if hasMismatch {
		// Preserve foreign/tampered content and the pending record as evidence.
		return nil
	}
	bothMatch := obs.target == artifactMatchOK && (info.layout != "dir" || obs.launcher == artifactMatchOK)
	if bothMatch {
		if err := e.recordOwnership(home, info); err != nil {
			return err
		}
		if err := writeOwned(home, info, ownedFromPending(pending)); err != nil {
			return err
		}
		if err := cleanupStage(home, pending.StageDir); err != nil {
			return err
		}
		root, err := accountStateRoot(home)
		if err != nil {
			return err
		}
		if err := removeIfExists(pendingPathFor(root, info.name)); err != nil {
			return err
		}
		return nil
	}
	// No mismatched artifact exists. Anything present is a partial owned
	// artifact from our own interrupted commit, so roll it back and clear the
	// journal before a fresh install.
	if err := e.removeOwnedArtifact(ctx, home, info, pending.ArtifactSHA256, pending.LauncherSHA256); err != nil {
		return err
	}
	if err := cleanupStage(home, pending.StageDir); err != nil {
		return err
	}
	root, err := accountStateRoot(home)
	if err != nil {
		return err
	}
	return removeIfExists(pendingPathFor(root, info.name))
}
