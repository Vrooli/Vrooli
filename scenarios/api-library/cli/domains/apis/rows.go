package apis

import (
	"fmt"
	"strings"

	"api-library/cli/internal/support"
)

func apiRows(list []support.API) []string {
	if len(list) == 0 {
		return []string{"(no APIs)"}
	}
	rows := make([]string, 0, len(list))
	for _, a := range list {
		rows = append(rows, fmt.Sprintf("%s (%s) | provider=%s | category=%s | status=%s",
			a.Name, support.ShortID(a.ID), support.OrDash(a.Provider), support.OrDash(a.Category), support.OrDash(a.Status)))
	}
	return rows
}

func detailRows(a support.API) []string {
	rows := []string{
		fmt.Sprintf("ID: %s", a.ID),
		fmt.Sprintf("Name: %s", a.Name),
		fmt.Sprintf("Provider: %s", support.OrDash(a.Provider)),
		fmt.Sprintf("Category: %s", support.OrDash(a.Category)),
		fmt.Sprintf("Status: %s", support.OrDash(a.Status)),
		fmt.Sprintf("Auth: %s", support.OrDash(a.AuthType)),
	}
	if a.Description != "" {
		rows = append(rows, fmt.Sprintf("Description: %s", a.Description))
	}
	if a.BaseURL != "" {
		rows = append(rows, fmt.Sprintf("Base URL: %s", a.BaseURL))
	}
	if a.DocumentationURL != "" {
		rows = append(rows, fmt.Sprintf("Docs: %s", a.DocumentationURL))
	}
	if a.PricingURL != "" {
		rows = append(rows, fmt.Sprintf("Pricing: %s", a.PricingURL))
	}
	if len(a.Tags) > 0 {
		rows = append(rows, fmt.Sprintf("Tags: %s", strings.Join(a.Tags, ", ")))
	}
	if len(a.Capabilities) > 0 {
		rows = append(rows, fmt.Sprintf("Capabilities: %s", strings.Join(a.Capabilities, ", ")))
	}
	return rows
}

func snippetRows(list []support.Snippet) []string {
	if len(list) == 0 {
		return []string{"(no snippets)"}
	}
	rows := make([]string, 0, len(list))
	for _, s := range list {
		rows = append(rows, fmt.Sprintf("%s (%s) | language=%s | framework=%s | helpful=%d | uses=%d",
			s.Title, support.ShortID(s.ID), support.OrDash(s.Language), support.OrDash(s.Framework), s.HelpfulCount, s.UsageCount))
	}
	return rows
}

func recipeRows(list []support.Recipe) []string {
	if len(list) == 0 {
		return []string{"(no recipes)"}
	}
	rows := make([]string, 0, len(list))
	for _, r := range list {
		rows = append(rows, fmt.Sprintf("%s (%s) | difficulty=%s | rating=%.2f | used=%d",
			r.Name, support.ShortID(r.ID), support.OrDash(r.DifficultyLevel), r.Rating, r.TimesUsed))
	}
	return rows
}
