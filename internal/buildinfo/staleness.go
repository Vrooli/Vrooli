package buildinfo

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

// IsStale returns true when the embedded fingerprint differs from current sources.
func IsStale() bool {
	status, err := CheckStaleness()
	if err != nil {
		return false
	}
	return status.Stale
}

// CheckStaleness compares the embedded build fingerprint to the current source
// fingerprint and returns the comparison result plus diagnostic metadata.
//
// A `<executable>.fp` sidecar, if present and at least as new as the
// executable, can short-circuit the embedded compare — this lets a freshly
// rebuilt binary be recognized as fresh by sibling processes whose embedded
// symbol still reflects the old (in-memory) build. The embedded fingerprint
// remains authoritative when no usable sidecar is present.
func CheckStaleness() (StaleCheck, error) {
	status := StaleCheck{
		EmbeddedFingerprint: strings.TrimSpace(Fingerprint),
	}

	report, err := CurrentFingerprintReport()
	if err != nil {
		return StaleCheck{}, err
	}
	status.Root = report.Root
	status.Targets = append([]string(nil), report.Targets...)
	status.CurrentFingerprint = report.Fingerprint

	if sidecarMatches(status.CurrentFingerprint) {
		status.Stale = false
		return status, nil
	}

	status.Stale = status.EmbeddedFingerprint == "" ||
		status.EmbeddedFingerprint == scenarioruntime.HealthStatusUnknown ||
		status.CurrentFingerprint != status.EmbeddedFingerprint
	return status, nil
}

// sidecarMatches returns true when a `<executable>.fp` sidecar exists, equals
// currentFingerprint, and was written no earlier than the executable's mtime
// (so a developer's manual `go build` doesn't get falsely treated as fresh).
func sidecarMatches(currentFingerprint string) bool {
	executable, err := executablePathFn()
	if err != nil || executable == "" {
		return false
	}
	return SidecarMatches(executable, currentFingerprint)
}

// SidecarMatches reports whether executable.fp contains the supplied source
// fingerprint and is not older than the executable. Taking the executable path
// explicitly lets build/transfer tooling validate an artifact before executing
// it, while CheckStaleness continues to use the current process executable.
func SidecarMatches(executable, currentFingerprint string) bool {
	sidecar := executable + ".fp"
	sidecarInfo, err := os.Stat(sidecar)
	if err != nil {
		return false
	}
	binInfo, err := os.Stat(executable)
	if err == nil && sidecarInfo.ModTime().Before(binInfo.ModTime()) {
		return false
	}
	contents, err := os.ReadFile(sidecar)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(contents)) == currentFingerprint
}

// SidecarMatchesReceipt verifies a sidecar against the same executable policy
// that produced the receipt. The on-disk format remains the legacy digest.
func SidecarMatchesReceipt(executable string, receipt ExecutableFingerprintReceipt) bool {
	if !receipt.MatchesExecutable(filepath.Base(executable)) {
		return false
	}
	return SidecarMatches(executable, receipt.Fingerprint())
}

// BuiltFrom reports whether this vrooli was built from exactly the files in
// root. It needs no Go, so a computer that was given both can ask.
func BuiltFrom(root string) (bool, error) {
	receipt, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		return false, err
	}
	return receipt.Fingerprint() == strings.TrimSpace(Fingerprint), nil
}

// BuiltFromFiles reports whether this vrooli was built from exactly the files
// one computer sent to another, as those files are in root. Work root holds
// besides them does not take part: a computer given a source tree keeps
// generated and local work of its own, and this program was not built from it.
// It names up to a few of the sent files root does not have, so a mismatch can
// be read rather than guessed at. It needs no Go, so the computer that received
// the files can ask.
func BuiltFromFiles(root string, files []string) (same bool, missing []string, err error) {
	report, err := ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireGoFiles: true,
		OnlyFiles:      files,
	}, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		return false, nil, err
	}
	if report.Fingerprint == strings.TrimSpace(Fingerprint) {
		return true, nil, nil
	}
	return false, missingSentSourceFiles(root, files), nil
}

// missingSentSourceFiles names up to a few files a source fingerprint reads that
// root does not have. A file the sender named that the fingerprint would not
// read is not reported: its absence cannot explain a mismatch.
func missingSentSourceFiles(root string, files []string) []string {
	const reported = 5
	var missing []string
	for _, file := range files {
		file = filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(file), "./"))
		if file == "" || !sourceWalkFile(root, file) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			missing = append(missing, file)
			if len(missing) == reported {
				break
			}
		}
	}
	return missing
}

// sourceWalkFile says whether the fingerprint's walk would read this relative
// file, so a report of what is missing names only files that matter.
func sourceWalkFile(root, rel string) bool {
	if !fingerprintSourceFile(rel) || shouldSkipDir(rel) {
		return false
	}
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		absolute := filepath.Join(root, filepath.FromSlash(dir))
		if unusedVendorDir(root, absolute) || protogen.IsDefaultStagingOrBackupPath(root, absolute) {
			return false
		}
	}
	return true
}

// WriteSidecarFingerprint writes <executable>.fp atomically via a temp file and
// replacement. Its mtime is clamped to at least the binary mtime so copied or
// reproducibly timestamped binaries remain fresh even under clock skew.
func WriteSidecarFingerprint(executable, fingerprint string) error {
	sidecar := executable + ".fp"
	tmp := fmt.Sprintf("%s.tmp.%d", sidecar, os.Getpid())
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, []byte(fingerprint+"\n"), tuning.PermFile); err != nil {
		return err
	}
	if err := renameFn(tmp, sidecar); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	mtime := nowFunc()
	if info, err := os.Stat(executable); err == nil && info.ModTime().After(mtime) {
		mtime = info.ModTime()
	}
	if err := os.Chtimes(sidecar, mtime, mtime); err != nil {
		return err
	}
	return nil
}

// WriteSidecarReceipt writes a compatible sidecar after checking that the
// receipt's executable policy matches the artifact name.
func WriteSidecarReceipt(executable string, receipt ExecutableFingerprintReceipt) error {
	if !receipt.MatchesExecutable(filepath.Base(executable)) {
		return fmt.Errorf("fingerprint receipt for %q cannot stamp executable %q", receipt.Executable(), filepath.Base(executable))
	}
	return WriteSidecarFingerprint(executable, receipt.Fingerprint())
}

func replaceManagedFile(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return config.WriteOwnedFileAtomic(destination, data, info.Mode().Perm())
}
