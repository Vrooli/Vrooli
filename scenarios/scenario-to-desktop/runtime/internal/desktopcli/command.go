// Package desktopcli answers commands in the launched desktop binary using
// the same bundle and live authority as the supervisor.
package desktopcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	access "github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/peerrecord"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/config"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/internal/controlcli"
	runtimemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/peerlookup"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/toolprofiles"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type bundleInfo = runtimemanifest.Manifest

// Run dispatches bin/vrooli commands. Offline operations do not need a
// supervisor, and run before the local IPC lookup.
func Run(args []string) {
	bundleRoot, err := locateBundleRoot()
	if err != nil {
		fail(err)
	}
	manifest, err := loadBundle(filepath.Join(bundleRoot, "bundle.json"))
	if err != nil {
		fail(err)
	}
	if handled, err := runOfflineToolProfile(args, bundleRoot, manifest, os.Stdout); handled {
		if err != nil {
			fail(err)
		}
		return
	}
	if handled, err := runPeerScenarioPort(args, manifest, os.Stdout); handled {
		if err != nil {
			fail(err)
		}
		return
	}
	if len(args) == 0 {
		fail(errors.New("usage: vrooli <command> [args...]"))
	}
	port, tokenPath, err := resolveEndpoint(manifest)
	if err != nil {
		fail(err)
	}
	if len(args) >= 2 && args[0] == "scenario" && args[1] == "port" {
		if err := writeLocalPort(manifest, args[2:], port, tokenPath, os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	controlcli.RunLocal(args, port, tokenPath)
}

func locateBundleRoot() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve runtime executable: %w", err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("resolve runtime executable path: %w", err)
	}
	return filepath.Abs(filepath.Join(filepath.Dir(executable), "..", ".."))
}

func loadBundle(path string) (*bundleInfo, error) {
	// The caller derives path from the supervisor's bundle root and appends the
	// fixed bundle manifest name; this is not an arbitrary user file import.
	// #nosec G304 -- the bundle manifest is fixed relative to the verified executable root.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read bundle manifest: %w", err)
	}
	var manifest bundleInfo
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("parse bundle manifest: %w", err)
	}
	if strings.TrimSpace(manifest.App.Name) == "" {
		return nil, errors.New("bundle manifest has no app name")
	}
	if err := resourcedeployment.ValidateToolProfiles(manifest.ToolProfiles); err != nil {
		return nil, fmt.Errorf("validate bundle tool profiles: %w", err)
	}
	return &manifest, nil
}

func runOfflineToolProfile(args []string, bundleRoot string, bundle *bundleInfo, output io.Writer) (bool, error) {
	return runOfflineToolProfileWithResolver(args, bundleRoot, bundle, output, toolprofiles.Resolve)
}

const rendererProfileQueryTimeout = 20 * time.Second

func runOfflineToolProfileWithResolver(args []string, bundleRoot string, bundle *bundleInfo, output io.Writer, resolve func(context.Context, string, string, []resourcedeployment.ToolProfilePackage) (proto.Message, error)) (bool, error) {
	if len(args) == 0 || args[0] != "host" {
		return false, nil
	}
	if len(args) < 2 || args[1] != "renderer-profile" {
		return false, nil
	}
	if len(args) != 4 || args[3] != "--json" {
		return true, errors.New("usage: vrooli host renderer-profile <blender|ffmpeg-video> --json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), rendererProfileQueryTimeout)
	defer cancel()
	profile, err := resolve(ctx, bundleRoot, args[2], bundle.ToolProfiles)
	if err != nil {
		return true, err
	}
	data, err := protojson.Marshal(profile)
	if err != nil {
		return true, fmt.Errorf("encode renderer profile: %w", err)
	}
	if _, err := output.Write(append(data, '\n')); err != nil {
		return true, fmt.Errorf("write renderer profile: %w", err)
	}
	return true, nil
}

func resolveAppData(appName string) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(base, config.SanitizeAppName(appName)), nil
}

func resolvePort(appData string, manifestPort int) (int, error) {
	// appData is the explicitly selected runtime state directory, and the
	// relative filename is fixed to the supervisor's IPC metadata file.
	// #nosec G304 -- this intentionally reads only the fixed IPC port file under appData.
	data, err := os.ReadFile(filepath.Join(appData, "runtime", "ipc_port"))
	if err == nil {
		port, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
		if parseErr == nil && port > 0 && port <= 65535 {
			return port, nil
		}
	}
	if manifestPort > 0 && manifestPort <= 65535 {
		return manifestPort, nil
	}
	return 0, fmt.Errorf("runtime IPC port is unavailable under %s", appData)
}

func writeLocalPort(bundle *bundleInfo, args []string, endpoint int, token string, output io.Writer) error {
	if len(args) < 2 || len(args) > 3 || len(args) == 3 && args[2] != "--json" {
		return errors.New("usage: vrooli scenario port <scenario> <API_PORT|UI_PORT> [--json]")
	}
	service, name, err := peerlookup.Local(bundle, args[0], args[1])
	if err != nil {
		return err
	}
	port, err := controlcli.LocalPort(endpoint, token, service, name)
	if err != nil {
		return err
	}
	if len(args) == 3 {
		return writeScenarioPortJSON(output, &cliv1.ScenarioPortSingle{Success: true, Scenario: args[0], PortName: args[1], Port: int32(port)})
	}
	_, err = fmt.Fprintln(output, port)
	return err
}

func runPeerScenarioPort(args []string, bundle *bundleInfo, output io.Writer) (bool, error) {
	if len(args) < 2 || args[0] != "scenario" || args[1] != "port" {
		return false, nil
	}
	if len(args) < 4 || len(args) > 5 {
		return true, errors.New("usage: vrooli scenario port <scenario> <API_PORT|UI_PORT> [--json]")
	}
	scenario, portName := strings.TrimSpace(args[2]), strings.TrimSpace(args[3])
	jsonOutput := len(args) == 5 && args[4] == "--json"
	if len(args) == 5 && !jsonOutput {
		return true, errors.New("usage: vrooli scenario port <scenario> <API_PORT|UI_PORT> [--json]")
	}
	if !peerlookup.ValidScenarioName(scenario) {
		return true, errors.New("invalid scenario name")
	}
	if portName != "API_PORT" && portName != "UI_PORT" {
		return true, fmt.Errorf("unsupported port name: %s", portName)
	}
	if bundle != nil && scenario == bundle.App.Scenario {
		return false, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		if peerlookup.HasEmbedded(bundle, scenario) {
			return false, nil
		}
		return true, err
	}
	port, err := peerlookup.External(bundle, home, scenario, portName)
	if err == nil && port > 0 {
		if jsonOutput {
			return true, writeScenarioPortJSON(output, &cliv1.ScenarioPortSingle{Success: true, Scenario: scenario, PortName: portName, Port: int32(port)})
		}
		_, err = fmt.Fprintln(output, port)
		return true, err
	}
	if peerlookup.HasEmbedded(bundle, scenario) {
		return false, nil
	}
	message := fmt.Sprintf("no running runtime ports found for scenario %q", scenario)
	if jsonOutput {
		return true, writeScenarioPortJSON(output, &cliv1.ScenarioPortSingle{Success: false, Scenario: scenario, PortName: portName, Error: message})
	}
	return true, errors.New(message)
}

func writeScenarioPortJSON(output io.Writer, response *cliv1.ScenarioPortSingle) error {
	data, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(response)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, string(data))
	return err
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// resolveEndpoint reads the live Tier 2 record, including its process
// incarnation. Electron and the headless runtime have different data roots.
// The record names the one that published this instance, without guessing
// from the localized display name.
func resolveEndpoint(m *bundleInfo) (int, string, error) {
	relative := filepath.FromSlash(m.IPC.AuthTokenRel)
	if relative == "" {
		relative = filepath.Join("runtime", "auth-token")
	}
	if !filepath.IsLocal(relative) {
		return 0, "", errors.New("invalid control token location")
	}
	home, err := os.UserHomeDir()
	if err == nil && peerlookup.ValidScenarioName(m.App.Scenario) {
		record, readErr := peerrecord.Read(home, m.App.Scenario)
		if readErr == nil && record.Tier == 2 && record.Version == m.App.Version {
			port := record.Ports["ipc"]
			path := filepath.Clean(record.AuthTokenPath)
			if port <= 0 || port > 65535 || !filepath.IsAbs(path) || !strings.HasSuffix(path, string(filepath.Separator)+filepath.Clean(relative)) {
				return 0, "", errors.New("invalid desktop control endpoint")
			}
			if m.DesktopLayoutSHA256 != "" {
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() || access.VerifyPrivatePath(path, info, access.PrivatePathPolicy{}) != nil {
					return 0, "", errors.New("desktop control file is unavailable or not private")
				}
			}
			return port, path, nil
		}
	}
	if m.DesktopLayoutSHA256 != "" {
		return 0, "", errors.New("this desktop version is not running. Open it and try again")
	}
	// Standalone bundles predate live desktop records.
	data, err := resolveAppData(m.App.Name)
	if err != nil {
		return 0, "", err
	}
	port, err := resolvePort(data, m.IPC.Port)
	return port, filepath.Join(data, relative), err
}
