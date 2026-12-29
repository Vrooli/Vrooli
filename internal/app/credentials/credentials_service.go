package credentials

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/tuning"
)

type credentialRecoveryRestoreReport struct {
	Restored int      `json:"restored"`
	Kept     []string `json:"kept"`
}

//nolint:gocyclo // recovery export branches by provider, encryption, and artifact verification state.
func (app *Service) ExportRecovery(ctx context.Context, root string, out, errOut io.Writer, opts RecoveryExportOptions, input io.Reader) error {
	entries := opts.Entries
	output := strings.TrimSpace(opts.Output)
	all := opts.All
	format := strings.TrimSpace(opts.Format)
	if output == "" {
		return fmt.Errorf("recovery export requires --output")
	}
	if all && len(entries) > 0 {
		return fmt.Errorf("recovery export accepts either --all or --entry, not both")
	}
	if !all && len(entries) == 0 {
		return fmt.Errorf("recovery export requires at least one --entry or --all")
	}
	format, formatOK := normalizeOutputFormat(format)
	if !formatOK {
		return fmt.Errorf("credentials recovery export format must be text or json")
	}
	selected := make([]credentialauthority.RecoveryEntry, 0, len(entries))
	skipped := []string{}
	if all {
		declared, unlisted, err := collectCredentialInventory(root)
		if err != nil {
			return err
		}
		// The inventory lists one row per declaration, and several resources
		// deliberately share a credential — three declare vrooli/openrouter:api-key.
		// Deduplicating by store key keeps the bundle, its counts, and the
		// skipped list describing credentials rather than declarations; without
		// it a bundle of eight secrets reports ten and names one of them three
		// times, which reads like a defect an operator then has to rule out.
		seen := map[string]bool{}
		for _, entry := range declared {
			identity := strings.TrimSpace(entry.LogicalID)
			label := identity + ":" + entry.Field
			if seen[label] {
				continue
			}
			seen[label] = true
			if !entry.Configured {
				skipped = append(skipped, label)
				continue
			}
			parsed, err := credentialauthority.ParseIdentity(identity)
			if err != nil {
				return err
			}
			selected = append(selected, credentialauthority.RecoveryEntry{Identity: parsed, Field: entry.Field})
		}
		selected = append(selected, unlisted...)
		if len(selected) == 0 {
			return fmt.Errorf("recovery export --all found no configured credentials; skipped %s", strings.Join(skipped, ", "))
		}
	}
	for _, raw := range entries {
		identityRaw, field, ok := strings.Cut(strings.TrimSpace(raw), ":")
		if !ok || strings.TrimSpace(field) == "" {
			return fmt.Errorf("recovery entry must use identity:field form")
		}
		identity, err := credentialauthority.ParseIdentity(identityRaw)
		if err != nil {
			return err
		}
		selected = append(selected, credentialauthority.RecoveryEntry{Identity: identity, Field: field})
	}
	record := credentialauthority.WriteRecoveryReceipt
	switch opts.Record {
	case "", "recovery":
	case "sheet":
		record = credentialauthority.WriteSheetReceipt
	case "none":
		record = nil
	default:
		return fmt.Errorf("recovery export --record must be recovery, sheet or none")
	}
	passphrase, err := recoveryPassphrase(input, errOut)
	if err != nil {
		return err
	}
	authority, err := credentialAuthority()
	if err != nil {
		return err
	}
	bundle, err := authority.ExportRecovery(selected, passphrase)
	if err != nil {
		return err
	}
	output = filepath.Clean(output)
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, tuning.PermSecret)
	if err != nil {
		return fmt.Errorf("create recovery bundle: %w", err)
	}
	if _, err := file.Write(bundle); err != nil {
		_ = file.Close()
		_ = os.Remove(output)
		return fmt.Errorf("write recovery bundle: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(output)
		return fmt.Errorf("close recovery bundle: %w", err)
	}
	// Record the export so `doctor` can report a host that has never made a
	// bundle. A failure here does not fail the export: the bundle on disk is
	// what matters, and refusing to acknowledge a good backup because a note
	// could not be written would be the wrong trade.
	if stateDir, dirErr := recoveryStateDir(); dirErr == nil && record != nil {
		_ = record(stateDir, output, selected, time.Now())
	}

	if format == string(cliout.FormatJSON) {
		return cliout.WriteJSONValue(out, credentialRecoveryExportReport{Written: len(selected), Skipped: skipped})
	}
	if _, err = fmt.Fprintf(out, "Encrypted recovery bundle created for %d credential entries.\n", len(selected)); err != nil {
		return err
	}
	if all {
		fmt.Fprintf(out, "Skipped %d unconfigured entries", len(skipped))
		if len(skipped) > 0 {
			fmt.Fprintf(out, ": %s", strings.Join(skipped, ", "))
		}
		fmt.Fprintln(out, ".")
	}
	return nil
}

// verifyCredentialRecovery proves a bundle opens and reports what it holds.
//
// It exists because "I ran the export command and it did not error" is not
// evidence that a bundle can be restored — a mistyped passphrase produces a
// perfectly valid file that nothing will ever open, and the operator finds out
// only when the original is gone. Verification needs no store and writes
// nothing, so it is safe to run anywhere, including on the machine that will
// hold the backup rather than the one that made it.
func (app *Service) VerifyRecovery(ctx context.Context, out, errOut io.Writer, opts RecoveryBundleOptions, input io.Reader) error {
	path := strings.TrimSpace(opts.Input)
	format := strings.TrimSpace(opts.Format)
	if path == "" {
		return fmt.Errorf("recovery verify requires --input")
	}
	format, formatOK := normalizeOutputFormat(format)
	if !formatOK {
		return fmt.Errorf("credentials recovery verify format must be text or json")
	}
	passphrase, err := recoveryPassphrase(input, errOut)
	if err != nil {
		return err
	}
	bundle, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("read recovery bundle: %w", err)
	}
	manifest, err := credentialauthority.InspectRecovery(bundle, passphrase)
	if err != nil {
		return err
	}
	if format == string(cliout.FormatJSON) {
		return cliout.WriteJSONValue(out, manifest)
	}
	if _, err := fmt.Fprintf(out,
		"Recovery bundle opens. It holds %d credential(s) and would restore:\n", len(manifest.Entries)); err != nil {
		return err
	}
	for _, entry := range manifest.Entries {
		if _, err := fmt.Fprintf(out, "  %s:%s\n", entry.Identity, entry.Field); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(out, "\nNo value was printed and nothing was written. Keep this bundle and its passphrase apart, and off this machine.")
	return err
}

func (app *Service) RestoreRecovery(ctx context.Context, out, errOut io.Writer, opts RecoveryBundleOptions, input io.Reader) error {
	path := strings.TrimSpace(opts.Input)
	if path == "" {
		return fmt.Errorf("recovery restore requires --input")
	}
	passphrase, err := recoveryPassphrase(input, errOut)
	if err != nil {
		return err
	}
	bundle, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("read recovery bundle: %w", err)
	}
	authority, err := credentialAuthority()
	if err != nil {
		return err
	}
	format, formatOK := normalizeOutputFormat(strings.TrimSpace(opts.Format))
	if !formatOK {
		return fmt.Errorf("credentials recovery restore format must be text or json")
	}
	report := credentialRecoveryRestoreReport{Kept: []string{}}
	var kept []credentialauthority.RecoveryEntry
	if report.Restored, kept, err = authority.RestoreRecoveryCounted(bundle, passphrase, opts.OnlyMissing); err != nil {
		return err
	}
	for _, entry := range kept {
		report.Kept = append(report.Kept, string(entry.Identity)+":"+entry.Field)
	}
	if format == string(cliout.FormatJSON) {
		return cliout.WriteJSONValue(out, report)
	}
	if opts.OnlyMissing {
		fmt.Fprintf(out, "%d added. Left as they were: %d.\n", report.Restored, len(report.Kept))
		return nil
	}
	_, err = fmt.Fprintf(out, "Encrypted recovery bundle restored to the %s credential store.\n", authority.Provider())
	return err
}
