package buildinfo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// NewExecutableBuildReceipt binds the compatible source digest and the
// independently resolved compiler context into one versioned artifact record.
func NewExecutableBuildReceipt(source ExecutableFingerprintReceipt, context GoBuildContext) (ExecutableBuildReceipt, error) {
	if !source.Valid() {
		return ExecutableBuildReceipt{}, errors.New("valid source fingerprint receipt is required")
	}
	if source.Executable() == "vrooli" && !isSHA256(context.RuntimeHomeSnapshotDigest) {
		return ExecutableBuildReceipt{}, errors.New("root CLI build receipt requires runtime-home snapshot authority")
	}
	contextFingerprint, err := context.Fingerprint()
	if err != nil {
		return ExecutableBuildReceipt{}, err
	}
	return ExecutableBuildReceipt{
		Version:            BuildReceiptVersion,
		Executable:         source.Executable(),
		SourceFingerprint:  source.Fingerprint(),
		Context:            cloneGoBuildContext(context),
		ContextFingerprint: contextFingerprint,
	}, nil
}

func (r ExecutableBuildReceipt) Fingerprint() string { return r.SourceFingerprint }

func receiptExecutableName(name string) string {
	return strings.TrimSuffix(filepath.Base(strings.TrimSpace(name)), ".exe")
}

func (r ExecutableBuildReceipt) MatchesExecutable(name string) bool {
	name = receiptExecutableName(name)
	if r.Version != BuildReceiptVersion || r.Executable != name || !isSHA256(r.SourceFingerprint) ||
		r.Context.CompilerInputFileCount <= 0 || (name == "vrooli" && !isSHA256(r.Context.RuntimeHomeSnapshotDigest)) {
		return false
	}
	fingerprint, err := r.Context.Fingerprint()
	return err == nil && fingerprint == r.ContextFingerprint
}

func cloneGoBuildContext(c GoBuildContext) GoBuildContext {
	c.CompilerInputTargets = slices.Clone(c.CompilerInputTargets)
	return c
}

// VersionedBuildReceiptPath names the current companion while preserving the
// legacy `<executable>.fp` sidecar used by existing readers.
func VersionedBuildReceiptPath(executable string) string { return executable + ".build.json" }

// WriteExecutableBuildReceipt writes both the legacy source digest and the
// versioned context receipt. A missing or older companion is treated as a one-time
// migration miss by context-aware readers; old source-only readers keep working.
func WriteExecutableBuildReceipt(executable string, receipt ExecutableBuildReceipt) error {
	if !receipt.MatchesExecutable(receipt.Executable) {
		return fmt.Errorf("invalid build receipt for executable %q", receipt.Executable)
	}
	if err := WriteSidecarFingerprint(executable, receipt.SourceFingerprint); err != nil {
		return err
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	path := VersionedBuildReceiptPath(executable)
	return writeVersionedBuildReceipt(path, executable, encoded)
}

func writeVersionedBuildReceipt(path, executable string, encoded []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".build-receipt-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(append(encoded, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := renameFn(tmpName, path); err != nil {
		return err
	}
	mtime := nowFunc()
	if info, err := os.Stat(executable); err == nil && info.ModTime().After(mtime) {
		mtime = info.ModTime()
	}
	return os.Chtimes(path, mtime, mtime)
}

// ReadExecutableBuildReceipt reads and validates a current receipt. A legacy binary
// with only `.fp` returns os.ErrNotExist so callers can apply explicit migration
// policy rather than silently treating v1 as context-aware.
func ReadExecutableBuildReceipt(executable string) (ExecutableBuildReceipt, error) {
	path := VersionedBuildReceiptPath(executable)
	data, err := os.ReadFile(path)
	if err != nil {
		return ExecutableBuildReceipt{}, err
	}
	var receipt ExecutableBuildReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return ExecutableBuildReceipt{}, fmt.Errorf("decode build receipt: %w", err)
	}
	if !receipt.MatchesExecutable(receipt.Executable) {
		return ExecutableBuildReceipt{}, errors.New("versioned build receipt is invalid")
	}
	return receipt, nil
}

// SidecarMatchesExecutableBuildReceipt verifies the versioned context
// companion. The legacy source sidecar is retained for compatibility readers,
// but current freshness decisions use the exact context receipt.
func SidecarMatchesExecutableBuildReceipt(executable string, expected ExecutableBuildReceipt) bool {
	if !expected.MatchesExecutable(expected.Executable) {
		return false
	}
	return SidecarMatchesExecutableBuildContext(executable, expected.Executable, expected.Context)
}

// SidecarMatchesExecutableBuildContext checks the versioned receipt and its
// publication time relative to the executable. The context receipt is the
// freshness authority; `.fp` remains a compatibility artifact for older
// readers and bundle recovery, but is not required to match for current
// context-aware freshness checks.
func SidecarMatchesExecutableBuildContext(executable, executableName string, expected GoBuildContext) bool {
	expectedFingerprint, err := expected.Fingerprint()
	if err != nil {
		return false
	}
	actual, err := ReadPublishedBuildReceipt(executable, executableName)
	return err == nil && actual.ContextFingerprint == expectedFingerprint
}

// ReadPublishedBuildReceipt validates the executable name, receipt contents
// and publication order in one read. Callers launching the image must hold
// the publication lock through process creation.
func ReadPublishedBuildReceipt(executable, executableName string) (ExecutableBuildReceipt, error) {
	info, err := os.Stat(executable)
	if err != nil {
		return ExecutableBuildReceipt{}, err
	}
	receiptInfo, err := os.Stat(VersionedBuildReceiptPath(executable))
	if err != nil {
		return ExecutableBuildReceipt{}, err
	}
	if receiptInfo.ModTime().Before(info.ModTime()) {
		return ExecutableBuildReceipt{}, errors.New("build receipt predates executable")
	}
	actual, err := ReadExecutableBuildReceipt(executable)
	if err != nil {
		return ExecutableBuildReceipt{}, err
	}
	if actual.Executable != receiptExecutableName(executableName) {
		return ExecutableBuildReceipt{}, fmt.Errorf("unexpected executable in build receipt: %q", actual.Executable)
	}
	return actual, nil
}
