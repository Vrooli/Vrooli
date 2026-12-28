package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmbeddedCatalogDeclaresCoordinateFreeSkills(t *testing.T) {
	catalog := DefaultCatalog()
	require.Equal(t, Schema, catalog.Schema)
	require.GreaterOrEqual(t, catalog.Version, 1)
	require.NotEmpty(t, catalog.Skills)
	for _, skill := range catalog.Skills {
		require.True(t, skillIDPattern.MatchString(skill.ID), skill.ID)
		require.NotEmpty(t, skill.Steps, skill.ID)
	}
	settle, ok := catalog.Find("settle")
	require.True(t, ok)
	require.Equal(t, "settle", settle.ID)
}

func TestResolveAppliesDefaultsTypesAndRepeat(t *testing.T) {
	catalog := DefaultCatalog()
	_, defaultActions, err := catalog.Resolve("settle", nil)
	require.NoError(t, err)
	require.Len(t, defaultActions, 1)
	require.Equal(t, "wait", defaultActions[0].Kind)
	require.Equal(t, 250.0, defaultActions[0].Arguments["settle_ms"])

	_, actions, err := catalog.Resolve("settle", map[string]any{"settle_ms": float64(5), "count": float64(4)})
	require.NoError(t, err)
	require.Len(t, actions, 4)
	for _, action := range actions {
		require.Equal(t, 5.0, action.Arguments["settle_ms"])
	}
	actions[0].Arguments["settle_ms"] = 999.0
	require.Equal(t, 5.0, actions[1].Arguments["settle_ms"], "resolved actions must not share mutable argument maps")

	_, typed, err := catalog.Resolve("type-into-control", map[string]any{"control": "Email", "text": "person@example.com"})
	require.NoError(t, err)
	require.Len(t, typed, 3)
	require.Equal(t, "semantic-target", typed[0].Kind)
	require.Equal(t, "Email", typed[0].Target)
	require.Equal(t, "wait", typed[1].Kind)
	require.Equal(t, 100.0, typed[1].Arguments["settle_ms"])
	require.Equal(t, "text", typed[2].Kind)
	require.Equal(t, "person@example.com", typed[2].Target)

	_, assert, err := catalog.Resolve("assert-control-text", map[string]any{"control": "Save", "text": "Saved"})
	require.NoError(t, err)
	require.Equal(t, "semantic-assert", assert[0].Kind)
	require.Equal(t, "Saved", assert[0].Arguments["expected"])
}

func TestResolveFailsClosedOnUnknownMissingAndIllTypedArguments(t *testing.T) {
	catalog := DefaultCatalog()
	_, _, err := catalog.Resolve("missing", nil)
	require.ErrorContains(t, err, "unknown device skill")

	_, _, err = catalog.Resolve("launch-app", nil)
	require.ErrorContains(t, err, "requires argument \"package\"")

	_, _, err = catalog.Resolve("launch-app", map[string]any{"package": "pkg", "extra": true})
	require.ErrorContains(t, err, "does not declare argument")

	_, _, err = catalog.Resolve("settle", map[string]any{"count": float64(1.5)})
	require.ErrorContains(t, err, "must be an integer")
	_, _, err = catalog.Resolve("settle", map[string]any{"count": float64(0)})
	require.ErrorContains(t, err, "at least 1")
	_, _, err = catalog.Resolve("settle", map[string]any{"count": float64(33)})
	require.ErrorContains(t, err, "at most 32")
	_, _, err = catalog.Resolve("settle", map[string]any{"settle_ms": "250"})
	require.ErrorContains(t, err, "must be an integer")
	_, _, err = catalog.Resolve("open-settings", map[string]any{"section": "unknown"})
	require.ErrorContains(t, err, "must be one of")
}

func TestParseCatalogRejectsCoordinateConfirmUnknownAndMalformedTemplates(t *testing.T) {
	base := DefaultCatalog()
	mutate := func(edit func(*Catalog)) []byte {
		catalog := cloneCatalog(base)
		edit(&catalog)
		raw, err := jsonMarshal(catalog)
		require.NoError(t, err)
		return raw
	}
	for name, edit := range map[string]func(*Catalog){
		"coordinate": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-coordinate", Name: "x", Description: "x", Steps: []Step{{Kind: "tap", Target: "${x}"}}})
		},
		"confirm": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-confirm", Name: "x", Description: "x", Steps: []Step{{Kind: "install-artifact", Target: "${x}"}}})
		},
		"unknown kind": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-kind", Name: "x", Description: "x", Steps: []Step{{Kind: "not-a-step"}}})
		},
		"unknown placeholder": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-placeholder", Name: "x", Description: "x", Steps: []Step{{Kind: "wait", Arguments: map[string]any{"settle_ms": "${missing}"}}}})
		},
		"missing default": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-param", Name: "x", Description: "x", Parameters: []Parameter{{Name: "label", Type: TypeString}}, Steps: []Step{{Kind: "launch", Target: "${label}"}}})
		},
		"duplicate id": func(c *Catalog) {
			c.Skills = append(c.Skills, cloneSkill(c.Skills[0]))
		},
		"malformed placeholder": func(c *Catalog) {
			c.Skills = append(c.Skills, Skill{ID: "bad-brace", Name: "x", Description: "x", Steps: []Step{{Kind: "wait", Arguments: map[string]any{"settle_ms": "${}"}}}})
		},
	} {
		_, err := ParseCatalog(mutate(edit))
		require.Error(t, err, name)
	}
}

func TestLoadCatalogOverlayAddsAndReplacesSkills(t *testing.T) {
	dir := t.TempDir()
	overlay := filepath.Join(dir, "skills.json")
	require.NoError(t, os.WriteFile(overlay, []byte(`{
		"schema": "device-control.skills.catalog/v1",
		"version": 2,
		"skills": [
			{"id": "settle", "name": "Settle override", "description": "Operator override", "parameters": [{"name": "ms", "type": "integer", "default": 5}], "steps": [{"kind": "wait", "arguments": {"settle_ms": "${ms}"}}]},
			{"id": "custom-wait", "name": "Custom wait", "description": "Operator skill", "steps": [{"kind": "wait"}]}
		]
	}`), 0o600))
	catalog, err := LoadCatalog(overlay)
	require.NoError(t, err)
	require.Equal(t, 2, catalog.Version)
	settle, ok := catalog.Find("settle")
	require.True(t, ok)
	require.Equal(t, "Settle override", settle.Name)
	_, actions, err := catalog.Resolve("settle", nil)
	require.NoError(t, err)
	require.Equal(t, 5.0, actions[0].Arguments["settle_ms"])
	_, ok = catalog.Find("custom-wait")
	require.True(t, ok)
	_, ok = catalog.Find("launch-app")
	require.True(t, ok, "overlay preserves embedded skills it does not replace")
}

func TestResolvedActionBoundFailsClosed(t *testing.T) {
	base := DefaultCatalog()
	catalog := cloneCatalog(base)
	max := float64(64)
	catalog.Skills = append(catalog.Skills, Skill{
		ID: "too-many", Name: "Too many", Description: "x",
		Parameters: []Parameter{{Name: "count", Type: TypeInteger, Required: true, Minimum: ptr(1.0), Maximum: &max}},
		Steps:      []Step{{Kind: "wait", Repeat: "${count}"}, {Kind: "wait"}},
	})
	require.NoError(t, validateCatalog(catalog))
	c, err := ParseCatalog(mustJSON(t, catalog))
	require.NoError(t, err)
	_, _, err = c.Resolve("too-many", map[string]any{"count": float64(64)})
	require.ErrorContains(t, err, "more than 64 actions")
}

func ptr(v float64) *float64 { return &v }

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := jsonMarshal(v)
	require.NoError(t, err)
	return raw
}
