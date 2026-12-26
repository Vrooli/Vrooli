//go:build e2e

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/boottest"
)

// Browsing on an empty computer must never install the Python runtime. The
// test provides a harmless uv executable that records any attempted command.
func TestE2E_BinaryBootsAndServesHealth(t *testing.T) {
	home := t.TempDir()
	marker := filepath.Join(home, "runtime-request")
	if err := os.WriteFile(filepath.Join(home, "uv"), []byte("#!/bin/sh\ntouch \"$VROOLI_HOME/runtime-request\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	boottest.Run(t, boottest.Config{Service: "image-tools-api", Variant: fmt.Sprintf("boot%d", os.Getpid()),
		Env: []string{"VROOLI_HOME=" + home, "PATH=" + home + string(os.PathListSeparator) + os.Getenv("PATH")},
		AfterHealthy: func(context.Context, string) error {
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				return fmt.Errorf("started a multi-gigabyte runtime install before any request")
			}
			return nil
		},
	})
}
