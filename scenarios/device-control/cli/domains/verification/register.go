// Package verification exposes the same private owner client as the MCP tools.
package verification

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func Group(manifest *cliapp.Manifest) (cliapp.SubcommandGroup, error) {
	client := contract.NewOwnerClient()
	start := func(c cliapp.OperationContext) (contract.Report, error) {
		in := contract.Input{URL: c.Positional("url"), Profile: c.Flag("profile"), ExpectText: c.Flag("expect")}
		if click, then := c.Flag("click"), c.Flag("then"); click != "" || then != "" {
			in.Interaction = &contract.Interaction{Click: click, ExpectText: then}
		}
		key := c.Flag("key")
		if key == "" {
			key = uuid.NewString()
		}
		return client.Start(context.Background(), in, key)
	}
	get := func(c cliapp.OperationContext) (contract.Report, error) {
		return client.Get(context.Background(), c.Positional("id"))
	}
	list := func(c cliapp.OperationContext) (contract.History, error) {
		return client.List(context.Background(), c.Flag("cursor"))
	}
	save := func(c cliapp.OperationContext) (saved, error) {
		r, err := get(c)
		if err != nil {
			return saved{}, err
		}
		e, data, err := client.Screenshot(context.Background(), r, c.Flag("viewport"))
		if err != nil {
			return saved{}, err
		}
		return saveNew(c.Flag("out"), e, data)
	}
	return manifest.BindPrimitiveGroup("verify", map[string]cliapp.PrimitiveHandler{
		"website": reportHandler(start, true),
		"get":     reportHandler(get, false),
		"list":    cliapp.ActionCustomRenderers(list, renderHistory, asJSON[contract.History]),
		"evidence": cliapp.Action(save, func(_ cliapp.OperationContext, s saved) cliapp.MutationReport {
			return cliapp.MutationReport{Result: []string{s.File}, Changes: []string{fmt.Sprintf("%s JPEG, %d bytes, SHA-256 %s", s.Viewport, s.Bytes, s.SHA256)}}
		}),
	})
}

func asJSON[T any](c cliapp.RunContext, value T) error { return cliapp.PrintJSON(c.Stdout(), value) }

func reportHandler(run func(cliapp.OperationContext) (contract.Report, error), verify bool) cliapp.PrimitiveHandler {
	after := func(render func(cliapp.RunContext, contract.Report) error) func(cliapp.RunContext, contract.Report) error {
		return func(c cliapp.RunContext, r contract.Report) error {
			if err := render(c, r); err != nil {
				return err
			}
			if verify && r.Status != contract.Passed {
				return fmt.Errorf("verification %s %s", r.ID, r.Status)
			}
			return nil
		}
	}
	return cliapp.ActionCustomRenderers(run, after(renderReport), after(asJSON[contract.Report]))
}

func commandPrefix() string {
	variant := cliutil.ResolveVariant("device-control")
	if variant == cliutil.DefaultVariant {
		return "device-control verify "
	}
	return "device-control --instance '" + strings.ReplaceAll(variant, "'", "'\\''") + "' verify "
}

func summary(r contract.Report) string {
	return fmt.Sprintf("%s  %s  %s  %s  %d ms", r.ID, r.Status, r.Profile, r.URL, r.DurationMS)
}

func renderReport(c cliapp.RunContext, r contract.Report) error {
	view := cliapp.ListReport{Summary: []string{summary(r)}, ResultsHeading: "Checks"}
	if r.Reason != "" {
		view.Summary = append(view.Summary, r.Reason)
	}
	for _, check := range r.Checks {
		view.Results = append(view.Results, fmt.Sprintf("%-7s  %-6s  %-14s  %s", check.Viewport, check.Status, check.Name, check.Detail))
	}
	for _, image := range r.Evidence {
		view.RetrievalHints = append(view.RetrievalHints, commandPrefix()+fmt.Sprintf("evidence %s --viewport %s --out %s.jpg", r.ID, image.Viewport, image.Viewport))
	}
	if r.Status == contract.Running {
		view.RetrievalHints = append(view.RetrievalHints, commandPrefix()+"get "+r.ID)
	}
	return c.RenderList(view)
}

func renderHistory(c cliapp.RunContext, h contract.History) error {
	view := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d recent verifications", len(h.Verifications))}, ListShaped: true, ResultCount: len(h.Verifications)}
	for _, r := range h.Verifications {
		view.Results = append(view.Results, summary(r))
	}
	if len(h.Verifications) > 0 {
		view.RetrievalHints = []string{"device-control verify get " + h.Verifications[0].ID}
	}
	if h.NextCursor != "" {
		view.RetrievalHints = append(view.RetrievalHints, commandPrefix()+"list --cursor "+h.NextCursor)
	}
	return c.RenderList(view)
}

type saved struct {
	File     string `json:"file"`
	Viewport string `json:"viewport"`
	Bytes    int    `json:"bytes"`
	SHA256   string `json:"sha256"`
}

func saveNew(path string, e contract.Evidence, data []byte) (saved, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return saved{}, err
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return saved{}, err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(full)
		return saved{}, err
	}
	return saved{File: full, Viewport: e.Viewport, Bytes: len(data), SHA256: e.SHA256}, nil
}
