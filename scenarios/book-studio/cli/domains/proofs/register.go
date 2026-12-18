// Package proofs exposes the Book Studio proof library through the authenticated API.
package proofs

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/vrooli/cli-core/cliapp"
)

var proofID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func Register() cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name: "proofs", Description: "Browse generated proofs, covers, scenes and audit evidence", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "list", Description: "List proofs in the Book Studio proof library", RunCtx: list},
			{Name: "show", Description: "Show one proof record", RunCtx: show, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "proof", Required: true, Description: "Exact 64-character proof edition ID"}},
			}},
		},
	}
}

func list(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/proofs", nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var payload struct {
		Count  int `json:"count"`
		Proofs []struct {
			ProofID     string `json:"proof_id"`
			Title       string `json:"title"`
			Version     string `json:"version"`
			Template    string `json:"template_id"`
			AuditPassed bool   `json:"audit_passed"`
		} `json:"proofs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("decode proof library: %w", err)
	}
	results := make([]string, 0, len(payload.Proofs))
	for _, proof := range payload.Proofs {
		status := "audit-failed"
		if proof.AuditPassed {
			status = "audit-passed"
		}
		results = append(results, fmt.Sprintf("%s  %s %s  (%s, %s)", proof.ProofID, proof.Title, proof.Version, proof.Template, status))
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d proof(s)", payload.Count)},
		Results: results, ListShaped: true, ResultCount: len(results),
	})
}

func show(ctx cliapp.RunContext) error {
	id := ctx.Positional("proof")
	if !proofID.MatchString(id) {
		return fmt.Errorf("proof must be an exact 64-character hexadecimal ID")
	}
	data, err := ctx.Core().GetRoot("/api/proofs/"+id, nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var record struct {
		Title   string `json:"title"`
		Version string `json:"version"`
		Audit   struct {
			Passed   bool     `json:"passed"`
			Warnings []string `json:"warnings"`
		} `json:"audit"`
		Covers []struct {
			StyleName string `json:"style_name"`
		} `json:"covers"`
		Scenes []struct {
			ID string `json:"id"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("decode proof: %w", err)
	}
	status := "failed"
	if record.Audit.Passed {
		status = "passed"
	}
	results := []string{
		fmt.Sprintf("%s %s", record.Title, record.Version),
		fmt.Sprintf("audit: %s (%d warning(s))", status, len(record.Audit.Warnings)),
		fmt.Sprintf("covers: %d · scenes: %d", len(record.Covers), len(record.Scenes)),
	}
	return ctx.RenderList(cliapp.ListReport{Results: results})
}
