// Command gen-manifest emits the manifest command declarations for runtime
// commands that are built in code (generated operation tables and REST-edge
// commands). It is a migration tool: cli/manifest.json is the checked-in
// single source of truth, and TestManifestMatchesRuntime is the drift gate.
//
// Run from scenarios/image-tools/cli:
//
//	go run ./cmd/gen-manifest -manifest manifest.json -out /tmp/additions.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"image-tools/cli/domains"

	"github.com/vrooli/cli-core/cliapp"
)

type manifestFile struct {
	Groups []struct {
		Name     string `json:"name"`
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	} `json:"groups"`
}

type addition struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	NeedsAPI    *bool             `json:"needs_api,omitempty"`
	Positionals []positional      `json:"positionals,omitempty"`
	Flags       []flagSpecOut     `json:"flags,omitempty"`
	Binding     map[string]string `json:"binding"`
	Governance  governance        `json:"governance"`
}

type positional struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Repeated    bool   `json:"repeated,omitempty"`
}

type flagSpecOut struct {
	Name         string            `json:"name"`
	Aliases      []string          `json:"aliases,omitempty"`
	Description  string            `json:"description,omitempty"`
	Required     bool              `json:"required,omitempty"`
	Repeated     bool              `json:"repeated,omitempty"`
	Default      string            `json:"default,omitempty"`
	Bool         bool              `json:"bool,omitempty"`
	Values       []string          `json:"values,omitempty"`
	ValueAliases map[string]string `json:"value_aliases,omitempty"`
}

type governance struct {
	Effect      string   `json:"effect"`
	RunEligible bool     `json:"run_eligible"`
	Permissions []string `json:"permissions"`
}

// readVerbs are command names whose effect is read-only. Everything else is a
// mutation. The classification feeds governance metadata; it does not gate
// execution.
var readVerbs = map[string]bool{
	"list": true, "get": true, "search": true, "inventory": true, "strays": true,
	"containment": true, "doctor": true, "profiles": true, "classes": true,
	"suggest": true, "modes": true, "models": true, "usage": true, "policy": true,
	"feedback-list": true, "feedback-stats": true, "quarantine": true,
	"terms": true, "inspect": true, "verify-readiness": true, "readiness-report": true,
	"download": true, "watch": true, "probe": true, "ocr": true, "nsfw": true,
	"duplicate": true, "quality": true, "evaluate": true, "caption-compare": true,
	"analyze": true, "stills": true, "export-animation": true, "segment": true,
	"compare": true,
}

func main() {
	manifestPath := flag.String("manifest", "manifest.json", "path to cli/manifest.json")
	outPath := flag.String("out", "", "write additions JSON here (default stdout)")
	flag.Parse()

	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		fail(err)
	}
	var current manifestFile
	if err := json.Unmarshal(raw, &current); err != nil {
		fail(err)
	}
	declared := map[string]map[string]bool{}
	for _, group := range current.Groups {
		set := map[string]bool{}
		for _, command := range group.Commands {
			set[command.Name] = true
		}
		declared[group.Name] = set
	}

	core := &cliapp.ScenarioApp{}
	additions := map[string][]addition{}

	groups, err := domains.SubcommandGroups(core, raw)
	if err != nil {
		fail(err)
	}
	for _, group := range groups {
		for _, command := range group.Subcommands {
			if declared[group.Name][command.Name] {
				continue
			}
			additions[group.Name] = append(additions[group.Name], convert(group.Name, command))
		}
	}

	// Root commands (doctor/provision) live at the top level, not under a
	// subcommand group. cli-core flat groups project them onto the root.
	flat := domains.CommandGroups(core, raw)
	for _, group := range flat {
		for _, command := range group.Commands {
			if declared["root"][command.Name] {
				continue
			}
			additions["root"] = append(additions["root"], convert("root", command))
		}
	}

	ordered := map[string]any{"groups": additions}
	encoded, err := json.MarshalIndent(ordered, "", "  ")
	if err != nil {
		fail(err)
	}
	if *outPath == "" {
		fmt.Println(string(encoded))
		return
	}
	if err := os.WriteFile(*outPath, append(encoded, '\n'), 0o644); err != nil {
		fail(err)
	}
}

func convert(group string, command cliapp.Command) addition {
	effect := "write"
	if isRead(group, command.Name) {
		effect = "read"
	}
	out := addition{
		Name:        command.Name,
		Description: command.Description,
		NeedsAPI:    boolPtr(command.NeedsAPI),
		Binding:     map[string]string{"kind": "local"},
		Governance: governance{
			Effect:      effect,
			RunEligible: true,
			Permissions: []string{"network:internal"},
		},
	}
	for _, positional := range command.Args.Positionals {
		out.Positionals = append(out.Positionals, positionalDecl(positional))
	}
	for _, f := range command.Args.Flags {
		out.Flags = append(out.Flags, flagDecl(f))
	}
	return out
}

func positionalDecl(p cliapp.Positional) positional {
	return positional{Name: p.Name, Description: p.Description, Required: p.Required, Repeated: p.Repeated}
}

func flagDecl(f cliapp.Flag) flagSpecOut {
	return flagSpecOut{
		Name:         f.Name,
		Aliases:      f.Aliases,
		Description:  f.Description,
		Required:     f.Required,
		Repeated:     f.Repeated,
		Default:      f.Default,
		Bool:         f.Bool,
		Values:       f.Values,
		ValueAliases: f.ValueAliases,
	}
}

func isRead(group, name string) bool {
	if readVerbs[name] {
		return true
	}
	if strings.HasPrefix(name, "book-art-") {
		return false
	}
	return false
}

func boolPtr(v bool) *bool { return &v }

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
