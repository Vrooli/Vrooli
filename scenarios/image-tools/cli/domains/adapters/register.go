// Package adapters is the CLI's adapters-domain command surface. Mirrors the
// API's Connect-RPC AdaptersService: the read, enable/disable, install, remove,
// guided-import, and compatibility verbs over the declarative conditioning-
// adapter catalog (LoRA / ControlNet / IP-Adapter).
//
// `adapters compatible` lists adapters compatible with a base model (by
// architecture); `adapters enable` toggles the persisted overlay over the
// read-only seed catalog.
package adapters

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// GroupName is the manifest group name this package owns.
const GroupName = "adapters"

// Register builds the adapters subcommand group from the embedded manifest and
// wires Connect-RPC bindings to handlers in handlers.go.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]func(cliapp.RunContext) error{
		"AdaptersService.ListAdapters":           h.list,
		"AdaptersService.GetAdapter":             h.get,
		"AdaptersService.SetAdapterEnabled":      h.setEnabled,
		"AdaptersService.InstallAdapter":         h.install,
		"AdaptersService.RemoveAdapter":          h.remove,
		"AdaptersService.InspectAdapterSource":   h.inspect,
		"AdaptersService.ImportAdapter":          h.importAdapter,
		"AdaptersService.ListCompatibleAdapters": h.compatible,
		"AdaptersService.DoctorCatalog":          h.doctor,
	}
	group, err := cliapp.LoadFromManifest(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("adapters: load from manifest: %w", err)
	}
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name:        "terms",
		Description: "Print an adapter's full versioned model license terms",
		NeedsAPI:    true,
		Args:        cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "license", Required: true, Description: "License id, e.g. openrail-m"}}},
		RunCtx:      h.terms,
	})
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name:        "import-bundle",
		Description: "Verify a Model Forge image-adapter handoff, import it, and write an owner receipt",
		NeedsAPI:    true,
		Args: cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "path", Required: true, Description: "Canonical path to image-adapter-handoff.json"}},
			Flags: []cliapp.Flag{
				{Name: "attest-commercial-rights", Bool: true, Description: "Operator attestation that lifts the public/BYOK serving block"},
				{Name: "wait", Bool: true, Description: "Block once until the install job completes"},
				{Name: "receipt", Description: "Import receipt path (default: <bundle>.import-receipt.json)"},
			},
		},
		RunCtx: h.importBundle,
	})
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name:        "attest-readiness",
		Description: "Record an operator attestation for a verified attended adapter execution proof",
		Args: cliapp.ArgSchema{
			Flags: []cliapp.Flag{
				{Name: "adapter", Description: "Adapter id the proof covers"},
				{Name: "proof", Description: "Canonical path to the execution proof JSON"},
				{Name: "operator", Description: "Operator making the attended decision"},
				{Name: "out", Description: "Attestation output path (default: <proof>.attestation.json)"},
			},
		},
		RunCtx: h.attestReadiness,
	})
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name:        "verify-readiness",
		Description: "Verify that a seed ready flip is backed by a valid operator attestation",
		Args: cliapp.ArgSchema{
			Flags: []cliapp.Flag{
				{Name: "adapter", Description: "Adapter id to verify"},
				{Name: "seed", Description: "Adapters seed JSON path"},
				{Name: "attestation", Description: "Readiness attestation JSON path"},
			},
		},
		RunCtx: h.verifyReadiness,
	})
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name:        "readiness-report",
		Description: "Check that every ready adapter has a valid operator attestation",
		Args: cliapp.ArgSchema{
			Flags: []cliapp.Flag{
				{Name: "seed", Description: "Adapters seed JSON path"},
				{Name: "attestations", Description: "Directory of *.json readiness attestations"},
			},
		},
		RunCtx: h.readinessReport,
	})
	return group, nil
}
