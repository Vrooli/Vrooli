package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/vrooli/vrooli/resources/android-sdk/cli/internal/androidsdk"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := androidsdk.Run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "android-sdk failed:", err)
		os.Exit(androidsdk.ExitCode(err))
	}
}
