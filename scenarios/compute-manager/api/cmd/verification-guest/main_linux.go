//go:build amd64 && compute_qualification

// Command verification-guest is the offline single-guest qualification.
// It is excluded from normal Compute Manager builds.
package main

import (
	"compute-manager/internal/provider/localqemu"
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	var err error
	switch {
	case len(os.Args) == 2 && os.Args[1] == "--admission":
		err = localqemu.AdmitVerificationGuest(ctx, os.Stdin, os.Stdout)
	case len(os.Args) == 1:
		err = localqemu.QualifyVerificationGuest(ctx)
	default:
		err = fmt.Errorf("use make verification-guest")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
