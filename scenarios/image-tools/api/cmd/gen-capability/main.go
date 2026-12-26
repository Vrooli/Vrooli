// Command gen-capability publishes the validated tool manifest to both Go
// modules, the web client, the command registry and the tool reference.
package main

import (
	"flag"
	"fmt"
	"os"

	corestorage "github.com/vrooli/api-core/storage"

	"image-tools/internal/capability"
)

func main() {
	out := flag.String("out", "../ui/src/api/tools.generated.ts", "output path for the generated TypeScript catalog")
	cliOut := flag.String("cli-out", "../cli/domains/ai/commands.generated.go", "output path for the generated Go AI CLI command table")
	opsOut := flag.String("ops-out", "../cli/domains/ops/commands.generated.go", "output path for the generated Go deterministic CLI command table")
	paramTypesOut := flag.String("paramtypes-out", "internal/opparams/params.generated.go", "output path for the generated typed operation parameter views")
	compute := flag.String("compute", "internal/opparams/compute.generated.go", "shared pixel settings")
	manifest := flag.String("manifest", "../cli/manifest.json", "generated command manifest")
	reference := flag.String("reference", "../docs/reference/tools.md", "generated tool reference")
	flag.Parse()

	write := func(path, content, label string) {
		if err := corestorage.WriteFileAtomic(path, []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "gen-capability: write %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s (%s)\n", path, label)
	}

	ids, err := capability.Default().RenderIDs()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	write("internal/opid/ids.generated.go", ids, "API operation IDs")
	write("../cli/internal/opid/ids.generated.go", ids, "CLI operation IDs")
	techniques, err := capability.Default().RenderTechniques()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	write("internal/ai/techniques.generated.go", techniques, "local inference runners")
	rendered, err := capability.RenderTS()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen-capability: %v\n", err)
		os.Exit(1)
	}
	write(*out, rendered, "ui catalog")

	cliRendered, err := capability.RenderCLI()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen-capability: %v\n", err)
		os.Exit(1)
	}
	write(*cliOut, cliRendered, "ai cli commands")

	opsRendered, err := capability.RenderOpsCLI()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen-capability: %v\n", err)
		os.Exit(1)
	}
	write(*opsOut, opsRendered, "ops cli commands")

	paramTypesRendered, err := capability.RenderParamTypes()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen-capability: %v\n", err)
		os.Exit(1)
	}
	write(*paramTypesOut, paramTypesRendered, "typed operation params")

	wireRendered, err := capability.Default().RenderCompute()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen-capability: %v\n", err)
		os.Exit(1)
	}
	write(*compute, wireRendered, "pixel controls")
	base, err := os.ReadFile("../cli/commands.json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	commands, err := capability.Default().CLIManifest(base)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	write(*manifest, commands, "CLI and Program Runtime commands")
	write(*reference, capability.Default().Reference(), "tool reference")
}
