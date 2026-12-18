package gates

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"react-component-library/internal/components"
	"react-component-library/internal/textutil"
)

const storyGateDebtRelativePath = "scenarios/react-component-library/library/story-gate-debt.json"

// storyGateDebtCeilingRelativePath holds the entry count the list may not exceed.
// Every tool that writes the list writes the count with it, so a deletion keeps
// the two equal and a hand-added entry fails the ceiling test until someone also
// raises the count in a change of its own.
const storyGateDebtCeilingRelativePath = "scenarios/react-component-library/library/story-gate-debt.max"

// storyGateDebtEntry is one finding a story gate reports but does not block on.
// Gates become stricter than the library was authored against; the list is the
// routed worklist for the migration workers, and deleting an entry makes the
// finding block on that released version. An entry is bound to the released
// version it was measured on, so a new release can never borrow it: publishing
// is when the debt falls due. An open draft never borrows an entry either. Key
// is the finding's stable identity within the asset (for coverage: `axis:<prop>`
// or `state:<state>`).
type storyGateDebtEntry struct {
	Code    string `json:"code"`
	Asset   string `json:"asset"`
	Key     string `json:"key"`
	Version string `json:"version"`
	// Reason says what is missing, in the words of the finding.
	Reason string `json:"reason"`
	// Owner is who clears it: a batch worker or "unassigned".
	Owner string `json:"owner"`
}

type storyGateDebtFile struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Entries       []storyGateDebtEntry `json:"entries"`
}

// storyGateDebt answers whether a finding is known debt and remembers which
// entries matched, so entries that no longer match anything can be reported.
type storyGateDebt struct {
	entries map[string]storyGateDebtEntry
	matched map[string]bool
}

func storyGateDebtID(code, asset, key, version string) string {
	return code + "|" + asset + "|" + key + "|" + version
}

// loadStoryGateDebt reads the debt list; a missing file is an empty list. A
// malformed file is an error, never an empty list, so a typo cannot turn every
// routed finding blocking silently or hide debt.
func loadStoryGateDebt(root string) (*storyGateDebt, error) {
	debt := &storyGateDebt{entries: map[string]storyGateDebtEntry{}, matched: map[string]bool{}}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(storyGateDebtRelativePath)))
	if os.IsNotExist(err) {
		return debt, nil
	}
	if err != nil {
		return nil, err
	}
	var file storyGateDebtFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", storyGateDebtRelativePath, err)
	}
	if file.SchemaVersion != 1 {
		return nil, fmt.Errorf("%s: schemaVersion %d is not supported", storyGateDebtRelativePath, file.SchemaVersion)
	}
	for _, entry := range file.Entries {
		if entry.Code == "" || entry.Asset == "" || entry.Key == "" || entry.Version == "" || entry.Reason == "" || entry.Owner == "" {
			return nil, fmt.Errorf("%s: every entry needs code, asset, key, version, reason and owner: %+v", storyGateDebtRelativePath, entry)
		}
		if storyFindingStages[entry.Code].Stage != stageDebt {
			return nil, fmt.Errorf("%s: %s is not a debt-staged finding code (see storyFindingStages): %+v", storyGateDebtRelativePath, entry.Code, entry)
		}
		id := storyGateDebtID(entry.Code, entry.Asset, entry.Key, entry.Version)
		if _, duplicate := debt.entries[id]; duplicate {
			return nil, fmt.Errorf("%s: duplicate entry %s", storyGateDebtRelativePath, id)
		}
		debt.entries[id] = entry
	}
	return debt, nil
}

// storyDebt is the routed-debt list this run judges against.
func (s Scope) storyDebt() (*storyGateDebt, error) {
	if s.debt != nil {
		return s.debt, nil
	}
	return loadStoryGateDebt(s.Root)
}

// PruneStoryGateDebt is RetireStoryGateDebt over the whole library: the repair
// tool for a list that drifted out of band.
func PruneStoryGateDebt(root string) ([]string, error) {
	return RetireStoryGateDebt(root)
}

// RetireStoryGateDebt runs the story gates and removes the debt entries no gate
// matched: the finding was fixed, the requirement went away, or the asset
// published a newer release. With assets named it measures and prunes only those
// assets' entries (a publish retires the debt of the asset it published); with
// none it covers the whole library. It returns the entries it removed, formatted
// for a report, and writes the ceiling with the list. Nothing is added; new
// findings meet the gates.
func RetireStoryGateDebt(root string, assets ...string) ([]string, error) {
	debt, err := loadStoryGateDebt(root)
	if err != nil {
		return nil, err
	}
	scope := Scope{Root: root, Assets: assets, debt: debt}
	if _, err := runDebtGates(scope); err != nil {
		return nil, err
	}
	var kept []storyGateDebtEntry
	var removed []string
	for id, entry := range debt.entries {
		if debt.matched[id] || (len(assets) > 0 && !slices.Contains(assets, entry.Asset)) {
			kept = append(kept, entry)
		} else {
			removed = append(removed, fmt.Sprintf("%s %q %s@%s", entry.Code, entry.Key, entry.Asset, entry.Version))
		}
	}
	sort.Strings(removed)
	if len(removed) == 0 {
		return nil, nil
	}
	return removed, writeStoryGateDebt(root, kept)
}

// NewReleaseDebtRetirer is the retirement a release runs in the same step that
// writes it: the debt entries bound to the version the release supersedes are
// paid, so they leave the list and the ceiling drops with them.
func NewReleaseDebtRetirer(root string) components.ReleaseDebtRetirer {
	return func(_ context.Context, c components.Component) error {
		asset := textutil.FirstNonBlank(c.CatalogID, c.LibraryID)
		if asset == "" {
			return nil
		}
		_, err := RetireStoryGateDebt(root, asset)
		return err
	}
}

// StoryGateDebtCeiling reads the entry count the list may not exceed.
func StoryGateDebtCeiling(root string) (int, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(storyGateDebtCeilingRelativePath)))
	if err != nil {
		return 0, err
	}
	ceiling, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || ceiling < 0 {
		return 0, fmt.Errorf("%s: want a count, got %q", storyGateDebtCeilingRelativePath, strings.TrimSpace(string(data)))
	}
	return ceiling, nil
}

// writeStoryGateDebt writes the list sorted, one entry per line, so a deletion
// is one line in a review.
func writeStoryGateDebt(root string, entries []storyGateDebtEntry) error {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		return storyGateDebtID(a.Code, a.Asset, a.Key, a.Version) < storyGateDebtID(b.Code, b.Asset, b.Key, b.Version)
	})
	var text strings.Builder
	text.WriteString("{\n \"schemaVersion\": 1,\n \"entries\": [\n")
	for index, entry := range entries {
		var line bytes.Buffer
		encoder := json.NewEncoder(&line)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(entry); err != nil {
			return err
		}
		text.WriteString("  " + strings.TrimSuffix(line.String(), "\n"))
		if index < len(entries)-1 {
			text.WriteString(",")
		}
		text.WriteString("\n")
	}
	text.WriteString(" ]\n}\n")
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(storyGateDebtRelativePath)), []byte(text.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, filepath.FromSlash(storyGateDebtCeilingRelativePath)), []byte(strconv.Itoa(len(entries))+"\n"), 0o644)
}

// covers reports whether the finding on this released version is routed debt,
// and marks the entry used. It is nil-safe: no list routes nothing.
func (d *storyGateDebt) covers(code, asset, key, version string) bool {
	if d == nil {
		return false
	}
	id := storyGateDebtID(code, asset, key, version)
	if _, ok := d.entries[id]; !ok {
		return false
	}
	d.matched[id] = true
	return true
}

// staleFindings reports the entries of the gate's codes, for assets the run
// measured, that matched no finding: the debt was paid, the requirement went
// away, or the asset published a newer release. The entry should be deleted.
func (d *storyGateDebt) staleFindings(gate string, measured func(asset string) bool) []Finding {
	codes := stageCodes(gate)
	ids := make([]string, 0, len(d.entries))
	for id, entry := range d.entries {
		if slices.Contains(codes, entry.Code) && !d.matched[id] && measured(entry.Asset) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	findings := make([]Finding, 0, len(ids))
	for _, id := range ids {
		entry := d.entries[id]
		findings = append(findings, Finding{
			Code: "catalog.story_gate_debt_stale", AssetID: entry.Asset, File: storyGateDebtRelativePath,
			Message:     fmt.Sprintf("debt entry %s %q for %s@%s no longer matches a finding", entry.Code, entry.Key, entry.Asset, entry.Version),
			Remediation: "Delete the entry from story-gate-debt.json; the requirement is met or no longer derived.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#coverage",
		})
	}
	return findings
}
