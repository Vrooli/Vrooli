//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktoprelease"
)

func verifyPanEnrollment(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("verify-pan-enrollment", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var input desktoprelease.PanEnrollmentSelection
	flags.StringVar(&input.ReleaseID, "release-id", "", "Exact release-owner selection ID")
	flags.StringVar(&input.Version, "version", "", "Selected release version")
	flags.StringVar(&input.Channel, "channel", "", "Selected release channel")
	flags.StringVar(&input.Architecture, "architecture", "", "Selected target architecture (x64 or arm64)")
	flags.StringVar(&input.AppImage, "appimage", "", "Absolute path to the exact Pan AppImage")
	flags.StringVar(&input.Signature, "signature", "", "Absolute path to its detached GPG signature")
	flags.StringVar(&input.MetadataPath, "linux-metadata", "", "Absolute path to Linux update metadata")
	flags.StringVar(&input.TrustedKeyring, "keyring", "", "Trusted public keyring from installer policy")
	flags.StringVar(&input.SigningFingerprint, "fingerprint", "", "Independent release signer fingerprint")
	flags.StringVar(&input.SHA512, "sha512", "", "Artifact digest from the independent owner selection")
	flags.BoolVar(&input.Installed, "installed", false, "Require the protected system-installed image")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	receipt, err := input.Verify(ctx)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(receipt)
}
