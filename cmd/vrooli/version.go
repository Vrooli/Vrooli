package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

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
func writeStandaloneVersion(args []string, stdin io.Reader, stdout, stderr io.Writer) (bool, int) {
	if len(args) == 2 && (args[0] == "version" || args[0] == "--version") && args[1] == "--state-format" {
		return writeStateFormat(stdout, stderr)
	}
	if len(args) >= 2 && args[0] == "version" && args[1] == "--check-source" {
		return true, checkSource(args[2:], stdin, stdout, stderr)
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

// sourceFilesFlag makes the check read the files one computer sent to another
// from stdin, NUL-separated, and judge the executable against those alone. A
// computer that was given a source tree holds work of its own beside it — a
// file its setup generated, a stale artifact of an older version — and this
// program was not built from that work. The computer that sent the tree names
// what it sent; Bridge sends this flag with the same list it delivered.
const sourceFilesFlag = "--source-files-stdin"

// checkSource says whether this program was built from exactly the files in
// Vrooli's folder. A rehearsal can additionally pin the CLI source fingerprint.
// The staged build must then match both the reviewed code and today's checkout.
// With sourceFilesFlag the check is made against the files named on stdin
// instead of everything the folder holds.
func checkSource(pins []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var wanted []string
	readSent := false
	for _, pin := range pins {
		if pin == sourceFilesFlag {
			readSent = true
			continue
		}
		wanted = append(wanted, pin)
	}
	if len(wanted) > 1 {
		fmt.Fprintln(stderr, "Usage: vrooli version --check-source [SHA256] ["+sourceFilesFlag+"]")
		return 1
	}
	var sent []string
	if readSent {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintln(stderr, "Read the sent file list:", err)
			return 1
		}
		sent = splitNULList(raw)
		if len(sent) == 0 {
			fmt.Fprintln(stderr, "The sent file list is empty; refusing to judge the whole folder instead.")
			return 1
		}
	}
	if len(wanted) == 1 {
		expected, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", wanted[0])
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
	same, missing, err := checkSourceMatch(root, sent)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if !same {
		_, _ = fmt.Fprintf(stdout, "The checkout at %s differs from CLI source %s.\n", root, buildinfo.Fingerprint)
		if len(missing) > 0 {
			_, _ = fmt.Fprintf(stdout, "Files that were sent and are not there: %s\n", strings.Join(missing, ", "))
		}
		return otherSourceExitCode
	}
	_, _ = fmt.Fprintf(stdout, "Verified CLI source %s in %s.\n", buildinfo.Fingerprint, root)
	return 0
}

// checkSourceMatch compares this executable with the files in root: only the
// sent files when a sender named them, everything the folder holds otherwise.
func checkSourceMatch(root string, sent []string) (same bool, missing []string, err error) {
	if len(sent) == 0 {
		together, err := buildinfo.BuiltFrom(root)
		return together, nil, err
	}
	return buildinfo.BuiltFromFiles(root, sent)
}

// splitNULList reads a NUL-separated list of relative paths, as the sender
// writes it.
func splitNULList(raw []byte) []string {
	var list []string
	for _, item := range strings.Split(string(raw), "\x00") {
		if item != "" {
			list = append(list, item)
		}
	}
	return list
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
