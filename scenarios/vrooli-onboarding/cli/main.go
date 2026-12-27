package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(runExitCode(os.Args[1:], os.Stderr))
}

func runMain(args []string) error {
	app, err := NewApp()
	if err != nil {
		return err
	}
	return app.Run(args)
}

// runExitCode reports how it ended, and always says why: a command that only
// vanishes looks the same as one that worked.
func runExitCode(args []string, stderr io.Writer) int {
	err := runMain(args)
	if err == nil {
		return 0
	}
	if stderr != nil {
		_, _ = fmt.Fprintf(stderr, "Error: %v\n", err)
	}
	if coded, ok := err.(interface{ ExitCode() int }); ok {
		return coded.ExitCode()
	}
	return 1
}
