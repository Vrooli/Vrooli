package hosthandlers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	uuidgen "github.com/google/uuid"
	"github.com/vrooli/cli-core/cliapp"
	climanifest "github.com/vrooli/vrooli/cli"
	hostapp "github.com/vrooli/vrooli/internal/app/host"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/manifestdispatch"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	hostruntime "github.com/vrooli/vrooli/internal/runtime"
	blenderrenderer "github.com/vrooli/vrooli/internal/tools/blender-renderer"
	"github.com/vrooli/vrooli/internal/tools/hyperframes"
	triposrsource "github.com/vrooli/vrooli/internal/tools/triposr-source"
	"github.com/vrooli/vrooli/internal/volumeremediation"
	"github.com/vrooli/vrooli/internal/workloadowner"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type hostService struct {
	run func([]string) error
}

const hostMemoryBytesPerMegabyte = 1024

type hostCommandBinding struct {
	name string
	run  func(cliapp.RunContext, *rootcli.CommandContext) error
}

var hostCommands = [...]hostCommandBinding{
	{"cron", runHostCron},
	{"inventory", runHostInventory},
	{"kernel-memory", runHostKernelMemory},
	{"service", runHostServiceRecovery},
	{"desktop-session", runDesktopSession},
	{"install", runHostInstall},
	{"safeguard", runHostSafeguard},
	{"reboot", runHostReboot},
	{"volume", runHostVolume},
	{"storage", runHostStorage},
	{"hyperframes", runHyperframes},
	{"renderer-profile", runRendererProfile},
	{"triposr-source", runTripoSRSourceProfile},
	{"renderer-cache-repair", runRendererCacheRepair},
	{"wireless", runHostWireless},
	{"go-cache", runHostGoCache},
	{"artifacts", runHostArtifacts},
}

// RegisteredCommandPaths returns the child paths bound by the host handler.
func RegisteredCommandPaths() []string {
	paths := make([]string, 0, len(hostCommands)+1)
	for _, command := range hostCommands {
		paths = append(paths, "host "+command.name)
	}
	return append(paths, "workload list")
}

// RootHandler dispatches `vrooli host` through the host application.
func RootHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return rootcli.BindService(deps.Stdout,
		func(C) (cliout.Format, error) { return cliout.FormatHuman, nil },
		func(ctx C, _ cliout.Format) (hostService, error) {
			commandCtx := &rootcli.CommandContext{Root: deps.Root(ctx), Globals: deps.Globals(ctx), Stdout: deps.Stdout(ctx), Stderr: deps.Stderr(ctx), Context: rootcli.ResolveOperationContext(deps, ctx)}
			return hostService{run: func(args []string) error {
				group, err := cliapp.LoadFromManifest(climanifest.Bytes(), "host", hostBindings(commandCtx))
				if err != nil {
					return err
				}
				core := cliapp.NewApp(cliapp.AppOptions{Name: "vrooli host", Commands: []cliapp.CommandGroup{{Commands: group.Subcommands}}})
				return core.RunWithWriters(manifestdispatch.WithJSON(args, commandCtx.Globals.JSON), deps.Stdout(ctx), deps.Stderr(ctx))
			}}, nil
		},
		func(_ C, args []string) ([]string, error) { return args, nil },
		func(service hostService, args []string) (struct{}, error) { return struct{}{}, service.run(args) },
		func(io.Writer, cliout.Format, struct{}) error { return nil },
	)
}

// WorkloadHandler dispatches `vrooli workload` through the host application.
func WorkloadHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return rootcli.BindService(deps.Stdout,
		func(C) (cliout.Format, error) { return cliout.FormatHuman, nil },
		func(ctx C, _ cliout.Format) (hostService, error) {
			commandCtx := &rootcli.CommandContext{Root: deps.Root(ctx), Globals: deps.Globals(ctx), Stdout: deps.Stdout(ctx), Stderr: deps.Stderr(ctx), Context: rootcli.ResolveOperationContext(deps, ctx)}
			return hostService{run: func(args []string) error { return runWorkload(commandCtx, args) }}, nil
		},
		func(_ C, args []string) ([]string, error) { return args, nil },
		func(service hostService, args []string) (struct{}, error) { return struct{}{}, service.run(args) },
		func(io.Writer, cliout.Format, struct{}) error { return nil },
	)
}

func runWorkload(ctx *rootcli.CommandContext, args []string) error {
	spec := commandtree.Spec[string]{
		Name: "list", Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--json"}, {Name: "--posture", ValueName: "posture"}}}, Handler: "list",
	}
	if len(args) == 0 || commandtree.WantsHelp(args) {
		commandtree.RenderHelp(ctx.Stdout, commandtree.Help{Title: "Vrooli Workloads", Description: "Observe host workloads and classify them against Vrooli declarations.", Usage: "vrooli workload list [--posture whole_host|vrooli_only] [--json]"}, []commandtree.Spec[string]{spec})
		return nil
	}
	if args[0] != "list" {
		return fmt.Errorf("unknown workload command %q", args[0])
	}
	parsed, err := commandtree.ParseArgs("workload list", "", spec.Args, args[1:])
	if err != nil {
		return err
	}
	posture := workloadowner.VrooliOnly
	if value := strings.TrimSpace(parsed.FlagValue("--posture")); value != "" {
		posture = workloadowner.Posture(value)
	}
	report, err := (hostapp.Service{}).CollectWorkloads(ctx.OperationContext(), hostapp.WorkloadOptions{Root: ctx.Root, Posture: posture, PostureExplicit: parsed.FlagValue("--posture") != ""})
	if err != nil {
		return err
	}
	if ctx.Globals.JSON || parsed.HasFlag("--json") {
		return cliout.WriteJSONValue(ctx.Stdout, report)
	}
	rows := make([][]string, 0, len(report.Report.Declared)+len(report.Report.Findings)+len(report.Report.Informational)+len(report.Unread))
	for _, finding := range append(append(append([]workloadowner.Finding{}, report.Report.Declared...), report.Report.Findings...), report.Report.Informational...) {
		rows = append(rows, []string{string(finding.Class), finding.Kind, finding.Name, finding.Reason})
	}
	for _, note := range report.Unread {
		rows = append(rows, []string{"unread", note})
	}
	return cliout.WriteSection(ctx.Stdout, cliout.Section{Rows: rows})
}

func hostBindings(ctx *rootcli.CommandContext) map[string]func(cliapp.RunContext) error {
	bindings := make(map[string]func(cliapp.RunContext) error, len(hostCommands))
	for _, command := range hostCommands {
		run := command.run
		bindings[command.name] = func(runCtx cliapp.RunContext) error {
			return run(runCtx, ctx)
		}
	}
	return bindings
}

func runHostReboot(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	if runCtx.BoolFlag("status") {
		if runCtx.BoolFlag("cancel") || runCtx.BoolFlag("confirm") {
			return rootcli.UsageErrorf("host reboot", "--status cannot be combined with --cancel or --confirm")
		}
		return inspectHostReboot(parent)
	}
	if runCtx.BoolFlag("cancel") {
		return cancelHostReboot(runCtx, parent)
	}
	if !runCtx.BoolFlag("confirm") {
		return rootcli.UsageErrorf("host reboot", "--confirm is required")
	}
	delay, err := parseRebootDelay(runCtx.Flag("delay"))
	if err != nil {
		return err
	}
	var deadline *time.Time
	if raw := strings.TrimSpace(runCtx.Flag("dispatch-deadline")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return rootcli.UsageErrorf("host reboot", "--dispatch-deadline must be an RFC3339 timestamp")
		}
		deadline = &parsed
	}
	client := privilegebroker.NewClient()
	if !client.Available() {
		return fmt.Errorf("coordinated reboot requires the setup-managed privilege broker (run `%s`)", privilegebroker.SetupBrokerRecoveryCommand)
	}
	result, err := client.Do(parent.OperationContext(), privilegebroker.Request{
		Version: privilegebroker.ProtocolVersion, RequestID: uuidgen.NewString(),
		Action: privilegebroker.ActionSystemReboot,
		Reboot: &privilegebroker.RebootSubject{DelayMinutes: delay, DecisionID: strings.TrimSpace(runCtx.Flag("decision-id")), DispatchDeadline: deadline},
	})
	if err != nil {
		return fmt.Errorf("broker reboot: %w", err)
	}
	if result.Status == "failed" {
		return fmt.Errorf("broker reboot failed: %s %s", result.Code, result.Evidence.Detail)
	}
	fmt.Fprintln(parent.Stdout, rebootConfirmation(delay, result.Status))
	return nil
}

// cancelHostReboot removes a pending scheduled reboot. It takes no --confirm:
// cancelling is the safe direction, and a no-op is a success.
func cancelHostReboot(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	client := privilegebroker.NewClient()
	if !client.Available() {
		return fmt.Errorf("cancelling a scheduled reboot requires the setup-managed privilege broker (run `%s`)", privilegebroker.SetupBrokerRecoveryCommand)
	}
	result, err := client.Do(parent.OperationContext(), privilegebroker.Request{
		Version: privilegebroker.ProtocolVersion, RequestID: uuidgen.NewString(), Action: privilegebroker.ActionSystemRebootCancel,
	})
	if err != nil {
		return fmt.Errorf("broker reboot cancel: %w", err)
	}
	if result.Status == "failed" {
		return fmt.Errorf("broker reboot cancel failed: %s %s", result.Code, result.Evidence.Detail)
	}
	fmt.Fprintln(parent.Stdout, "No reboot is scheduled." /* result is a no-op or a confirmed cancel */)
	return nil
}

func inspectHostReboot(parent *rootcli.CommandContext) error {
	result, err := privilegebroker.NewClient().Do(parent.OperationContext(), privilegebroker.Request{
		Version: privilegebroker.ProtocolVersion, RequestID: uuidgen.NewString(), Action: privilegebroker.ActionSystemRebootInspect,
	})
	if err != nil {
		return fmt.Errorf("broker reboot status: %w", err)
	}
	if result.Status == "failed" || result.HostReboot == nil {
		return fmt.Errorf("broker reboot status unavailable: %s", result.Code)
	}
	return json.NewEncoder(parent.Stdout).Encode(result.HostReboot)
}

func parseRebootDelay(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	minutes, err := strconv.Atoi(raw)
	if err != nil || minutes < 0 || minutes > 7*24*60 {
		return 0, rootcli.UsageErrorf("host reboot", "invalid --delay %q (want 0-10080 minutes)", raw)
	}
	return minutes, nil
}

func rebootConfirmation(delay int, status string) string {
	switch {
	case status == "already_present":
		return "A reboot is already scheduled; the existing window is unchanged."
	case delay == 0:
		return "Reboot intent accepted."
	default:
		return fmt.Sprintf("Reboot window starts in %d minutes. Preparation can start earlier. Cancel it with `vrooli host reboot --cancel`.", delay)
	}
}

func runHostInstall(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	tool := strings.TrimSpace(runCtx.Positional("tool"))
	if tool == "" {
		return rootcli.UsageErrorf("host install", "a tool name is required")
	}
	sudoMode := strings.ToLower(strings.TrimSpace(runCtx.Flag("sudo-mode")))
	if sudoMode != "" && sudoMode != "ask" && sudoMode != "skip" && sudoMode != "error" {
		return rootcli.UsageErrorf("host install", "invalid --sudo-mode %q (want ask, skip, or error)", sudoMode)
	}
	jsonOutput := parent.Globals.JSON || runCtx.JSON()
	status, err := (hostapp.Service{}).Install(parent.OperationContext(), tool, hostapp.InstallOptions{DryRun: runCtx.BoolFlag("dry-run"), SudoMode: sudoMode})
	if err != nil {
		return fmt.Errorf("host install %q: %w", tool, err)
	}
	if jsonOutput {
		if err := cliout.WriteProtoJSON(runCtx.Stdout(), hostapp.HostInstallStatusResponse(status)); err != nil {
			return err
		}
	} else {
		hostapp.RenderHostInstallText(runCtx.Stdout(), status)
	}
	if !hostapp.HostInstallOK(status) {
		return rootcli.ExitCodeError{Code: 1, Silent_: true}
	}
	return nil
}

func runTripoSRSourceProfile(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	if runCtx.Positional("action") != "profile" {
		return rootcli.UsageErrorf("host triposr-source", "use the read-only `profile` action")
	}
	root, receipt, err := triposrsource.SelectedInstallation(parent.OperationContext())
	if err != nil {
		return fmt.Errorf("resolve managed TripoSR source profile: %w", err)
	}
	result := struct {
		SourceDir     string `json:"source_dir"`
		Commit        string `json:"commit"`
		TreeSHA256    string `json:"tree_sha256"`
		ArchiveSHA256 string `json:"archive_sha256"`
		License       string `json:"license"`
	}{root, receipt.Commit, receipt.TreeSHA256, receipt.ArchiveSHA256, receipt.License}
	if parent.Globals.JSON || runCtx.JSON() {
		return cliout.WriteJSONValue(runCtx.Stdout(), result)
	}
	return cliout.WriteSection(runCtx.Stdout(), cliout.Section{Headers: []string{"field", "value"}, Rows: [][]string{{"source_dir", result.SourceDir}, {"commit", result.Commit}, {"tree_sha256", result.TreeSHA256}, {"license", result.License}}})
}

func runHostSafeguard(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	name := strings.TrimSpace(runCtx.Positional("name"))
	if name == "" {
		return rootcli.UsageErrorf("host safeguard", "a safeguard name is required")
	}
	sudoMode := strings.ToLower(strings.TrimSpace(runCtx.Flag("sudo-mode")))
	if sudoMode != "" && sudoMode != "ask" && sudoMode != "skip" && sudoMode != "error" {
		return rootcli.UsageErrorf("host safeguard", "invalid --sudo-mode %q (want ask, skip, or error)", sudoMode)
	}
	jsonOutput := parent.Globals.JSON || runCtx.JSON()
	if configKey := strings.TrimSpace(runCtx.Flag("config-key")); configKey != "" {
		if !runCtx.BoolFlag("opt-in") {
			return rootcli.UsageErrorf("host safeguard", "--config-key requires --opt-in")
		}
		valueJSON := strings.TrimSpace(runCtx.Flag("config-value-json"))
		if valueJSON == "" {
			if value := runCtx.Flag("config-value"); value != "" {
				encoded, err := json.Marshal(value)
				if err != nil {
					return fmt.Errorf("encode safeguard config value: %w", err)
				}
				valueJSON = string(encoded)
			}
		}
		if valueJSON == "" {
			return rootcli.UsageErrorf("host safeguard", "--config-value-json or --config-value is required with --config-key")
		}
		var value any
		if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
			return rootcli.UsageErrorf("host safeguard", "invalid --config-value-json: %v", err)
		}
		patch, err := json.Marshal(map[string]any{"host_safeguards": map[string]any{
			strings.ReplaceAll(strings.ToLower(name), "-", "_"): map[string]any{
				"opted_in": true,
				"config":   map[string]any{configKey: value},
			},
		}})
		if err != nil {
			return fmt.Errorf("encode safeguard operator-state patch: %w", err)
		}
		if _, err := operatorstate.New(operatorstate.Config{RepoRoot: parent.Root}).Apply(parent.OperationContext(), patch); err != nil {
			return fmt.Errorf("persist safeguard operator state: %w", err)
		}
	}
	value, err := (hostapp.Service{}).Safeguard(parent.OperationContext(), name, hostapp.SafeguardOptions{DryRun: runCtx.BoolFlag("dry-run"), MaintenanceWindow: runCtx.BoolFlag("maintenance-window"), SudoMode: sudoMode})
	if err != nil {
		return fmt.Errorf("host safeguard %q: %w", name, err)
	}
	if strings.EqualFold(name, "list") {
		return renderSafeguardListValue(runCtx.Stdout(), value, jsonOutput)
	}
	if strings.EqualFold(name, "portability-backlog") || strings.EqualFold(name, "portability_backlog") {
		return renderPortabilityBacklogValue(runCtx.Stdout(), value, jsonOutput)
	}
	if strings.EqualFold(name, "invariant-coverage") || strings.EqualFold(name, "invariant_coverage") {
		return renderInvariantCoverageValue(runCtx.Stdout(), value, jsonOutput)
	}
	if strings.EqualFold(name, "audit") || strings.EqualFold(name, "host-state-audit") {
		return renderHostStateAuditValue(runCtx.Stdout(), value, jsonOutput)
	}
	status, ok := value.(hostreqkit.ItemStatus)
	if !ok {
		return fmt.Errorf("host safeguard %q returned an unexpected result", name)
	}
	if jsonOutput {
		if err := cliout.WriteJSONValue(runCtx.Stdout(), status); err != nil {
			return err
		}
	} else {
		hostapp.RenderHostInstallText(runCtx.Stdout(), status)
	}
	if !hostapp.HostSafeguardOK(status) {
		return rootcli.ExitCodeError{Code: 1, Silent_: true}
	}
	return nil
}

func runHostStorage(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	action := ""
	allowUnknown := false
	for _, arg := range manifestdispatch.LegacyArgs(runCtx) {
		switch {
		case arg == "--allow-unknown-physical-device":
			allowUnknown = true
		case strings.HasPrefix(arg, "--"):
			if arg != "--json" {
				return rootcli.UsageErrorf("host storage", "unknown option %q", arg)
			}
		default:
			if action != "" {
				return rootcli.UsageErrorf("host storage", "unexpected argument %q", arg)
			}
			action = strings.ToLower(strings.TrimSpace(arg))
		}
	}
	if action != "candidates" {
		return rootcli.UsageErrorf("host storage", "the action must be candidates")
	}
	result, err := (hostapp.Service{}).DiscoverStorageCandidates(parent.OperationContext(), allowUnknown)
	if err != nil {
		return err
	}
	if parent.Globals.JSON || runCtx.JSON() {
		return cliout.WriteJSONValue(runCtx.Stdout(), result)
	}
	rows := make([][]string, 0, len(result.Candidates))
	for _, candidate := range result.Candidates {
		rows = append(rows, []string{candidate.Status, candidate.Kind, candidate.Location, candidate.Remediation})
	}
	return cliout.WriteSection(runCtx.Stdout(), cliout.Section{Rows: rows})
}

var hostVolumeActions = map[string]volumeremediation.Action{
	"inspect":  volumeremediation.ActionInspect,
	"check":    volumeremediation.ActionCheck,
	"repair":   volumeremediation.ActionRepair,
	"unmount":  volumeremediation.ActionUnmount,
	"mount-rw": volumeremediation.ActionMountReadWrite,
}

func runHostVolume(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	parsed := commandtree.NewFlagSet("host volume")
	device := parsed.String("device", "", "device")
	filesystem := parsed.String("filesystem", "", "filesystem")
	uuid := parsed.String("uuid", "", "uuid")
	serial := parsed.String("serial", "", "serial")
	mountpoint := parsed.String("mountpoint", "", "mountpoint")
	acknowledge := parsed.Bool("acknowledge-data-loss", false, "acknowledge data loss")
	dryRun := parsed.Bool("dry-run", false, "dry run")
	legacy := manifestdispatch.LegacyArgs(runCtx)
	declaredAction := strings.ToLower(strings.TrimSpace(runCtx.Positional("action")))
	// The compatibility flag parser stops at the first positional. Manifest
	// dispatch preserves the declared action in Args(), so remove that one token
	// before parsing flags; otherwise every flag after the action is counted as a
	// positional by the standard flag package.
	if declaredAction == "" && len(legacy) > 0 && !strings.HasPrefix(strings.TrimSpace(legacy[0]), "-") {
		declaredAction = strings.ToLower(strings.TrimSpace(legacy[0]))
	}
	if declaredAction != "" && len(legacy) > 0 && strings.EqualFold(strings.TrimSpace(legacy[0]), declaredAction) {
		legacy = legacy[1:]
	}
	if err := parsed.Parse(legacy); err != nil {
		return rootcli.UsageErrorf("host volume", "%s", err.Error())
	}
	// Manifest dispatch owns declared positionals; LegacyArgs contains only the
	// local-only flags. Keep a fallback for callers that invoke this handler
	// directly with the historical argv shape.
	actionName := declaredAction
	if actionName == "" && parsed.NArg() == 1 {
		actionName = strings.ToLower(strings.TrimSpace(parsed.Arg(0)))
	}
	if actionName == "" || parsed.NArg() > 1 {
		return rootcli.UsageErrorf("host volume", "an action is required (capabilities, receipts, inspect, check, smart, repair, unmount, mount-rw, or lease)")
	}
	if actionName == "receipts" {
		receipts, err := volumeremediation.ReadReceipts()
		if err != nil {
			return err
		}
		return cliout.WriteJSONValue(runCtx.Stdout(), receipts)
	}
	if actionName == "capabilities" {
		if parent.Globals.JSON || runCtx.JSON() {
			return cliout.WriteJSONValue(runCtx.Stdout(), volumeremediation.AdvertisedCapabilities())
		}
		return cliout.WriteSection(runCtx.Stdout(), cliout.Section{Rows: [][]string{{volumeremediation.ContractVersion, "inspect,check,smart,repair,unmount,mount-rw,lease"}}})
	}
	if actionName == "smart" {
		if strings.TrimSpace(*device) == "" || strings.TrimSpace(*serial) == "" {
			return rootcli.UsageErrorf("host volume", "smart requires --device and the expected whole-disk --serial")
		}
		result, err := privilegebroker.NewClient().Do(parent.OperationContext(), privilegebroker.Request{
			Version: privilegebroker.ProtocolVersion, RequestID: uuidgen.NewString(),
			Action: privilegebroker.ActionVolumeSMARTInspect,
			SMART:  &privilegebroker.SMARTSubject{Device: strings.TrimSpace(*device), Serial: strings.TrimSpace(*serial)},
		})
		if err != nil {
			return err
		}
		if parent.Globals.JSON || runCtx.JSON() {
			if err := cliout.WriteJSONValue(runCtx.Stdout(), result); err != nil {
				return err
			}
		} else {
			_, _ = fmt.Fprintf(runCtx.Stdout(), "Device identity verified: %s serial=%s\nsmartctl exit status: %d\n", *device, *serial, result.Evidence.ExitCode)
			_, _ = fmt.Fprintln(runCtx.Stdout(), result.Evidence.Detail)
		}
		if result.Status != "verified" {
			return rootcli.ExitCodeError{Code: 1, Silent_: true}
		}
		return nil
	}
	if actionName == "lease" {
		if strings.TrimSpace(*uuid) == "" && strings.TrimSpace(*serial) == "" {
			return rootcli.UsageErrorf("host volume", "lease requires --uuid or --serial as a stable identity")
		}
		leaseCtx := parent.OperationContext()
		service := volumeremediation.New(volumeremediation.Options{})
		device := volumeremediation.Device{Path: strings.TrimSpace(*device), Filesystem: strings.TrimSpace(*filesystem), UUID: strings.TrimSpace(*uuid), Serial: strings.TrimSpace(*serial)}
		observed, inspectErr := service.Inspect(leaseCtx, device)
		if inspectErr != nil {
			return inspectErr
		}
		if device.Filesystem == "" {
			device.Filesystem = observed.Device.Filesystem
		}
		if device.UUID == "" {
			device.UUID = observed.Device.UUID
		}
		if device.Serial == "" {
			device.Serial = observed.Device.Serial
		}
		release, err := volumeremediation.AcquireOperationLease(leaseCtx, device, func(ctx context.Context, path string) (volumeremediation.State, error) {
			return service.Inspect(ctx, volumeremediation.Device{Path: path})
		})
		if err != nil {
			return err
		}
		defer release()
		if parent.Globals.JSON || runCtx.JSON() {
			// This is a streaming readiness handshake consumed by DBM. Keep it
			// compact and on one line; the general JSON renderer pretty-prints
			// objects, which makes a first-line protocol reader reject "{".
			if err := json.NewEncoder(runCtx.Stdout()).Encode(map[string]string{"status": "leased", "device": device.Path}); err != nil {
				return err
			}
		} else {
			_, _ = fmt.Fprintf(runCtx.Stdout(), "Volume lease held for %s; cancel this process to release it.\n", device.Path)
		}
		<-leaseCtx.Done()
		return nil
	}
	action, ok := hostVolumeActions[actionName]
	if !ok {
		return rootcli.UsageErrorf("host volume", "unknown action %q (want capabilities, receipts, inspect, check, smart, repair, unmount, mount-rw, or lease)", actionName)
	}
	if strings.TrimSpace(*device) == "" {
		return rootcli.UsageErrorf("host volume", "--device is required")
	}
	request := volumeremediation.Request{Action: action, Device: volumeremediation.Device{Path: strings.TrimSpace(*device), Filesystem: strings.TrimSpace(*filesystem), UUID: strings.TrimSpace(*uuid), Serial: strings.TrimSpace(*serial), Mountpoint: strings.TrimSpace(*mountpoint)}, DesiredMountpoint: strings.TrimSpace(*mountpoint), AcknowledgeDataLoss: *acknowledge, DryRun: *dryRun}
	result, execErr := (hostapp.Service{}).ExecuteVolume(parent.OperationContext(), request)
	response := hostapp.HostVolumeResponse(result, execErr)
	if parent.Globals.JSON || runCtx.JSON() {
		if err := cliout.WriteProtoJSON(runCtx.Stdout(), response); err != nil {
			return err
		}
	} else {
		hostapp.RenderHostVolumeText(runCtx.Stdout(), response)
	}
	if hostapp.HostVolumeOK(result.Status) {
		return nil
	}
	return rootcli.ExitCodeError{Code: 1, Silent_: true}
}

func renderSafeguardListValue(out io.Writer, value any, jsonOutput bool) error {
	entries, ok := value.([]hostapp.SafeguardListEntry)
	if !ok {
		return fmt.Errorf("safeguard list returned an unexpected result")
	}
	if jsonOutput {
		return cliout.WriteJSONValue(out, entries)
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{entry.Name, entry.Capability, entry.CapabilityRole, strings.Join(entry.Platforms, ","), entry.ObservedState})
	}
	return cliout.WriteSection(out, cliout.Section{Rows: rows})
}

func renderPortabilityBacklogValue(out io.Writer, value any, jsonOutput bool) error {
	report, ok := value.(hostruntime.PortabilityBacklogReport)
	if !ok {
		return fmt.Errorf("safeguard portability backlog returned an unexpected result")
	}
	if jsonOutput {
		return cliout.WriteJSONValue(out, report)
	}
	_, _ = fmt.Fprintf(out, "not_implemented safeguards: %d/%d\n", report.NotImplemented, report.Total)
	for _, entry := range report.Entries {
		_, _ = fmt.Fprintf(out, "- %s\n", entry)
	}
	return nil
}

func renderInvariantCoverageValue(out io.Writer, value any, jsonOutput bool) error {
	report, ok := value.(hostreqkit.Coverage)
	if !ok {
		return fmt.Errorf("safeguard invariant coverage returned an unexpected result")
	}
	if jsonOutput {
		return cliout.WriteJSONValue(out, report)
	}
	_, err := fmt.Fprintf(out, "sites walked: %d; invariants declared: %d; invariants evaluated: %d\n", report.SitesWalked, report.InvariantsDeclared, report.InvariantsEvaluated)
	for _, gap := range report.Gaps {
		if _, writeErr := fmt.Fprintf(out, "gap: %s\n", gap); writeErr != nil {
			return writeErr
		}
	}
	return err
}

func renderHostStateAuditValue(out io.Writer, value any, jsonOutput bool) error {
	report, ok := value.(hostinventory.AuditReport)
	if !ok {
		return fmt.Errorf("safeguard host-state audit returned an unexpected result")
	}
	if jsonOutput {
		return cliout.WriteJSONValue(out, report)
	}
	rows := make([][]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		rows = append(rows, []string{string(finding.Kind), finding.Path, finding.Reason})
	}
	return cliout.WriteSection(out, cliout.Section{Rows: rows})
}

func runHostCron(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	if action := runCtx.Positional("action"); action != "" && action != "audit" {
		return fmt.Errorf("unknown host cron action %q", action)
	}
	report, err := (hostapp.Service{}).AuditCron(parent.OperationContext(), parent.Root)
	if err != nil {
		return err
	}
	if parent.Globals.JSON || runCtx.JSON() {
		return cliout.WriteJSONValue(runCtx.Stdout(), report)
	}
	rows := make([][]string, 0, len(report.Findings)+1)
	rows = append(rows, []string{"status", report.Status, report.Detail})
	for _, finding := range report.Findings {
		rows = append(rows, []string{finding.Code, finding.Declaration, finding.Message})
	}
	return cliout.WriteSection(runCtx.Stdout(), cliout.Section{Rows: rows})
}

func runHostInventory(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	snapshot, err := (hostapp.Service{}).CollectInventory(parent.OperationContext())
	if err != nil {
		return err
	}
	if field := strings.TrimSpace(runCtx.Flag("field")); field != "" {
		value, err := (hostapp.Service{}).InventoryField(snapshot, field)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(runCtx.Stdout(), value)
		return err
	}
	if parent.Globals.JSON || runCtx.JSON() {
		return cliout.WriteProtoJSON(runCtx.Stdout(), hostapp.HostSnapshotResponse(snapshot))
	}
	_, _ = fmt.Fprintf(runCtx.Stdout(), "OS: %s/%s\n", snapshot.OS, snapshot.Arch)
	_, _ = fmt.Fprintf(runCtx.Stdout(), "CPU cores: %d\n", snapshot.CPU.Cores)
	_, _ = fmt.Fprintf(runCtx.Stdout(), "Memory total: %d MB\n", snapshot.Memory.TotalBytes/hostMemoryBytesPerMegabyte/hostMemoryBytesPerMegabyte)
	_, _ = fmt.Fprintf(runCtx.Stdout(), "NVIDIA GPU: %s\n", cliout.BoolLabel(snapshot.HasNvidiaGPU()))
	_, _ = fmt.Fprintf(runCtx.Stdout(), "Docker NVIDIA runtime: %s\n", cliout.BoolLabel(snapshot.HasDockerNvidiaRuntime()))
	return nil
}

func runDesktopSession(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	sessionID := strings.TrimSpace(runCtx.Flag("session-id"))
	if sessionID == "" {
		return rootcli.UsageErrorf("host desktop-session", "--session-id is required")
	}
	peerRaw, displayRaw := strings.TrimSpace(runCtx.Flag("peer-pid")), strings.TrimSpace(runCtx.Flag("display"))
	waylandPeer := runCtx.BoolFlag("wayland-user-peer")
	selectors := 0
	if peerRaw != "" {
		selectors++
	}
	if displayRaw != "" {
		selectors++
	}
	if waylandPeer {
		selectors++
	}
	if selectors != 1 {
		return rootcli.UsageErrorf("host desktop-session", "exactly one of --peer-pid or --display or --wayland-user-peer is required")
	}
	if sessionID == "active-user" && !waylandPeer {
		return rootcli.UsageErrorf("host desktop-session", "active-user requires --wayland-user-peer")
	}
	if runCtx.BoolFlag("stdio") {
		if sessionID != "active-user" || !waylandPeer {
			return rootcli.UsageErrorf("host desktop-session", "--stdio requires active-user and --wayland-user-peer")
		}
		service := hostapp.Service{}
		return serveDesktopSessionChecks(parent.OperationContext(), parent.Input(), runCtx.Stdout(), service.InspectActiveWaylandUserSession)
	}
	var facts hostinventory.DesktopSessionFacts
	var err error
	service := hostapp.Service{}
	if waylandPeer && sessionID == "active-user" {
		facts, err = service.InspectActiveWaylandUserSession(parent.OperationContext())
	} else if waylandPeer {
		facts, err = service.InspectWaylandUserSession(parent.OperationContext(), sessionID)
	} else if displayRaw != "" {
		display, parseErr := strconv.ParseUint(displayRaw, 10, 16)
		if parseErr != nil {
			return rootcli.UsageErrorf("host desktop-session", "--display must be an integer from 0 through 65535")
		}
		facts, err = service.InspectDesktopSessionDisplay(parent.OperationContext(), sessionID, uint16(display))
	} else {
		peerPID, parseErr := strconv.Atoi(peerRaw)
		if parseErr != nil || peerPID <= 0 {
			return rootcli.UsageErrorf("host desktop-session", "--peer-pid must be a positive integer")
		}
		facts, err = service.InspectDesktopSession(parent.OperationContext(), sessionID, peerPID)
	}
	if err != nil {
		return err
	}
	jsonOutput := parent.Globals.JSON || runCtx.JSON()
	if jsonOutput {
		return cliout.WriteProtoJSON(runCtx.Stdout(), &cliv1.CliDesktopSessionFacts{SessionId: facts.SessionID, Uid: facts.UID, PeerPid: int64(facts.PeerPID), PeerUid: facts.PeerUID, Type: facts.Type, Active: facts.Active, Locked: facts.Locked, Remote: facts.Remote, Matched: facts.Matched, Reason: facts.Reason, ObservedAt: facts.ObservedAt.UTC().Format(time.RFC3339Nano)})
	}
	_, err = fmt.Fprintf(runCtx.Stdout(), "Session %s: %s\n", facts.SessionID, facts.Reason)
	return err
}

// serveDesktopSessionChecks keeps the control-plane process alive but obtains
// fresh host evidence for every request. It never accepts a caller-supplied
// session, PID, path, or shell command on the stream.
func serveDesktopSessionChecks(ctx context.Context, input io.Reader, output io.Writer, inspect func(context.Context) (hostinventory.DesktopSessionFacts, error)) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64), 64)
	for scanner.Scan() {
		if scanner.Text() != "check" {
			return fmt.Errorf("invalid desktop session request")
		}
		facts, err := inspect(ctx)
		if err != nil {
			return err
		}
		body, err := protojson.Marshal(&cliv1.CliDesktopSessionFacts{SessionId: facts.SessionID, Uid: facts.UID, PeerPid: int64(facts.PeerPID), PeerUid: facts.PeerUID, Type: facts.Type, Active: facts.Active, Locked: facts.Locked, Remote: facts.Remote, Matched: facts.Matched, Reason: facts.Reason, ObservedAt: facts.ObservedAt.UTC().Format(time.RFC3339Nano)})
		if err != nil {
			return err
		}
		if _, err := output.Write(append(body, '\n')); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func runHyperframes(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	request, out := strings.TrimSpace(runCtx.Flag("request")), strings.TrimSpace(runCtx.Flag("out"))
	diskLeaseFile := strings.TrimSpace(runCtx.Flag("disk-lease-file"))
	if request == "" || out == "" {
		return rootcli.UsageErrorf("host hyperframes", "--request and --out are required")
	}
	receipt, err := hyperframes.ExecuteWithDiskLease(parent.OperationContext(), request, out, diskLeaseFile)
	if parent.Globals.JSON || runCtx.JSON() {
		if e := cliout.WriteJSONValue(runCtx.Stdout(), receipt); e != nil {
			return e
		}
	} else if err == nil {
		_, _ = fmt.Fprintf(runCtx.Stdout(), "HyperFrames: %s (reused=%t)\n", out, receipt.Reused)
	}
	return err
}

func runRendererProfile(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	service := hostapp.Service{}
	return runRendererProfileWith(runCtx, parent, service.RendererProfile, service.BlenderProfile)
}

func runRendererCacheRepair(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	return runRendererCacheRepairWith(runCtx, parent, func(ctx context.Context, dryRun bool) (blenderrenderer.PythonCacheRepairReceipt, error) {
		return (hostapp.Service{}).RepairBlenderPythonCache(ctx, dryRun)
	})
}

func runRendererCacheRepairWith(
	runCtx cliapp.RunContext,
	parent *rootcli.CommandContext,
	repair func(context.Context, bool) (blenderrenderer.PythonCacheRepairReceipt, error),
) error {
	target := strings.TrimSpace(runCtx.Positional("target"))
	if target != "blender-python-cache" {
		return rootcli.UsageErrorf("host renderer-cache-repair", "target must be blender-python-cache")
	}
	receipt, err := repair(parent.OperationContext(), runCtx.BoolFlag("dry-run"))
	if parent.Globals.JSON || runCtx.JSON() {
		writeErr := cliout.WriteJSONValue(runCtx.Stdout(), receipt)
		return errors.Join(err, writeErr)
	}
	_, writeErr := fmt.Fprintf(runCtx.Stdout(), "Blender Python cache repair: %s\n%s\n", receipt.QuarantineID, receipt.Detail)
	return errors.Join(err, writeErr)
}

func runRendererProfileWith(
	runCtx cliapp.RunContext,
	parent *rootcli.CommandContext,
	ffmpegProfile func(context.Context) (*cliv1.RendererToolProfile, error),
	blenderProfile func(context.Context) (*cliv1.BlenderToolProfile, error),
) error {
	profile := strings.TrimSpace(runCtx.Positional("profile"))
	ctx := parent.OperationContext()
	switch profile {
	case "ffmpeg-video":
		response, err := ffmpegProfile(ctx)
		if err != nil {
			return err
		}
		return writeRendererProfileOutput(runCtx, parent, response, response.GetProfileId(), response.GetState().String(), response.GetDetail())
	case "blender":
		response, err := blenderProfile(ctx)
		if err != nil {
			return err
		}
		return writeRendererProfileOutput(runCtx, parent, response, response.GetProfileId(), response.GetState().String(), response.GetDetail())
	default:
		return rootcli.UsageErrorf("host renderer-profile", "profile must be ffmpeg-video or blender")
	}
}

func writeRendererProfileOutput(runCtx cliapp.RunContext, parent *rootcli.CommandContext, message proto.Message, profileID, state, detail string) error {
	if parent.Globals.JSON || runCtx.JSON() {
		return cliout.WriteProtoJSON(runCtx.Stdout(), message)
	}
	_, err := fmt.Fprintf(runCtx.Stdout(), "Renderer profile %s: %s\n%s\n", profileID, state, detail)
	return err
}
