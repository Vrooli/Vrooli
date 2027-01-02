// Command vrooli-app-check checks unsigned desktop apps on a native release
// worker. It cannot sign, install or distribute an app.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/apppackage"
)

func main() {
	if len(os.Args) == 1 {
		if code, guest := apppackage.WindowsGuest(); guest {
			os.Exit(code)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := execute(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string) error {
	mode := "check"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mode, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("vrooli-app-check "+mode, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Qualified stages use identity, prepare, run and accept. Use --stage alone for a local check.")
		fmt.Fprintln(fs.Output(), "worker-preflight is a read-only, rerunnable check of developer-only Windows release worker prerequisites.")
		fmt.Fprintln(fs.Output(), "A trusted private catalog can be extracted with prepare-from-private-desktop-catalog and reassembled after accept with reassemble-private-desktop-catalog.")
		fmt.Fprintln(fs.Output(), "compare-desktop-catalogs is a read-only release gate between two caller-pinned desktop catalogs; it never authorizes transfer.")
		fmt.Fprintln(fs.Output(), "Usage: vrooli-app-check "+mode+" [options]")
		fs.PrintDefaults()
	}
	var stages []string
	var worker, workerHash, request, requestHash, result, resultHash, out, cli, catalog, layoutSHA string
	var fromCatalog, fromLayoutSHA, toCatalog, toLayoutSHA string
	if mode == "prepare" || mode == "accept" || mode == "check" || mode == "reassemble-private-desktop-catalog" {
		fs.Func("stage", "absolute unsigned stage directory. Repeat in the same order for each app", func(v string) error { stages = append(stages, v); return nil })
	}
	if mode == "identity" || mode == "run" || mode == "check" || mode == "worker-preflight" {
		fs.StringVar(&cli, "windows-sandbox", "", "absolute Microsoft wsb.exe on a prepared Windows 11 worker. worker-preflight verifies trust without opening a session")
	}
	if mode == "identity" || mode == "prepare" || mode == "run" || mode == "prepare-from-private-desktop-catalog" || mode == "reassemble-private-desktop-catalog" {
		fs.StringVar(&out, "out", "", "absolute new output file (prepare and private catalog modes create a directory instead)")
	}
	if mode == "prepare" {
		fs.StringVar(&worker, "identity", "", "approved worker identity file")
		fs.StringVar(&workerHash, "identity-sha256", "", "identity digest from the trusted release worker")
	}
	if mode == "run" || mode == "accept" || mode == "reassemble-private-desktop-catalog" {
		fs.StringVar(&request, "handoff", "", "absolute handoff directory from prepare")
		fs.StringVar(&requestHash, "request-sha256", "", "independently reviewed request digest")
	}
	if mode == "accept" || mode == "reassemble-private-desktop-catalog" {
		fs.StringVar(&result, "result", "", "absolute result file from run")
		fs.StringVar(&resultHash, "result-sha256", "", "result digest from the trusted release worker")
	}
	if mode == "prepare-from-private-desktop-catalog" || mode == "reassemble-private-desktop-catalog" {
		fs.StringVar(&catalog, "catalog", "", "absolute trusted private desktop catalog directory")
		fs.StringVar(&layoutSHA, "layout-sha256", "", "trusted layout SHA-256 from the reviewed catalog build")
	}
	if mode == "compare-desktop-catalogs" {
		fs.StringVar(&fromCatalog, "from-catalog", "", "absolute installed desktop catalog directory")
		fs.StringVar(&fromLayoutSHA, "from-layout-sha256", "", "caller-pinned installed layout SHA-256")
		fs.StringVar(&toCatalog, "to-catalog", "", "absolute candidate desktop catalog directory")
		fs.StringVar(&toLayoutSHA, "to-layout-sha256", "", "caller-pinned candidate layout SHA-256")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	say := func(name string, value any) error {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{name: value})
	}
	switch mode {
	case "identity":
		digest, err := apppackage.DescribeDesktopWorker(ctx, cli, out)
		if err != nil {
			return err
		}
		return say("identity_sha256", digest)
	case "prepare":
		digest, err := apppackage.PrepareDesktopHandoff(ctx, stages, worker, workerHash, out)
		if err != nil {
			return err
		}
		return say("request_sha256", digest)
	case "run":
		digest, err := apppackage.RunDesktopHandoff(ctx, request, requestHash, cli, out)
		if err != nil {
			return err
		}
		return say("result_sha256", digest)
	case "accept":
		if err := apppackage.AcceptDesktopHandoff(ctx, request, requestHash, result, resultHash, stages); err != nil {
			return err
		}
		return say("accepted", len(stages))
	case "check":
		if len(stages) != 1 {
			fs.Usage()
			return errors.New("supply one --stage")
		}
		child, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		result, err := apppackage.CheckDesktopStage(child, stages[0], cli)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			return err
		}
		if !result.Started {
			return errors.New("this package is not qualified")
		}
		return nil
	case "worker-preflight":
		plan, err := apppackage.WindowsReleaseWorkerPreflight(ctx, cli)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(plan)
	case "prepare-from-private-desktop-catalog":
		result, err := apppackage.PreparePrivateDesktopCatalog(ctx, catalog, layoutSHA, out)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "reassemble-private-desktop-catalog":
		assembled, err := apppackage.ReassemblePrivateDesktopCatalog(ctx, catalog, layoutSHA, request, requestHash, result, resultHash, stages, out)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(assembled)
	case "compare-desktop-catalogs":
		comparison, err := apppackage.CompareDesktopCatalogs(ctx, apppackage.CompareDesktopCatalogsRequest{
			From: apppackage.DesktopCatalogInput{Catalog: fromCatalog, LayoutSHA256: fromLayoutSHA},
			To:   apppackage.DesktopCatalogInput{Catalog: toCatalog, LayoutSHA256: toLayoutSHA},
		})
		if encodeErr := json.NewEncoder(os.Stdout).Encode(comparison); encodeErr != nil {
			return encodeErr
		}
		return err
	default:
		return errors.New("choose identity, prepare, run, accept, worker-preflight, prepare-from-private-desktop-catalog, reassemble-private-desktop-catalog or compare-desktop-catalogs")
	}
}
