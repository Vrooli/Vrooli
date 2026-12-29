// Command vrooli-shim keeps a native bin/vrooli entry point for bundled
// services. The supervisor binary owns both the manifest and CLI semantics.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Set at build time by the same platform resolver that stages the supervisor.
var runtimeExecutable string

func main() {
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil || !filepath.IsLocal(runtimeExecutable) {
		fmt.Fprintln(os.Stderr, "cannot locate the bundled runtime")
		os.Exit(1)
	}
	runtime := filepath.Join(filepath.Dir(program), "..", filepath.FromSlash(runtimeExecutable))
	// #nosec G204 G702 -- fixed build-time relative path under the bundle, no shell.
	cmd := exec.Command(runtime, append([]string{"cli"}, os.Args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "cannot start the bundled CLI:", err)
		os.Exit(1)
	}
}
