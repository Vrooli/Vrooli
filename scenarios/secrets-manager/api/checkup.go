//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"
)

// oldPasswordWindow is how long a login may keep the same password before
// Checkup suggests changing it.
const oldPasswordWindow = 365 * 24 * time.Hour

// reusedPasswordGroup names logins that share one password. It carries ids, not
// the password; the app maps the ids to names it already holds.
type reusedPasswordGroup struct {
	ItemIDs []string `json:"item_ids"`
	Count   int      `json:"count"`
}

// Checkup returns item references and coverage, never plaintext or comparison digests.
type checkupReport struct {
	BreachCheck       string                `json:"breach_check"`
	BreachedPasswords []string              `json:"breached_passwords"`
	Scanned           int                   `json:"scanned"`
	DuplicateAccounts []reusedPasswordGroup `json:"duplicate_accounts"`
	ReusedPasswords   []reusedPasswordGroup `json:"reused_passwords"`
	OldPasswords      []string              `json:"old_passwords"`
	GeneratedAt       time.Time             `json:"generated_at"`
}

// passwordFingerprint is a keyed hash of a password. Checkup groups logins that
// share a password by this hash, so it can say "these two share one password"
// without storing or returning the password itself.
func (p *PasswordManager) passwordFingerprint(password string) string {
	mac := hmac.New(sha256.New, p.key)
	mac.Write([]byte("vrooli/checkup/password/v1\x00"))
	mac.Write([]byte(password))
	return hex.EncodeToString(mac.Sum(nil))
}

// runCheckup looks for the things an owner can put right. It requires the vault
// to be unlocked because it compares passwords, and it skips any item it cannot
// read rather than failing the whole report.
func (p *PasswordManager) runCheckup(ctx context.Context, workspace, vaultID string) (checkupReport, error) {
	vault, err := p.ensureVault(ctx, workspace, vaultID)
	if err != nil {
		return checkupReport{}, err
	}
	if vault.Status == "locked" {
		return checkupReport{}, errVaultLocked
	}
	breaches := localBreachLookup()
	report := checkupReport{BreachCheck: "not_configured", BreachedPasswords: []string{}, GeneratedAt: time.Now().UTC(), ReusedPasswords: []reusedPasswordGroup{}, OldPasswords: []string{}}
	byAccount := map[itemIdentity][]string{}
	byFingerprint := map[string][]string{}
	now := time.Now().UTC()
	err = p.visitActiveRecords(ctx, workspace, vaultID, func(record vaultRecord) error {
		report.Scanned++
		if key := identityFor(record.Meta); key.name == "" && key.username != "" {
			byAccount[key] = append(byAccount[key], record.Meta.ID)
		}
		password := p.checkupPassword(record, breaches)
		if password == "" {
			return nil
		}
		fingerprint := p.passwordFingerprint(password)
		byFingerprint[fingerprint] = append(byFingerprint[fingerprint], record.Meta.ID)
		if record.hasOldPassword(now) {
			report.OldPasswords = append(report.OldPasswords, record.Meta.ID)
		}
		return nil
	})
	if err != nil {
		return checkupReport{}, err
	}
	if err := p.applyBreachFindings(ctx, workspace, vaultID, breaches, &report); err != nil {
		return checkupReport{}, err
	}
	report.DuplicateAccounts = duplicateGroups(byAccount)
	report.ReusedPasswords = duplicateGroups(byFingerprint)
	sort.Strings(report.OldPasswords)
	return report, nil
}

func duplicateGroups[K comparable](groups map[K][]string) []reusedPasswordGroup {
	result := []reusedPasswordGroup{}
	for _, ids := range groups {
		if len(ids) > 1 {
			sort.Strings(ids)
			result = append(result, reusedPasswordGroup{ItemIDs: ids, Count: len(ids)})
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Count != result[j].Count {
			return result[i].Count > result[j].Count
		}
		return result[i].ItemIDs[0] < result[j].ItemIDs[0]
	})
	return result
}

func (p *PasswordManager) applyBreachFindings(ctx context.Context, workspace, vaultID string, breaches *breachLookup, report *checkupReport) error {
	if breaches != nil {
		report.BreachCheck = "unavailable"
		if ids, ok := breaches.matches(ctx); ok {
			report.BreachCheck = "checked"
			report.BreachedPasswords = ids
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.checkVaultRead(ctx, workspace, vaultID); err != nil {
			return err
		}
	}
	return nil
}

func (record vaultRecord) hasOldPassword(now time.Time) bool {
	return !record.PasswordChangedAt.IsZero() && now.Sub(record.PasswordChangedAt) > oldPasswordWindow
}

func (p *PasswordManager) checkupPassword(record vaultRecord, breaches *breachLookup) string {
	fields, err := p.decrypt(record.Meta.VaultID, record.Meta.ID, record.Ciphertext)
	if err != nil {
		if breaches != nil {
			breaches.incomplete = true
		}
		return ""
	}
	password := fields["password"]
	if breaches != nil && password != "" {
		breaches.add(record.Meta.ID, password)
	}
	return password
}
