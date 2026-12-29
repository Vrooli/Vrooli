// Command desktop-catalog stages or independently verifies a desktop catalog.
// It never signs, executes, publishes or downloads anything.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/applist"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "stage" && args[0] != "check") {
		return errors.New("usage: desktop-catalog stage|check --catalog DIR --os OS --arch ARCH [options]")
	}
	var r applist.DesktopStage
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.StringVar(&r.Out, "catalog", "", "catalog directory")
	flags.StringVar(&r.OS, "os", "", "target OS")
	flags.StringVar(&r.Arch, "arch", "", "target architecture")
	var pin string
	if args[0] == "stage" {
		flags.StringVar(&r.Root, "root", ".", "checkout with public release key")
		flags.StringVar(&r.SignedList, "list", "", "signed app-list JSON")
		flags.Func("package", "directory with signed package and start evidence (repeatable)", func(dir string) error {
			r.Packages = append(r.Packages, dir)
			return nil
		})
	} else {
		flags.StringVar(&pin, "sha256", "", "expected layout SHA-256 from the build")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || r.Out == "" || r.OS == "" || r.Arch == "" {
		return errors.New("an explicit catalog, OS and architecture are required")
	}
	var err error
	if r.Out, err = filepath.Abs(r.Out); err != nil {
		return err
	}
	if args[0] == "stage" {
		if r.Root, err = filepath.Abs(r.Root); err != nil {
			return err
		}
		if pin, err = applist.StageDesktop(ctx, r); err != nil {
			return err
		}
	}
	checked, err := applist.CheckDesktop(ctx, r.Out, pin, r.OS, r.Arch)
	if err != nil {
		return err
	}
	included, qualified := 0, 0
	for _, app := range checked.List.GetApps() {
		for _, pkg := range app.GetPackages() {
			if checked.Included(pkg.GetSha256()) {
				included++
				if checked.Qualified(pkg.GetSha256()) {
					qualified++
				}
			}
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"sha256": pin, "os": r.OS, "arch": r.Arch,
		"private_test": checked.Private, "listed": len(checked.List.GetApps()), "included": included, "started": qualified})
}
