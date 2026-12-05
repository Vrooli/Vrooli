package securestore

import (
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
)

// RepairKeyringFile rewrites the Vrooli-owned entries that stop GNOME Keyring
// from loading a keyring file, and reports the rest.
//
// The rewritten form is exactly what a current Vrooli writes — the encoding
// from values.go — so the file ends up in the state it would have been in had
// the guard existed, rather than in a third state that only a repair produces.
func RepairKeyringFile(path string) (KeyringReport, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return KeyringReport{Path: path}, fmt.Errorf("read keyring file: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return KeyringReport{Path: path}, fmt.Errorf("stat keyring file: %w", err)
	}

	report := KeyringReport{Path: path, Format: keyringFormat(contents)}
	addStaleDaemonReport(&report, info)
	if report.Format != keyringFormatPlaintext {
		return report, nil
	}
	report.Assessed = true
	report.Loadable = true

	fields, lines, err := parseKeyringFile(string(contents))
	if err != nil {
		return KeyringReport{Path: path, Format: report.Format}, err
	}
	attributes := keyringAttributes(fields)
	labels := keyringLabels(fields)

	replacements := map[int]keyringReplacement{}
	for _, field := range fields {
		if !field.multiline() {
			continue
		}
		report.Loadable = false
		defect := describeKeyringDefect(field, attributes, labels)
		report.Defects = append(report.Defects, defect)
		if !defect.Repairable {
			continue
		}
		replacements[field.start] = keyringReplacement{
			line: field.name + "=" + encodeValue(field.value),
			end:  field.end,
		}
	}
	if len(replacements) == 0 {
		return report, nil
	}

	repaired := renderKeyringFile(lines, replacements)

	// Verify before writing, not after. A repair that has to be undone by hand
	// on a file the daemon already refuses to load is worse than no repair.
	verifyFields, _, err := parseKeyringFile(repaired)
	if err != nil {
		return report, fmt.Errorf("repaired keyring did not re-parse; nothing was written: %w", err)
	}
	for _, field := range verifyFields {
		if field.multiline() {
			return report, fmt.Errorf("repaired keyring still holds a multi-line value in [%s]; nothing was written", field.section)
		}
	}
	if err := verifyKeyringValuesPreserved(fields, verifyFields); err != nil {
		return report, fmt.Errorf("%w; nothing was written", err)
	}

	backup, err := backupKeyringFile(path, contents, info.Mode().Perm())
	if err != nil {
		return report, err
	}
	report.BackupPath = backup

	if err := writeFileAtomic(path, []byte(repaired), info.Mode().Perm()); err != nil {
		return report, fmt.Errorf("write repaired keyring: %w", err)
	}
	report.Repaired = len(replacements)
	report.Loadable = true
	for index := range report.Defects {
		if report.Defects[index].Repairable {
			report.Defects[index].Reason = "repaired"
		}
	}
	return report, nil
}

// verifyKeyringValuesPreserved proves the repair changed encoding and nothing
// else: same fields, same order, and every value either untouched or the exact
// encoding of what it was.
func verifyKeyringValuesPreserved(before, after []keyringField) error {
	if len(before) != len(after) {
		return fmt.Errorf("repair changed the number of fields from %d to %d", len(before), len(after))
	}
	for index := range before {
		original, repaired := before[index], after[index]
		if original.section != repaired.section || original.name != repaired.name {
			return fmt.Errorf("repair reordered fields at position %d", index)
		}
		if original.value == repaired.value {
			continue
		}
		decoded, err := decodeValue(repaired.value)
		if err != nil {
			return fmt.Errorf("repaired value in [%s] does not decode: %w", original.section, err)
		}
		if decoded != original.value {
			return fmt.Errorf("repaired value in [%s] does not decode back to the original", original.section)
		}
	}
	return nil
}

// backupKeyringFile keeps the pre-repair bytes next to the original. It never
// overwrites an existing backup: on a host being repaired twice, the first copy
// is the one taken before anything touched the file.
func backupKeyringFile(path string, contents []byte, mode os.FileMode) (string, error) {
	return writeKeyringBackup(path+".corrupt-backup", contents, mode)
}

// BackupKeyringFileAs copies a keyring file to `<path><suffix>` with the same
// permissions, never overwriting an earlier backup. It is the one backup writer
// for every caller that must preserve a keyring before changing it, so
// listKeyringBackups can recognise every backup by construction rather than by
// guessing at suffixes.
func BackupKeyringFileAs(path, suffix string) (string, error) {
	if !strings.Contains(suffix, "backup") {
		return "", fmt.Errorf("keyring backup suffix %q must contain \"backup\" so it is listed as one", suffix)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read keyring: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat keyring: %w", err)
	}
	return writeKeyringBackup(path+suffix, contents, info.Mode().Perm())
}

func writeKeyringBackup(backup string, contents []byte, mode os.FileMode) (string, error) {
	for suffix := 0; ; suffix++ {
		candidate := backup
		if suffix > 0 {
			candidate = fmt.Sprintf("%s.%d", backup, suffix)
		}
		file, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("create keyring backup: %w", err)
		}
		defer func() { _ = file.Close() }()
		if _, err := file.Write(contents); err != nil {
			return "", fmt.Errorf("write keyring backup: %w", err)
		}
		return candidate, file.Sync()
	}
}

// writeFileAtomic replaces a file through a temporary in the same directory, so
// a crash mid-write leaves the original rather than a truncated keyring.
func writeFileAtomic(path string, contents []byte, mode os.FileMode) error {
	if err := config.WriteOwnedFileAtomic(path, contents, mode); err != nil {
		return fmt.Errorf("write keyring file: %w", err)
	}
	return nil
}
