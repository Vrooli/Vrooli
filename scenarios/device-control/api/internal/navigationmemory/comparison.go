package navigationmemory

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ComparisonAnchorCounts are safe, source-independent counts for a semantic
// snapshot. They deliberately contain no user-visible labels.
type ComparisonAnchorCounts struct {
	Total         int `json:"total"`
	ResourceID    int `json:"resource_id"`
	Text          int `json:"text"`
	Description   int `json:"description"`
	Actionable    int `json:"actionable"`
	SelectedKnown int `json:"selected_known"`
	CheckedKnown  int `json:"checked_known"`
}

// ComparisonAnchorSummary contains the stable measurement key and optional
// keyed per-anchor digests. Canonical anchor text is never returned.
type ComparisonAnchorSummary struct {
	Fingerprint string
	Counts      ComparisonAnchorCounts
	KeyID       string
	AnchorMACs  []string
}

func ComparisonAnchorDiagnosticKeyID(key []byte) string {
	if len(key) < 32 {
		return ""
	}
	digest := sha256.Sum256(key)
	return hex.EncodeToString(digest[:8])
}

// SummarizeComparisonAnchors normalizes a semantic snapshot for cross-source
// measurement. It ignores source labels, node order, class-only wrapper
// differences, bounds, and focus churn; retains visible labels, semantic
// control state, and IDs for actionable controls; and collapses duplicate
// serialized nodes with identical normalized semantics. A node whose only
// stable anchor is a resource ID is omitted when it is non-actionable and has
// no known selected/checked state: compressed UIAutomator omits these
// structural IDs even though the visible and actionable screen is unchanged.
// Editable/password nodes are excluded. If diagnosticKey is at least 32 bytes,
// per-anchor HMACs are returned for redacted set deltas.
func SummarizeComparisonAnchors(snapshot strategy.SemanticSnapshot, diagnosticKey []byte) ComparisonAnchorSummary {
	unique := make(map[string]strategy.SemanticElement)
	for _, element := range snapshot.Elements {
		if element.Editable || element.TextRedacted {
			continue
		}
		resourceID := normalizedSemanticAnchor(element.ResourceID)
		text := normalizedSemanticAnchor(element.Text)
		description := normalizedSemanticAnchor(element.Description)
		if resourceID == "" && text == "" && description == "" {
			continue
		}
		if resourceID != "" && text == "" && description == "" &&
			!element.Clickable && !element.Focusable && !element.Scrollable &&
			element.Selected == nil && element.Checked == nil {
			continue
		}
		identity := fmt.Sprintf("%d:%s|%d:%s|%d:%s|click=%t|focus=%t|enabled=%t|scroll=%t|selected=%s|checked=%s",
			len(resourceID), resourceID, len(text), text, len(description), description,
			element.Clickable, element.Focusable, element.Enabled, element.Scrollable,
			comparisonBool(element.Selected), comparisonBool(element.Checked))
		if _, exists := unique[identity]; !exists {
			unique[identity] = strategy.SemanticElement{ResourceID: resourceID, Text: text, Description: description, Clickable: element.Clickable, Focusable: element.Focusable, Enabled: element.Enabled, Scrollable: element.Scrollable, Selected: element.Selected, Checked: element.Checked}
		}
	}
	if len(unique) == 0 {
		return ComparisonAnchorSummary{}
	}
	parts := make([]string, 0, len(unique))
	for identity := range unique {
		parts = append(parts, identity)
	}
	sort.Strings(parts)
	digest := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	result := ComparisonAnchorSummary{Fingerprint: hex.EncodeToString(digest[:]), Counts: ComparisonAnchorCounts{Total: len(unique)}}
	for _, element := range unique {
		if element.ResourceID != "" {
			result.Counts.ResourceID++
		}
		if element.Text != "" {
			result.Counts.Text++
		}
		if element.Description != "" {
			result.Counts.Description++
		}
		if element.Clickable || element.Focusable || element.Scrollable {
			result.Counts.Actionable++
		}
		if element.Selected != nil {
			result.Counts.SelectedKnown++
		}
		if element.Checked != nil {
			result.Counts.CheckedKnown++
		}
	}
	if len(diagnosticKey) >= 32 {
		result.KeyID = ComparisonAnchorDiagnosticKeyID(diagnosticKey)
		result.AnchorMACs = make([]string, 0, len(parts))
		for _, part := range parts {
			mac := hmac.New(sha256.New, diagnosticKey)
			_, _ = mac.Write([]byte(part))
			result.AnchorMACs = append(result.AnchorMACs, hex.EncodeToString(mac.Sum(nil)))
		}
		result.Fingerprint = ComparisonAnchorFingerprintFromMACs(diagnosticKey, result.AnchorMACs)
	}
	return result
}

// ComparisonAnchorFingerprintFromMACs derives a key-bound aggregate from the
// redacted anchor set so CSV readers can validate that the match key agrees
// with the supplied diagnostics without seeing canonical labels.
func ComparisonAnchorFingerprintFromMACs(key []byte, anchorMACs []string) string {
	if len(key) < 32 || len(anchorMACs) == 0 {
		return ""
	}
	ordered := append([]string(nil), anchorMACs...)
	sort.Strings(ordered)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(strings.Join(ordered, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

// ComparisonAnchorHashDelta counts redacted per-anchor HMACs shared by or
// unique to two observations. It never returns canonical labels or hashes.
func ComparisonAnchorHashDelta(left, right []string) (leftOnly, rightOnly, shared int) {
	leftSet := make(map[string]struct{}, len(left))
	rightSet := make(map[string]struct{}, len(right))
	for _, digest := range left {
		leftSet[digest] = struct{}{}
	}
	for _, digest := range right {
		rightSet[digest] = struct{}{}
	}
	for digest := range leftSet {
		if _, ok := rightSet[digest]; ok {
			shared++
		} else {
			leftOnly++
		}
	}
	for digest := range rightSet {
		if _, ok := leftSet[digest]; !ok {
			rightOnly++
		}
	}
	return leftOnly, rightOnly, shared
}

func comparisonBool(value *bool) string {
	if value == nil {
		return "?"
	}
	if *value {
		return "true"
	}
	return "false"
}
