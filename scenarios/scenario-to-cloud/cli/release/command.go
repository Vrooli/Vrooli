package release

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"

	internalmanifest "scenario-to-cloud/cli/internal/manifest"
	"scenario-to-cloud/cli/internal/protoout"
)

// Run executes release subcommands.
func Run(client *Client, args []string) error {
	if len(args) == 0 {
		return printUsage()
	}
	switch args[0] {
	case "build":
		return runBuild(client, args[1:])
	case "get":
		return runGet(client, args[1:])
	case "verify":
		return runVerify(client, args[1:])
	case "help", "-h", "--help":
		return printUsage()
	default:
		return fmt.Errorf("unknown subcommand: %s\n\nRun 'scenario-to-cloud release help' for usage", args[0])
	}
}

// usageLine is the release group's one-line usage.
const usageLine = "scenario-to-cloud release <command> [arguments]"

const usageText = `Usage: ` + usageLine + `

Commands:
  build <manifest.json>       Build (or return the identical existing) immutable release
  get <release-digest>        Read one stored release identity
  verify <release-digest>     Re-run every trust check without writing

A release is the artifact set the reviewed candidate update promotes:
'deployment update preview --release-digest <digest> --source-revision <commit>'.
Pass --source-revision to build to make the release revision-pinned, which is
the only way to record a clean (not dirty) source. Without it the build reads
the API host's working tree in place and records source.dirty when it differs
from the checked-out commit.

Build options:
  --source-revision COMMIT    Pin the source: build from a clean isolated checkout of this commit
  --scenario ID               Scenario id (with --source-revision; defaults to the manifest's)
  --closure-digest DIGEST     Bind this closure digest instead of resolving it from the pinned source
  --goos OS --goarch ARCH     Target platform (default: the server's deployment platform)
  --trust-mode MODE           development-local or production (default: the server's policy)
  --verify-reproducible       Build twice and confirm identical native CLI bytes
  --json                      Emit the proto JSON

A pinned build resolves its cloud manifest and closure from the immutable
checkout, so no manifest or closure override is sent. A build compiles the
native control plane and every runtime scenario's Go components, so it is
bounded by its own longer request timeout.

Run 'scenario-to-cloud release <command> -h' for command-specific options.`

// UsageText returns the release group's command reference without the leading
// usage line, so the registry can print it under its own Usage line.
func UsageText() string {
	return strings.TrimLeft(strings.TrimPrefix(usageText, "Usage: "+usageLine+"\n"), "\n")
}

// UsageLine returns the release group's one-line usage.
func UsageLine() string { return usageLine }

func printUsage() error {
	fmt.Print(usageText)
	return nil
}

func runBuild(client *Client, args []string) error {
	fs := flag.NewFlagSet("release build", flag.ContinueOnError)
	sourceRevision := fs.String("source-revision", "", "Pinned source commit: builds from a clean isolated checkout of exactly this commit")
	scenarioID := fs.String("scenario", "", "Scenario id (required with --source-revision; defaults to the manifest's scenario)")
	closureDigest := fs.String("closure-digest", "", "Closure digest to bind; the server resolves it from the pinned source when omitted")
	goos := fs.String("goos", "", "Target OS (default: the server's deployment platform)")
	goarch := fs.String("goarch", "", "Target architecture (default: the server's deployment platform)")
	trustMode := fs.String("trust-mode", "", "Artifact trust mode: development-local or production (default: the server's policy)")
	verifyReproducible := fs.Bool("verify-reproducible", false, "Build twice and confirm identical native CLI bytes")
	jsonOutput := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	pinned := strings.TrimSpace(*sourceRevision) != ""
	if fs.NArg() > 1 || (!pinned && fs.NArg() != 1) {
		return fmt.Errorf("usage: scenario-to-cloud release build <manifest.json> | scenario-to-cloud release build [manifest.json] --source-revision <commit> [--scenario <id>]")
	}
	var manifest map[string]any
	if fs.NArg() == 1 {
		read, err := internalmanifest.ReadJSONFile(fs.Arg(0))
		if err != nil {
			return err
		}
		manifest = read
	}
	request := BuildRequest{
		SourceCommit:       strings.TrimSpace(*sourceRevision),
		ScenarioID:         strings.TrimSpace(*scenarioID),
		ClosureDigest:      strings.TrimSpace(*closureDigest),
		GOOS:               strings.TrimSpace(*goos),
		GOARCH:             strings.TrimSpace(*goarch),
		TrustMode:          strings.TrimSpace(*trustMode),
		VerifyReproducible: *verifyReproducible,
	}
	if request.ScenarioID == "" {
		request.ScenarioID = manifestScenarioID(manifest)
	}
	if pinned {
		// A pinned build resolves its manifest and closure from the immutable
		// checkout, so the server refuses a workspace manifest or closure
		// override. The manifest file is read only to learn the scenario.
		if request.ScenarioID == "" {
			return fmt.Errorf("--scenario is required with --source-revision when no manifest file names the scenario")
		}
	} else {
		fmt.Println("warning: no --source-revision; the release is built from the API host's working tree in place and records source.dirty when the tree differs from the checked-out commit")
		request.Manifest = manifest
	}
	response, err := client.Build(context.Background(), request)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return protoout.Print(response)
	}
	printRelease(response.GetRelease())
	return nil
}

func runGet(client *Client, args []string) error {
	fs := flag.NewFlagSet("release get", flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: scenario-to-cloud release get <release-digest>")
	}
	response, err := client.Get(context.Background(), fs.Arg(0))
	if err != nil {
		return err
	}
	if *jsonOutput {
		return protoout.Print(response)
	}
	printRelease(response.GetRelease())
	return nil
}

func runVerify(client *Client, args []string) error {
	fs := flag.NewFlagSet("release verify", flag.ContinueOnError)
	trustMode := fs.String("trust-mode", "", "Trust mode to verify under (default: the release's recorded policy)")
	goos := fs.String("goos", "", "Also assert the native control plane targets this OS")
	goarch := fs.String("goarch", "", "Also assert the native control plane targets this architecture")
	jsonOutput := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: scenario-to-cloud release verify <release-digest>")
	}
	response, err := client.Verify(context.Background(), fs.Arg(0), VerifyRequest{
		TrustMode: strings.TrimSpace(*trustMode),
		GOOS:      strings.TrimSpace(*goos),
		GOARCH:    strings.TrimSpace(*goarch),
	})
	if err != nil {
		return err
	}
	if *jsonOutput {
		return protoout.Print(response)
	}
	fmt.Printf("release:  %s\n", response.GetReleaseDigest())
	fmt.Printf("verified: %t  policy: %s  trust mode: %s\n", response.GetVerified(), response.GetPolicy(), response.GetTrustMode())
	if signer := response.GetSignerKeyId(); signer != "" {
		fmt.Printf("signer:   %s\n", signer)
	}
	for _, check := range response.GetChecks() {
		line := fmt.Sprintf("  %-18s %s", check.GetId(), check.GetStatus())
		if code := check.GetCode(); code != "" {
			line += "  " + code
		}
		fmt.Println(line)
	}
	if !response.GetVerified() {
		return fmt.Errorf("release %s did not pass verification", response.GetReleaseDigest())
	}
	return nil
}

func printRelease(rel *releasesv1.Release) {
	if rel == nil {
		fmt.Println("the server returned no release identity")
		return
	}
	source, bundle, configuration := rel.GetInputs().GetSource(), rel.GetInputs().GetBundle(), rel.GetInputs().GetConfiguration()
	provenance, native := rel.GetInputs().GetProvenance(), rel.GetInputs().GetNativeCli()
	fmt.Printf("release digest:       %s\n", rel.GetReleaseDigest())
	fmt.Printf("complete:             %t\n", rel.GetComplete())
	fmt.Printf("source commit:        %s\n", orUnknown(source.GetCommit()))
	fmt.Printf("source snapshot:      %s\n", orUnknown(source.GetSnapshot()))
	fmt.Printf("source dirty:         %t", source.GetDirty())
	if source.GetDirty() {
		fmt.Printf(" (%d path(s) differ from the commit; this release is not a clean revision)", source.GetDirtyPaths())
	}
	fmt.Println()
	fmt.Printf("bundle sha256:        %s (%d bytes)\n", bundle.GetSha256(), bundle.GetSizeBytes())
	fmt.Printf("closure digest:       %s\n", rel.GetManifest().GetClosureDigest())
	fmt.Printf("configuration digest: %s\n", configuration.GetDigest())
	fmt.Printf("native cli:           %s/%s %s\n", native.GetGoos(), native.GetGoarch(), native.GetSha256())
	fmt.Printf("provenance:           %s (%s)\n", orUnknown(provenance.GetPolicy()), orUnknown(provenance.GetTrustMode()))
	fmt.Printf("dir:                  %s\n", rel.GetDir())
	for _, limitation := range rel.GetInputs().GetLimitations() {
		fmt.Printf("limitation:           %s\n", limitation)
	}
	fmt.Printf("\nreview and promote it with:\n  scenario-to-cloud deployment update preview <selector> --release-digest %s --source-revision %s\n", rel.GetReleaseDigest(), source.GetCommit())
}

func manifestScenarioID(manifest map[string]any) string {
	scenario, ok := manifest["scenario"].(map[string]any)
	if !ok {
		return ""
	}
	id, _ := scenario["id"].(string)
	return strings.TrimSpace(id)
}

func orUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unset)"
	}
	return value
}
