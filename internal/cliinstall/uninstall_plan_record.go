package cliinstall

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

//nolint:gocyclo // record normalization handles field cleanup and mutually exclusive ownership forms.
func normalizeRecord(record InstallRecord) InstallRecord {
	if record.Entries == nil {
		record.Entries = []InstallEntry{}
	}
	if record.RuntimeProviders == nil {
		record.RuntimeProviders = []RuntimeProviderProvenance{}
	}
	seen := make(map[string]struct{}, len(record.Entries))
	entries := make([]InstallEntry, 0, len(record.Entries))
	for _, entry := range record.Entries {
		entry.Path = filepath.Clean(strings.TrimSpace(entry.Path))
		entry.Prefix = filepath.Clean(strings.TrimSpace(entry.Prefix))
		key := string(entry.Scope) + "\x00" + string(entry.Kind) + "\x00" + entry.Path
		if emptyCleanPath(entry.Path) {
			continue
		}
		if entry.Kind != EntryPackage && !isContainerEntry(entry.Kind) && emptyCleanPath(entry.Prefix) {
			continue
		}
		if entry.Kind == EntryPackage && entry.Provenance.ObservedBefore == "" {
			entry.Provenance.ObservedBefore = ObservedUnknown
		}
		if isContainerEntry(entry.Kind) && entry.Provenance.ObservedBefore == "" {
			entry.Provenance.ObservedBefore = ObservedUnknown
			entry.Provenance.Attributable = false
		}
		if entry.Kind == EntryPackage && entry.Provenance.PackageName == "" {
			entry.Provenance.PackageName = entry.Path
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		entries = append(entries, entry)
	}
	sortEntries(entries)
	record.Entries = entries
	return record
}

func validateRecord(record InstallRecord, home string) error {
	if record.Version != installRecordVersion {
		return fmt.Errorf("install record: unsupported version %d", record.Version)
	}
	for _, entry := range record.Entries {
		if err := validateRecordEntry(entry, home); err != nil {
			return err
		}
	}
	return validateRuntimeProviders(record.RuntimeProviders)
}

func validateRecordEntry(entry InstallEntry, home string) error {
	if !validScope(entry.Scope) {
		return fmt.Errorf("install record: invalid scope %q", entry.Scope)
	}
	if !validEntryKind(entry.Kind) {
		return fmt.Errorf("install record: invalid kind %q", entry.Kind)
	}
	if entry.Kind == EntryPackage {
		return validatePackageProvenance(entry)
	}
	if isContainerEntry(entry.Kind) {
		return validateContainerProvenance(entry)
	}
	return validateEntry(entry, home)
}

func validEntryKind(kind InstallEntryKind) bool {
	return kind == EntryFile || kind == EntryDirectory || kind == EntryBinary || kind == EntryService || kind == EntryPackage || isContainerEntry(kind)
}

func validatePackageProvenance(entry InstallEntry) error {
	if strings.TrimSpace(entry.Provenance.PackageName) == "" {
		return fmt.Errorf("install record: package entry %q has no package name", entry.Path)
	}
	if err := validateObservedBefore(entry.Provenance.ObservedBefore, ""); err != nil {
		return err
	}
	return validateInstallAction(entry.Provenance.Action, "")
}

func validateContainerProvenance(entry InstallEntry) error {
	if strings.TrimSpace(entry.Path) == "" {
		return fmt.Errorf("install record: container artifact name is required")
	}
	if err := validateObservedBefore(entry.Provenance.ObservedBefore, ""); err != nil {
		return err
	}
	return validateInstallAction(entry.Provenance.Action, "")
}

func validateObservedBefore(state ObservedBefore, subject string) error {
	if state != ObservedPresent && state != ObservedAbsent && state != ObservedUnknown {
		if subject == "" {
			return fmt.Errorf("install record: invalid observed-before state %q", state)
		}
		return fmt.Errorf("install record: invalid %s observed-before state %q", subject, state)
	}
	return nil
}

func validateInstallAction(action InstallAction, subject string) error {
	if action != "" && action != ActionInstalled && action != ActionAdopted && action != ActionUpgraded && action != ActionNoOp {
		if subject == "" {
			return fmt.Errorf("install record: invalid action %q", action)
		}
		return fmt.Errorf("install record: invalid %s action %q", subject, action)
	}
	return nil
}

func validateRuntimeProviders(providers []RuntimeProviderProvenance) error {
	for _, provider := range providers {
		if strings.TrimSpace(provider.Capability) == "" || strings.TrimSpace(provider.Provider) == "" || strings.TrimSpace(provider.Endpoint) == "" {
			return fmt.Errorf("install record: runtime provider requires capability, provider, and endpoint")
		}
		if provider.ObservedBefore != ObservedPresent && provider.ObservedBefore != ObservedAbsent && provider.ObservedBefore != ObservedUnknown {
			return fmt.Errorf("install record: invalid runtime observed-before state %q", provider.ObservedBefore)
		}
		if provider.Action != ActionInstalled && provider.Action != ActionAdopted && provider.Action != ActionUpgraded && provider.Action != ActionNoOp {
			return fmt.Errorf("install record: invalid runtime action %q", provider.Action)
		}
	}
	return nil
}

func emptyInstallRecord(home string) InstallRecord {
	home = filepath.Clean(home)
	return InstallRecord{Version: installRecordVersion, Prefix: filepath.Join(home, repocontractmeta.ProjectConfigDir), Entries: []InstallEntry{}, RuntimeProviders: []RuntimeProviderProvenance{}}
}

func validateEntry(entry InstallEntry, home string) error {
	if entry.Kind == EntryPackage {
		if strings.TrimSpace(entry.Path) == "" || strings.TrimSpace(entry.Provenance.PackageName) == "" {
			return &SafetyError{Code: "package_identity_missing", Path: entry.Path, Detail: "package entries require a package name"}
		}
		return nil
	}
	if isContainerEntry(entry.Kind) {
		if strings.TrimSpace(entry.Path) == "" {
			return &SafetyError{Code: "container_identity_missing", Detail: "container artifact entries require an artifact name"}
		}
		return nil
	}
	path, prefix := filepath.Clean(entry.Path), filepath.Clean(entry.Prefix)
	if !filepath.IsAbs(path) || !filepath.IsAbs(prefix) {
		return &SafetyError{Code: "path_outside_prefix", Path: path, Detail: "recorded paths and prefixes must be absolute"}
	}
	home = filepath.Clean(home)
	if path == home || path == string(filepath.Separator) {
		return &SafetyError{Code: "path_forbidden", Path: path, Detail: "$HOME and filesystem root are never removable"}
	}
	rel, err := filepath.Rel(prefix, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return &SafetyError{Code: "path_outside_prefix", Path: path, Detail: fmt.Sprintf("not beneath recorded prefix %s", prefix)}
	}
	if err := validateResolvedPath(path, prefix); err != nil {
		return err
	}
	return nil
}

func validateResolvedPath(path, prefix string) error {
	resolvedPrefix, prefixErr := filepath.EvalSymlinks(prefix)
	if prefixErr != nil && !errors.Is(prefixErr, os.ErrNotExist) {
		return &SafetyError{Code: "path_unreadable", Path: prefix, Detail: prefixErr.Error()}
	}
	probe := path
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			comparisonPrefix := prefix
			if prefixErr == nil {
				comparisonPrefix = resolvedPrefix
			}
			rel, relErr := filepath.Rel(comparisonPrefix, resolved)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return &SafetyError{Code: "symlink_outside_prefix", Path: path, Detail: fmt.Sprintf("resolves to %s", resolved)}
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return &SafetyError{Code: "path_unreadable", Path: probe, Detail: err.Error()}
		}
		if filepath.Clean(probe) == filepath.Clean(prefix) || filepath.Dir(probe) == probe {
			return nil
		}
		probe = filepath.Dir(probe)
	}
}

// ReviewVersion names the exact frozen plan, ownership record, observed disk
// state and reviewed options. Applied progress and attempt history are left
// out so a partial failure can be retried with the same review and approval.
func ReviewVersion(plan UninstallPlan) string {
	review := plan
	review.Applied = nil
	review.Attempts = nil
	data, _ := json.Marshal(review)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

func frozenRemoveHasPath(plan UninstallPlan, path string) bool {
	for _, entry := range plan.Remove {
		if filepath.Clean(entry.Path) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

func hasUnfinishedAttempt(plan UninstallPlan) bool {
	return len(plan.Attempts) > 0 && plan.Attempts[len(plan.Attempts)-1].FinishedAt == ""
}

func allRemovalEntriesApplied(plan UninstallPlan) bool {
	for _, entry := range plan.Remove {
		if !receiptEntryApplied(plan.Applied, entry) {
			return false
		}
	}
	return true
}

func receiptEntryAppliedPath(applied []RemovalReceiptEntry, path string) bool {
	for _, entry := range applied {
		if filepath.Clean(entry.Path) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

// disjointFingerprintPrefix versions the fingerprint encoding for an ancestor
// snapshot that excludes exact separately snapshotted descendant subtrees. The
// prefix applies only to affected ancestors; every other snapshot keeps the
// historical aggregate encoding.
const disjointFingerprintPrefix = "disjoint-v1:"

func snapshotPath(path string) (string, bool, error) {
	return snapshotPathWithExclusions(path, nil, false)
}

// snapshotDisjointPath hashes path with exact excluded descendant subtrees
// omitted. Directory sizes are intentionally omitted because they are an
// unstable filesystem detail and the disjoint digest must survive approved
// child removals without accepting any other tree change.
func snapshotDisjointPath(path string, excluded []string) (string, bool, error) {
	skip := make(map[string]struct{}, len(excluded))
	for _, value := range excluded {
		skip[filepath.Clean(value)] = struct{}{}
	}
	return snapshotPathWithExclusions(path, skip, true)
}

func snapshotPathWithExclusions(path string, excluded map[string]struct{}, omitDirSize bool) (string, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("snapshot %s: %w", path, err)
	}
	hash := sha256.New()
	writeInfo := func(relative string, fileInfo os.FileInfo) error {
		_, _ = io.WriteString(hash, relative+"\x00"+fileInfo.Mode().String()+"\x00")
		if fileInfo.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(filepath.Join(path, relative))
			if err != nil {
				return err
			}
			_, _ = io.WriteString(hash, target)
			return nil
		}
		if omitDirSize && fileInfo.IsDir() {
			return nil
		}
		_, _ = io.WriteString(hash, fmt.Sprintf("%d\x00", fileInfo.Size()))
		if fileInfo.Mode().IsRegular() {
			file, err := os.Open(filepath.Join(path, relative))
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(hash, file)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
		return nil
	}
	if !info.IsDir() {
		if err := writeInfo(".", info); err != nil {
			return "", false, fmt.Errorf("snapshot %s: %w", path, err)
		}
	} else {
		if err := filepath.Walk(path, func(current string, fileInfo os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if _, skipEntry := excluded[filepath.Clean(current)]; skipEntry {
				if fileInfo.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			relative, err := filepath.Rel(path, current)
			if err != nil {
				return err
			}
			return writeInfo(relative, fileInfo)
		}); err != nil {
			return "", false, fmt.Errorf("snapshot %s: %w", path, err)
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), true, nil
}

func digestRecord(record InstallRecord) string {
	data, _ := json.Marshal(normalizeRecord(record))
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func newPlanID() (string, error) {
	raw := make([]byte, uninstallPlanParameterA)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate uninstall plan id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// emptyCleanPath reports a cleaned path that names nothing.
func emptyCleanPath(path string) bool {
	return path == "." || path == ""
}
