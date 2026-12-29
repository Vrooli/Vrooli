package main

import (
	"encoding/json"
	"fmt"
	"io"

	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/vroolicli"
)

func rootVersionInfo() vroolicli.VersionInfo {
	return vroolicli.VersionInfo{
		CLIVersion: cliVersion, PlatformVersion: vrooliVersion, BuildIdentity: buildinfo.Fingerprint,
		ContractDigests: func() (string, string) {
			home, _ := buildinfo.RuntimeHomeSnapshotDigest()
			return home, runtimeapp.NativeStateFormatDigest()
		},
	}
}

// Basic version probes must not repair PATH shims, register sessions, open
// command logs or initialize host state before an artifact is admitted.
func writeStandaloneVersion(args []string, stdout, stderr io.Writer) (bool, int) {
	if len(args) == 2 && (args[0] == "version" || args[0] == "--version") && args[1] == "--state-format" {
		return writeStateFormat(stdout, stderr)
	}
	if len(args) >= 2 && args[0] == "version" && args[1] == "--check-source" {
		return true, checkSource(args[2:], stdout, stderr)
	}
	query, jsonOut := false, false
	if len(args) == 1 {
		query = args[0] == "version" || args[0] == "--version"
	}
	if len(args) == 2 {
		query = (args[0] == "version" || args[0] == "--version") && args[1] == "--json" || args[0] == "--json" && (args[1] == "version" || args[1] == "--version")
		jsonOut = query
	}
	if !query {
		return false, 0
	}
	root, _ := resolveSourceRootFn()
	if err := vroolicli.WriteVersion(stdout, root, rootcli.GlobalOptions{JSON: jsonOut}, rootVersionInfo()); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	return true, 0
}

// otherSourceExitCode is the answer "no" of version --check-source.
const otherSourceExitCode = 3

// checkSource says whether this program was built from exactly the files in
// Vrooli's folder. A rehearsal can additionally pin the CLI source fingerprint.
// The staged build must then match both the reviewed code and today's checkout.
func checkSource(pins []string, stdout, stderr io.Writer) int {
	if len(pins) > 1 {
		fmt.Fprintln(stderr, "Usage: vrooli version --check-source [SHA256]")
		return 1
	}
	if len(pins) == 1 {
		expected, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", pins[0])
		if err != nil {
			fmt.Fprintln(stderr, "Invalid expected CLI source fingerprint:", err)
			return 1
		}
		if buildinfo.Fingerprint != expected.Fingerprint() {
			fmt.Fprintf(stderr, "The CLI build differs from the reviewed source. Expected %s, got %s.\n", expected.Fingerprint(), buildinfo.Fingerprint)
			return otherSourceExitCode
		}
	}
	root, err := resolveSourceRootFn()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	same, err := buildinfo.BuiltFrom(root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if !same {
		_, _ = fmt.Fprintf(stdout, "The checkout at %s differs from CLI source %s.\n", root, buildinfo.Fingerprint)
		return otherSourceExitCode
	}
	_, _ = fmt.Fprintf(stdout, "Verified CLI source %s in %s.\n", buildinfo.Fingerprint, root)
	return 0
}

// writeStateFormat prints this executable's versioned compatibility manifest.
// Admission prefers it over the identity manifest when both images report one.
func writeStateFormat(stdout, stderr io.Writer) (bool, int) {
	manifest, err := runtimeapp.NativeStateFormatManifest()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "persistent-state format is unqualified:", err)
		return true, 1
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return true, 1
	}
	if _, err := stdout.Write(append(data, '\n')); err != nil {
		return true, 1
	}
	return true, 0
}
