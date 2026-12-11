package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

const usage = `Usage: resource-roblox-studio <command>

  install           Adopt an existing managed installation or run the Roblox installer
  uninstall         Remove owned desktop shortcuts and preserve the Wine prefix
  preflight         Check Wine and the current desktop session
  start             Open Studio on the current desktop
  open <place>      Launch Studio with a local .rbxl or .rbxlx place
  stop              Request a graceful close of Studio
  restart           Close and reopen Studio
  status [--json]   Show installation and window status
  health            Fail unless Studio is open and healthy on the current desktop
  version           Show the installed Studio build
  logs [--lines N]  Show recent Wine and Studio output
  mcp               Run the bundled Studio MCP server over stdio
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "roblox-studio:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	return runWithStudio(args, openStudio)
}

func runWithStudio(args []string, loadStudio func() (studio, error)) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Print(usage)
		return nil
	}
	if args[0] == "--version" {
		fmt.Printf("resource-roblox-studio (%s, %s, %s)\n", buildFingerprint, buildTimestamp, buildSourceRoot)
		return nil
	}
	studio, err := loadStudio()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var jsonMode bool
	var lines int
	switch args[0] {
	case "status":
		flags.BoolVar(&jsonMode, "json", false, "print machine-readable status")
	case "logs":
		flags.IntVar(&lines, "lines", 40, "number of lines per log")
		flags.IntVar(&lines, "tail", 40, "number of lines per log")
	case "auth", "health", "install", "uninstall", "preflight", "start", "open", "stop", "restart", "version", "mcp":
	default:
		return fmt.Errorf("unknown command %q (see --help)", args[0])
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if args[0] == "auth" {
		if flags.NArg() != 1 {
			return errors.New("expected one Roblox Studio authentication callback URI")
		}
		return studio.auth(flags.Arg(0))
	}
	if args[0] == "open" {
		if flags.NArg() != 1 {
			return errors.New("usage: resource-roblox-studio open <place.rbxlx|place.rbxl>")
		}
		return studio.lock(func() error { return studio.openPlace(flags.Arg(0)) })
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	switch args[0] {
	case "status":
		state := studio.status()
		if jsonMode {
			return json.NewEncoder(os.Stdout).Encode(state)
		}
		fmt.Println(state.Message)
		fmt.Println("Wine prefix", state.Prefix)
		return nil
	case "health":
		return requireHealthyStatus(studio.status())
	case "version":
		exe, err := studio.executable("RobloxStudioBeta.exe")
		if err != nil {
			return err
		}
		fmt.Println(exe.build)
		return nil
	case "logs":
		return studio.logs(lines)
	case "preflight":
		if err := studio.preflight(); err != nil {
			return err
		}
		fmt.Println("Wine can access the current X11 desktop")
		return nil
	case "mcp":
		return studio.mcp()
	case "install":
		return studio.lock(func() error {
			if err := studio.install(); err != nil {
				return err
			}
			return registerDesktop()
		})
	case "uninstall":
		return studio.lock(unregisterDesktop)
	case "start":
		return studio.lock(studio.start)
	case "stop":
		return studio.lock(studio.stop)
	case "restart":
		return studio.lock(func() error {
			if err := studio.stop(); err != nil {
				return err
			}
			return studio.start()
		})
	}
	return fmt.Errorf("unhandled command %q", args[0])
}
