package main

import (
	"strings"
	"testing"
)

const sampleOwner = `package actions

type ActionType string

const (
	// Navigation
	Navigate ActionType = "navigate"
	// Mouse interactions
	Click ActionType = "click"
	Hover ActionType = "hover"
)
`

func TestParseActionGroupsUsesTypedOwnerConstantsAndCategories(t *testing.T) {
	groups, err := parseActionGroups(sampleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].category != "Navigation" || strings.Join(groups[0].types, ",") != "navigate" {
		t.Fatalf("unexpected navigation group: %+v", groups)
	}
	if groups[1].category != "Mouse interactions" || strings.Join(groups[1].types, ",") != "click,hover" {
		t.Fatalf("unexpected mouse group: %+v", groups)
	}
}

func TestRenderBlockPinsSourceAndRendersSortedTypes(t *testing.T) {
	block, err := renderBlock(sampleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(block, "source=api/automation/actions/types.go source_sha256=") {
		t.Fatalf("generated block has no owner source pin: %s", block)
	}
	if !strings.Contains(block, "| Mouse interactions | `click`, `hover` |") {
		t.Fatalf("generated block does not render categorized types: %s", block)
	}
}

func TestParseActionGroupsRejectsDuplicateActionValues(t *testing.T) {
	duplicate := strings.Replace(sampleOwner, `Hover ActionType = "hover"`, `Hover ActionType = "click"`, 1)
	if _, err := parseActionGroups(duplicate); err == nil || !strings.Contains(err.Error(), `duplicate action type "click"`) {
		t.Fatalf("expected duplicate action value to fail closed, got %v", err)
	}
}

func TestParseActionGroupsRejectsMissingCategory(t *testing.T) {
	missingCategory := `package actions

type ActionType string

const (
	Action ActionType = "action"
)
`
	if _, err := parseActionGroups(missingCategory); err == nil || !strings.Contains(err.Error(), "missing its category") {
		t.Fatalf("expected missing category to fail closed, got %v", err)
	}
}
