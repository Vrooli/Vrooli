package prose

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func reviewCopyFor(t *testing.T, owner, id, version, text string) ReviewCopy {
	t.Helper()
	sum := sha256.Sum256([]byte(text))
	c := ReviewCopy{
		ID: id, Owner: owner, Version: version, Kind: "copy", Title: "A",
		Text: text, ManifestSHA256: strings.Repeat("a", 64),
		Reviewer: reviewLedgerReviewer, Open: []ReviewIssue{},
		Flags: json.RawMessage(`[]`), Dismissals: json.RawMessage(`[]`),
		SHA256: hex.EncodeToString(sum[:]),
	}
	bindReviewCopy(t, &c)
	return c
}

func bindReviewCopy(t *testing.T, c *ReviewCopy) {
	t.Helper()
	binding, err := ledgerBinding(resolveOwnerPath(c.Owner), *c)
	require.NoError(t, err)
	c.Binding = binding
}

func TestLedgerBindingMatchesPythonCanonicalJSON(t *testing.T) {
	c := ReviewCopy{
		ID: "example", Version: "v1", ManifestSHA256: strings.Repeat("a", 64),
		SHA256:     "b5aee780c3bf589dd8fc3159a5acae0393d07b8dcaa3b0bd0db2978131c258a6",
		Flags:      json.RawMessage(`[{"aspect":"prose","by":"prose-studio","note":"café 😀 <&>","schema_version":1}]`),
		Dismissals: json.RawMessage(`[]`),
	}
	encoded, err := pythonJSON([]any{
		"/tmp/owner", c.ID, c.Version, c.ManifestSHA256, c.SHA256,
		mustLedgerArray(t, c.Flags), mustLedgerArray(t, c.Dismissals),
	})
	require.NoError(t, err)
	require.Equal(t, `["/tmp/owner", "example", "v1", "`+strings.Repeat("a", 64)+
		`", "b5aee780c3bf589dd8fc3159a5acae0393d07b8dcaa3b0bd0db2978131c258a6", `+
		`[{"aspect": "prose", "by": "prose-studio", "note": "caf\u00e9 \ud83d\ude00 <&>", "schema_version": 1}], []]`,
		encoded)
	binding, err := ledgerBinding("/tmp/owner", c)
	require.NoError(t, err)
	require.Equal(t, "a3c85240baa5526aeeb118cbbcead25f7d73be962a0c4c4b43a09afc4eee4856", binding)
}

func mustLedgerArray(t *testing.T, raw json.RawMessage) []any {
	t.Helper()
	items, err := decodeLedgerArray(raw)
	require.NoError(t, err)
	return items
}

func TestReviewCopyRejectsForgedOrIncompleteLedgerState(t *testing.T) {
	ctx := t.Context()
	s, _ := editorialFixture(t, "Fixture copy")
	owner := t.TempDir()
	base := reviewCopyFor(t, owner, "example", "v1", "Exact")
	require.True(t, base.valid(owner))

	cases := map[string]func(*ReviewCopy){
		"missing owner":       func(c *ReviewCopy) { c.Owner = "" },
		"other owner":         func(c *ReviewCopy) { c.Owner = t.TempDir() },
		"unknown reviewer":    func(c *ReviewCopy) { c.Reviewer = "someone-else" },
		"missing reviewer":    func(c *ReviewCopy) { c.Reviewer = "" },
		"changed manifest":    func(c *ReviewCopy) { c.ManifestSHA256 = strings.Repeat("b", 64) },
		"changed binding":     func(c *ReviewCopy) { c.Binding = strings.Repeat("b", 64) },
		"uppercase binding":   func(c *ReviewCopy) { c.Binding = strings.ToUpper(c.Binding) },
		"changed text":        func(c *ReviewCopy) { c.Text = "Wrong" },
		"missing text":        func(c *ReviewCopy) { c.Text = "" },
		"missing open issues": func(c *ReviewCopy) { c.Open = nil },
		"invalid issue":       func(c *ReviewCopy) { c.Open = []ReviewIssue{{Finding: "x", Severity: "urgent"}} },
		"blank issue":         func(c *ReviewCopy) { c.Open = []ReviewIssue{{Finding: " ", Severity: "high"}} },
		"missing flags":       func(c *ReviewCopy) { c.Flags = nil },
		"null flags":          func(c *ReviewCopy) { c.Flags = json.RawMessage(`null`) },
		"object flags":        func(c *ReviewCopy) { c.Flags = json.RawMessage(`{}`) },
		"changed flags": func(c *ReviewCopy) {
			c.Flags = json.RawMessage(`[{"aspect":"prose","by":"prose-studio","note":"new","schema_version":1}]`)
		},
		"changed dismissals": func(c *ReviewCopy) {
			c.Dismissals = json.RawMessage(`[{"by":"operator","note":"dismissed","schema_version":1}]`)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			copy := base
			mutate(&copy)
			require.False(t, copy.valid(owner))
			_, err := s.OpenReviewCopy(ctx, owner, copy)
			require.Error(t, err)
		})
	}
	require.True(t, base.valid(owner))
}

func TestReviewCopyRebindsWhenLedgerFlagsChange(t *testing.T) {
	ctx := t.Context()
	s, _ := editorialFixture(t, "Other copy")
	owner := t.TempDir()
	c := reviewCopyFor(t, owner, "example", "v1", "Exact")
	first, err := s.OpenReviewCopy(ctx, owner, c)
	require.NoError(t, err)
	c.Flags = json.RawMessage(`[{"aspect":"prose","by":"prose-studio","note":"new","schema_version":1}]`)
	_, err = s.OpenReviewCopy(ctx, owner, c)
	require.Error(t, err)
	bindReviewCopy(t, &c)
	second, err := s.OpenReviewCopy(ctx, owner, c)
	require.NoError(t, err)
	require.NotEqual(t, first.PieceID, second.PieceID)
	again, err := s.OpenReviewCopy(ctx, owner, c)
	require.NoError(t, err)
	require.Equal(t, second.PieceID, again.PieceID)
}

func TestReviewCopyReusesLegacyDeskAssociation(t *testing.T) {
	ctx := t.Context()
	s, _ := editorialFixture(t, "Other copy")
	owner := t.TempDir()
	c := reviewCopyFor(t, owner, "example", "v1", "Exact")
	first, err := s.OpenReviewCopy(ctx, owner, c)
	require.NoError(t, err)
	legacy := editorialDigest(c.Version, c.SHA256)
	_, err = s.service.db.ExecContext(ctx, `UPDATE desk_origins SET part=? WHERE owner=? AND kind='review' AND piece_id=?`, legacy, deskOwner, first.PieceID)
	require.NoError(t, err)
	again, err := s.OpenReviewCopy(ctx, owner, c)
	require.NoError(t, err)
	require.Equal(t, first.PieceID, again.PieceID)
	require.False(t, again.Changed)
	var part string
	require.NoError(t, s.service.db.QueryRowContext(ctx, `SELECT part FROM desk_origins WHERE owner=? AND kind='review' AND piece_id=?`, deskOwner, first.PieceID).Scan(&part))
	require.NotEqual(t, legacy, part)
}

func TestDeskReviewedPreservesOpenIssues(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "A good start.")
	v, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskAnnotation{Text: "Check the figure"}})
	require.NoError(t, err)
	noted := v.(DeskPiece)
	require.Equal(t, 1, noted.OpenNotes)
	require.Len(t, noted.Notes, 1)
	reviewed := true
	note := "Read once; the open question remains"
	v, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: noted.Generation, Input: &DeskEdit{Reviewed: &reviewed, ReviewNote: &note}})
	require.NoError(t, err)
	after := v.(DeskPiece)
	require.True(t, after.Reviewed)
	require.Equal(t, "open", after.Status)
	require.Equal(t, 1, after.OpenNotes)
	require.Equal(t, note, after.ReviewNote)
	require.Len(t, after.Notes, 1)
	require.False(t, after.Notes[0].Resolved)
}
