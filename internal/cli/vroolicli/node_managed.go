package vroolicli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/nodebootstrap"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

type runtimeFlags map[string]string

func (f runtimeFlags) consume(arg string, next func(name string) (string, error)) (bool, error) {
	name, _, inline := strings.Cut(arg, "=")
	switch name {
	case "--review-runtime", "--repair-runtime", "--runtime-target", "--release-tag", "--runtime-files", "--reviewed-sha256":
	default:
		return false, nil
	}
	if _, ok := f[name]; ok {
		return true, clipolicy.UsageErrorf("node install-release", "duplicate %s", name)
	}
	if name == "--review-runtime" || name == "--repair-runtime" {
		if inline {
			return true, clipolicy.UsageErrorf("node install-release", "%s takes no value", name)
		}
		f[name] = "true"
		return true, nil
	}
	value, err := next(name)
	if err != nil {
		return true, err
	}
	if strings.TrimSpace(value) == "" {
		return true, clipolicy.UsageErrorf("node install-release", "missing value for %s", name)
	}
	f[name] = value
	return true, nil
}

func (f runtimeFlags) apply(o *releaseinstall.Options) error {
	if len(f) == 0 {
		return nil
	}
	goos, arch, _ := strings.Cut(f["--runtime-target"], "/")
	r := &releaseinstall.RuntimeSelection{
		Target: publicbundle.Target{OS: goos, Arch: arch}, Version: f["--release-tag"], Files: f["--runtime-files"],
		ReviewOnly: f["--review-runtime"] != "", ReviewedSHA256: f["--reviewed-sha256"],
		Repair: f["--repair-runtime"] != "",
	}
	if !publicbundle.RuntimeTarget(r.Target) || r.Version == "" || r.ReviewOnly == (r.ReviewedSHA256 != "") {
		return clipolicy.UsageErrorf("node install-release", "choose --runtime-target windows/amd64 and --release-tag vX.Y.Z with either --review-runtime or --reviewed-sha256")
	}
	o.Runtime = r
	o.InstallSource = false
	o.NoPathUpdate = true
	if o.Profile == "" {
		o.Profile = setupcontract.ProfileMinimal
	}
	return nil
}

func writeRuntimeResult(ctx *AppContext, result releaseinstall.Result, installed bool) error {
	return json.NewEncoder(ctx.Stdout).Encode(struct {
		Installed bool                        `json:"installed"`
		Plan      *releaseinstall.RuntimePlan `json:"plan,omitempty"`
		Binary    string                      `json:"binary_path,omitempty"`
	}{installed, result.Plan, result.BinaryPath})
}

func (app *App) runNodeRecoverRuntime(ctx *AppContext, args []string) error {
	const usage = "vrooli node recover-runtime --from CURRENT_MANIFEST_SHA256 --to PREVIOUS_MANIFEST_SHA256"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(ctx.Stdout, usage)
		return err
	}
	flags := flag.NewFlagSet("node recover-runtime", flag.ContinueOnError)
	flags.SetOutput(ctx.Stderr)
	from := flags.String("from", "", "active release manifest digest")
	to := flags.String("to", "", "retained predecessor manifest digest")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *from == "" || *to == "" {
		return clipolicy.UsageErrorf("node recover-runtime", "%s", usage)
	}
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	result, err := releaseinstall.RecoverRuntime(ctx.OperationContext(), home, *from, *to)
	if err != nil {
		return err
	}
	return writeRuntimeResult(ctx, result, true)
}

func (app *App) runNodeDisconnect(ctx *AppContext, args []string) error {
	if !ctx.managed {
		return errors.New("use the active installed Windows connection to review its Bridge task")
	}
	var approval string
	if len(args) > 0 {
		const flagName = "--reviewed-sha256"
		switch {
		case len(args) == 1 && strings.HasPrefix(args[0], flagName+"="):
			approval = strings.TrimPrefix(args[0], flagName+"=")
		case len(args) == 2 && args[0] == flagName:
			approval = args[1]
		}
		if len(approval) != sha256.Size*2 || strings.ToLower(approval) != approval {
			return clipolicy.UsageErrorf("node disconnect", "use vrooli node disconnect [--reviewed-sha256 SHA256] with the exact reviewed digest")
		}
		if _, err := hex.DecodeString(approval); err != nil {
			return clipolicy.UsageErrorf("node disconnect", "expected the reviewed SHA256 in lowercase hexadecimal")
		}
		if err := requireLocalPerson("remove its Bridge task"); err != nil {
			return err
		}
	}
	result, err := nodebootstrap.DisconnectManaged(ctx.OperationContext(), app.nodeRuntime(ctx), approval)
	if err != nil {
		return err
	}
	return json.NewEncoder(ctx.Stdout).Encode(result)
}
