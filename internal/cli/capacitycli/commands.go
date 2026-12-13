package capacitycli

import (
	"fmt"
	"strconv"
	"strings"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

const (
	commandsParameterA = 3
)

type CommandID string

const (
	CommandClaim         CommandID = "claim"
	CommandAdmit         CommandID = "admit"
	CommandHeartbeat     CommandID = "heartbeat"
	CommandActivity      CommandID = "activity"
	CommandRelease       CommandID = "release"
	CommandDegrade       CommandID = "degrade"
	CommandResize        CommandID = "resize"
	CommandList          CommandID = "list"
	CommandReconcile     CommandID = "reconcile"
	CommandSweep         CommandID = "sweep"
	CommandGC            CommandID = "gc"
	CommandFootprint     CommandID = "footprint"
	CommandFit           CommandID = "fit"
	CommandPolicy        CommandID = "policy"
	CommandMaintenance   CommandID = "maintenance"
	CommandDiskReserve   CommandID = "disk-reserve"
	CommandDiskHeartbeat CommandID = "disk-heartbeat"
	CommandDiskExtend    CommandID = "disk-extend"
	CommandDiskComplete  CommandID = "disk-complete"
	CommandDiskList      CommandID = "disk-list"
	CommandDiskReconcile CommandID = "disk-reconcile"
	CommandDiskObserve   CommandID = "disk-observe"
	CommandDiskSample    CommandID = "disk-sample"
	CommandResidency     CommandID = "residency"
	CommandPlacement     CommandID = "placement"
)

const (
	groupClaims  = "Claims"
	groupObserve = "Observe"
	groupPolicy  = "Policy"
)

func claimIDOption() commandtree.OptionArg {
	return commandtree.OptionArg{Name: "--claim-id", ValueName: "id", Description: "Capacity claim id"}
}

func generationOption() commandtree.OptionArg {
	return commandtree.OptionArg{Name: "--generation", ValueName: "n", Description: "Expected generation (optimistic concurrency guard)"}
}

// CommandSpecs declares the `vrooli capacity` verb surface.
func CommandSpecs() []commandtree.Spec[CommandID] {
	return []commandtree.Spec[CommandID]{
		{
			Name:    string(CommandClaim),
			Summary: "Claim host capacity (vram/ram/cpu); returns the admission verdict",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{
					{Name: "--owner-kind", ValueName: "kind", Description: "resource|scenario|op"},
					{Name: "--owner-id", ValueName: "id", Description: "Required stable owner identity (e.g. whisper, image-tools:job-1)"},
					{Name: "--instance-id", ValueName: "id", Description: "Linked scenarioruntime instance id (optional)"},
					{Name: "--resource-kind", ValueName: "kind", Description: "vram|ram|cpu (default vram)"},
					{Name: "--gpu-index", ValueName: "n", Description: "GPU index for vram (default 0)"},
					{Name: "--preferred", ValueName: "amount", Description: "Preferred amount: bytes/7GiB for memory; millicores for cpu (4000 = 4 cores)"},
					{Name: "--floor", ValueName: "amount", Description: "Minimum amount: bytes/1GiB for memory; millicores for cpu (1000 = 1 core)"},
					{Name: "--priority", ValueName: "tier", Description: "interactive|service|batch (default batch)"},
					{Name: "--no-reclaim", Description: "Use only already-free capacity; never reclaim another owner's claim"},
					{Name: "--require-admission", Description: "With --no-reclaim, record no claim when admission is refused"},
					{Name: "--protected", Description: "Never degrade while active"},
					{Name: "--yield-when-idle", Description: "When idle beyond grace, yield capacity to active work at/above idle_yield_floor"},
					{Name: "--idle-grace", ValueName: "dur", Description: "Demand-reclaim warm-idle dwell before this claim can become cold-idle (e.g. 15m; default policy idle_grace)"},
					{Name: "--idle-unload-ttl", ValueName: "dur", Description: "Autonomously unload to floor after this much idle dwell (e.g. 30m; 0 = off)"},
					{Name: "--profile", ValueName: "json", Description: "Degradation profile JSON"},
					{Name: "--ttl", ValueName: "dur", Description: "Heartbeat TTL (e.g. 30s)"},
					{Name: "--holder-pid", ValueName: "pid", Description: "Long-running process that holds the claim; the claim is released when it exits and its GPU processes are attributed to the claim"},
					commandtree.JSONOption(),
				},
			},
			Handler: CommandClaim,
		},
		{
			Name:    string(CommandAdmit),
			Summary: "Ask the broker whether a request would be granted without recording a claim",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{
					{Name: "--owner-kind", ValueName: "kind", Description: "resource|scenario|op (default resource)"},
					{Name: "--owner-id", ValueName: "id", Description: "Stable owner identity; its own claims are excluded from the decision"},
					{Name: "--resource-kind", ValueName: "kind", Description: "vram|ram|cpu (default vram)"},
					{Name: "--gpu-index", ValueName: "n", Description: "GPU index for vram (default 0)"},
					{Name: "--preferred", ValueName: "amount", Description: "Requested amount: bytes/7GiB for memory; millicores for cpu"},
					{Name: "--floor", ValueName: "amount", Description: "Minimum acceptable amount (set equal to preferred for a yes/no check)"},
					{Name: "--priority", ValueName: "tier", Description: "interactive|service|batch (default batch)"},
					commandtree.JSONOption(),
				},
			},
			Handler: CommandAdmit,
		},
		{
			Name:    string(CommandHeartbeat),
			Summary: "Renew a claim's liveness (does not change activity)",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{claimIDOption(), generationOption(), {Name: "--ttl", ValueName: "dur", Description: "Heartbeat TTL"}, commandtree.JSONOption()},
			},
			Handler: CommandHeartbeat,
		},
		{
			Name:    string(CommandActivity),
			Summary: "Report work-owner activity state (the idleness truth source)",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{claimIDOption(), generationOption(), {Name: "--state", ValueName: "state", Description: "active|idle"}, commandtree.JSONOption()},
			},
			Handler: CommandActivity,
		},
		{
			Name:    string(CommandDegrade),
			Summary: "Step a claim down to a profile rung (broker->adopter callback target)",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{claimIDOption(), generationOption(), {Name: "--to", ValueName: "label", Description: "Target profile step label"}, {Name: "--amount", ValueName: "amount", Description: "Explicit amount in the claim units: memory bytes or CPU millicores"}, commandtree.JSONOption()},
			},
			Handler: CommandDegrade,
		},
		{
			Name:    string(CommandResize),
			Summary: "Resize a claim in place when the owner's real footprint changes",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{claimIDOption(), generationOption(), {Name: "--amount", ValueName: "amount", Description: "New granted and preferred amount: memory bytes or CPU millicores"}, commandtree.JSONOption()},
			},
			Handler: CommandResize,
		},
		{
			Name:    string(CommandRelease),
			Summary: "Release a claim",
			Group:   groupClaims,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{claimIDOption(), commandtree.JSONOption()},
			},
			Handler: CommandRelease,
		},
		{
			Name:    string(CommandList),
			Summary: "List capacity claims",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{{Name: "--owner", ValueName: "id", Description: "Filter to one owner id"}, {Name: "--active", Description: "Only active (reserved/granted/degraded) claims"}, {Name: "--all", Description: "Include terminal history (default shows live claims)"}, commandtree.JSONOption()},
			},
			Handler: CommandList,
		},
		{
			Name: string(CommandPlacement), Summary: "Report per-role placement measurements and evidence gaps", Group: groupObserve,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}, Handler: CommandPlacement,
		},
		{
			Name:    string(CommandReconcile),
			Summary: "Classify observed GPU consumers against the ledger (warns on unclaimed)",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{commandtree.JSONOption()},
			},
			Handler: CommandReconcile,
		},
		{
			Name:    string(CommandSweep),
			Summary: "Heartbeat resident claims still observed on the GPU; expire the rest (the resident-claim liveness driver)",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{commandtree.JSONOption()},
			},
			Handler: CommandSweep,
		},
		{
			Name:    string(CommandGC),
			Summary: "Prune terminal (released/expired/preempted) claims past terminal_retention",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{commandtree.JSONOption()},
			},
			Handler: CommandGC,
		},
		{
			Name:    string(CommandFit),
			Summary: "Evaluate enabled resources against host capacity; exit 1 carries an actionable non-fit verdict",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Options: []commandtree.OptionArg{{Name: "--simulate-host", ValueName: "facts", Description: "Override host facts: vram=8GiB[,backends=cuda+cpu][,compute=8.9]"}, commandtree.JSONOption()},
			},
			Handler: CommandFit,
		},
		{
			Name:    string(CommandFootprint),
			Summary: "List or reset durable measured footprint high-water marks",
			Group:   groupObserve,
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "action", Description: "list|reset"}},
				Options: []commandtree.OptionArg{
					{Name: "--resource", ValueName: "name", Description: "Filter or reset one resource"},
					{Name: "--rung", ValueName: "label", Description: "Reset only this rung of --resource"},
					{Name: "--tunables-key", ValueName: "key", Description: "Reset only this tunables key of --rung (e.g. num_parallel=2; empty for none)"},
					commandtree.JSONOption(),
				},
			},
			Handler: CommandFootprint,
		},
		{
			Name:    string(CommandPolicy),
			Summary: "Get or set tunable policy levers: policy {get,set} <key> [value]",
			Group:   groupPolicy,
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{
					{Name: "action", Description: "get|set"},
					{Name: "key", Description: "policy lever key (optional for get)"},
					{Name: "value", Description: "new value (set only)", Repeatable: true},
				},
				Options: []commandtree.OptionArg{commandtree.JSONOption()},
			},
			Handler: CommandPolicy,
		},
		{
			Name: string(CommandMaintenance), Summary: "Inspect or change the shared compute maintenance window", Group: groupPolicy,
			Args: commandtree.ArgSchema{
				Positionals: []commandtree.PositionalArg{{Name: "action", Description: "status|set|clear", Required: true}},
				Options: []commandtree.OptionArg{
					{Name: "--file", ValueName: "path", Description: "Override the installation maintenance file path."},
					{Name: "--start", ValueName: "RFC3339", Description: "Inclusive start time for set"},
					{Name: "--end", ValueName: "RFC3339", Description: "Exclusive end time for set"},
					{Name: "--allow-interactive", Description: "Pause deferred work while permitting interactive jobs"},
					{Name: "--unload-idle", ValueName: "resource=model", Repeatable: true, Description: "Release a named model as soon as its owner verifies it is idle"},
					commandtree.JSONOption(),
				},
			},
			Handler: CommandMaintenance,
		},
		{
			Name: string(CommandDiskReserve), Summary: "Atomically reserve a multi-filesystem disk job from a JSON request file", Group: groupClaims,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--request-file", ValueName: "path", Description: "JSON DiskJobRequest file"}, {Name: "--lease-file", ValueName: "path", Description: "Private 0600 file for lease credential"}, commandtree.JSONOption()}}, Handler: CommandDiskReserve,
		},
		{
			Name: string(CommandDiskHeartbeat), Summary: "Renew an active disk job lease using its private lease file", Group: groupClaims,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-file", ValueName: "path", Description: "Private disk job lease credential file"}, commandtree.JSONOption()}}, Handler: CommandDiskHeartbeat,
		},
		{
			Name: string(CommandDiskExtend), Summary: "Atomically extend a disk job lease before further growth", Group: groupClaims,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-file", ValueName: "path", Description: "Private disk job lease credential file"}, {Name: "--paths-file", ValueName: "path", Description: "JSON array of added/expanded paths"}, commandtree.JSONOption()}}, Handler: CommandDiskExtend,
		},
		{
			Name: string(CommandDiskComplete), Summary: "Complete a disk job after output and cleanup are verified", Group: groupClaims,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-file", ValueName: "path", Description: "Private disk job lease credential file"}, {Name: "--cleanup-verified", Description: "Assert output publication and temporary cleanup are verified"}, commandtree.JSONOption()}}, Handler: CommandDiskComplete,
		},
		{
			Name: string(CommandDiskList), Summary: "List durable disk jobs or refresh leased-filesystem headroom", Group: groupObserve,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--active", Description: "Only active disk jobs; first closes jobs whose producer exited past its heartbeat deadline (reconciled, cleanup unverified)"}, {Name: "--observe", Description: "Refresh aggregate headroom for every filesystem with an active disk lease; observational only, not an admission"}, commandtree.JSONOption()}}, Handler: CommandDiskList,
		},
		{
			Name: string(CommandDiskReconcile), Summary: "Release a stale disk job after process stop and cleanup verification", Group: groupObserve,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-id", ValueName: "id", Description: "Disk job lease id"}, {Name: "--process-stopped", Description: "Assert the owner process was stopped"}, {Name: "--cleanup-verified", Description: "Assert the owner paths were reconciled"}, commandtree.JSONOption()}}, Handler: CommandDiskReconcile,
		},
		{
			Name: string(CommandDiskObserve), Summary: "Observe free bytes and safe additional lease headroom", Group: groupObserve,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-file", ValueName: "path", Description: "Private disk job lease credential file"}, commandtree.JSONOption()}}, Handler: CommandDiskObserve,
		},
		{
			Name: string(CommandDiskSample), Summary: "Record an owner-measured path baseline/checkpoint, optionally extending atomically", Group: groupClaims,
			Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--lease-file", ValueName: "path", Description: "Private disk job lease credential file"}, {Name: "--path", ValueName: "path", Description: "Exact declared write path"}, {Name: "--bytes", ValueName: "n", Description: "Owner-measured current path bytes"}, {Name: "--extend-peak", ValueName: "n", Description: "Optional new total peak for this path"}, {Name: "--docker-container", ValueName: "name-or-id", Description: "Docker container authoritatively resolving an inaccessible host path"}, {Name: "--docker-destination", ValueName: "path", Description: "Container mount destination (omit only with --docker-upper-dir or --docker-root-dir)"}, {Name: "--docker-upper-dir", Description: "Resolve the container's daemon-reported writable upper directory"}, {Name: "--docker-root-dir", Description: "Resolve Docker daemon root for pre-provision admission"}, commandtree.JSONOption()}}, Handler: CommandDiskSample,
		},
		{
			Name: string(CommandResidency), Summary: "Persist or replay owner-measured model residency transitions", Group: groupObserve,
			Args: commandtree.ArgSchema{Positionals: []commandtree.PositionalArg{{Name: "action", Description: "begin|complete|reconcile|recover|get|history|open|release"}}, Options: []commandtree.OptionArg{{Name: "--request-file", ValueName: "path", Description: "Owner-authored transition JSON for begin/complete/reconcile/recover; exact owner/claim/model release JSON for release"}, {Name: "--transition-id", ValueName: "id", Description: "Exact transition identity for get/history"}, {Name: "--owner", ValueName: "id", Description: "Resource owner for read-only open transition lookup"}, commandtree.JSONOption()}}, Handler: CommandResidency,
		},
		deferSpec(), queueSpec(), runSpec(), usageSpec(), consumersSpec(),
	}
}

func ParseFitRequest(args []string) (capacityapp.FitRequest, error) {
	parsed, err := parse(CommandFit, "vrooli capacity fit", args)
	if err != nil {
		return capacityapp.FitRequest{}, err
	}
	raw := strings.TrimSpace(parsed.FlagValue("--simulate-host"))
	if raw == "" {
		return capacityapp.FitRequest{}, nil
	}
	out := capacityapp.FitRequest{}
	for _, field := range strings.Split(raw, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
		if !ok || strings.TrimSpace(value) == "" {
			return capacityapp.FitRequest{}, fmt.Errorf("invalid --simulate-host field %q", field)
		}
		switch strings.TrimSpace(key) {
		case "vram":
			bytes, err := parseBytes(value)
			if err != nil {
				return capacityapp.FitRequest{}, fmt.Errorf("invalid simulated vram: %w", err)
			}
			out.SimulatedVRAM = &bytes
		case "backends":
			value = strings.NewReplacer("|", "+", ";", "+").Replace(value)
			for _, backend := range strings.Split(value, "+") {
				if backend = strings.TrimSpace(backend); backend != "" {
					out.SimulatedBackends = append(out.SimulatedBackends, backend)
				}
			}
		case "compute":
			out.SimulatedCompute = strings.TrimSpace(value)
		default:
			return capacityapp.FitRequest{}, fmt.Errorf("unknown --simulate-host fact %q", key)
		}
	}
	if out.SimulatedVRAM == nil {
		return capacityapp.FitRequest{}, fmt.Errorf("--simulate-host requires vram=<size>")
	}
	return out, nil
}

func ParseFootprintRequest(args []string) (capacityapp.FootprintRequest, error) {
	parsed, err := parse(CommandFootprint, "vrooli capacity footprint", args)
	if err != nil {
		return capacityapp.FootprintRequest{}, err
	}
	if len(parsed.Positionals) != 1 || (parsed.Positionals[0] != "list" && parsed.Positionals[0] != "reset") {
		return capacityapp.FootprintRequest{}, fmt.Errorf("footprint requires exactly one action: list|reset")
	}
	req := capacityapp.FootprintRequest{Action: parsed.Positionals[0], Resource: parsed.FlagValue("--resource"), Rung: parsed.FlagValue("--rung")}
	if parsed.HasFlag("--tunables-key") {
		key := parsed.FlagValue("--tunables-key")
		req.TunablesKey = &key
	}
	if req.Action != "reset" && (req.Rung != "" || req.TunablesKey != nil) {
		return capacityapp.FootprintRequest{}, fmt.Errorf("--rung and --tunables-key narrow footprint reset only")
	}
	return req, nil
}

func parse(id CommandID, command string, args []string) (commandtree.ParsedArgs, error) {
	command = strings.TrimPrefix(strings.TrimSpace(command), "vrooli ")
	return commandtree.ParseArgs(command, commandHelpText(id), commandSpec(id).Args, args)
}

// ParseClaimRequest parses `vrooli capacity claim`.
func ParseClaimRequest(args []string) (capacityapp.ClaimRequest, error) {
	parsed, err := parse(CommandClaim, "vrooli capacity claim", args)
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	if strings.TrimSpace(parsed.FlagValue("--owner-id")) == "" {
		return capacityapp.ClaimRequest{}, clipolicy.UsageErrorf("capacity claim", "--owner-id is required (for example --owner-kind resource --owner-id image-tools:job-1)")
	}
	preferred, err := parseBytes(parsed.FlagValue("--preferred"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	floor, err := parseBytes(parsed.FlagValue("--floor"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	gpuIndex, err := parseOptionalInt(parsed.FlagValue("--gpu-index"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	ttl, err := parseTTL(parsed.FlagValue("--ttl"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	idleUnloadTTL, err := parseTTL(parsed.FlagValue("--idle-unload-ttl"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	idleGrace, err := parseTTL(parsed.FlagValue("--idle-grace"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	holderPID, err := parseHolderPID(parsed.FlagValue("--holder-pid"))
	if err != nil {
		return capacityapp.ClaimRequest{}, err
	}
	return capacityapp.ClaimRequest{
		OwnerKind:        parsed.FlagValue("--owner-kind"),
		OwnerID:          parsed.FlagValue("--owner-id"),
		InstanceID:       parsed.FlagValue("--instance-id"),
		ResourceKind:     parsed.FlagValue("--resource-kind"),
		GPUIndex:         gpuIndex,
		PreferredBytes:   preferred,
		FloorBytes:       floor,
		PriorityTier:     parsed.FlagValue("--priority"),
		NoReclaim:        parsed.HasFlag("--no-reclaim"),
		RequireAdmission: parsed.HasFlag("--require-admission"),
		Protected:        parsed.HasFlag("--protected"),
		YieldWhenIdle:    parsed.HasFlag("--yield-when-idle"),
		IdleUnloadTTL:    idleUnloadTTL,
		IdleGrace:        idleGrace,
		ProfileJSON:      parsed.FlagValue("--profile"),
		TTL:              ttl,
		HolderPID:        holderPID,
	}, nil
}

// parseHolderPID reads --holder-pid. Omitted is zero (no holder).
func parseHolderPID(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	pid, err := strconv.Atoi(value)
	if err != nil || pid <= 0 {
		return 0, clipolicy.UsageErrorf("capacity claim", "--holder-pid must be a positive process id, got %q", value)
	}
	return pid, nil
}

// ParseAdmitRequest parses a read-only `vrooli capacity admit` question.
func ParseAdmitRequest(args []string) (capacityapp.AdmitRequest, error) {
	parsed, err := parse(CommandAdmit, "vrooli capacity admit", args)
	if err != nil {
		return capacityapp.AdmitRequest{}, err
	}
	if strings.TrimSpace(parsed.FlagValue("--owner-id")) == "" {
		return capacityapp.AdmitRequest{}, clipolicy.UsageErrorf("capacity admit", "--owner-id is required (for example --owner-kind resource --owner-id ollaya)")
	}
	preferred, err := parseBytes(parsed.FlagValue("--preferred"))
	if err != nil {
		return capacityapp.AdmitRequest{}, err
	}
	floor, err := parseBytes(parsed.FlagValue("--floor"))
	if err != nil {
		return capacityapp.AdmitRequest{}, err
	}
	gpuIndex, err := parseOptionalInt(parsed.FlagValue("--gpu-index"))
	if err != nil {
		return capacityapp.AdmitRequest{}, err
	}
	return capacityapp.AdmitRequest{
		OwnerKind:      parsed.FlagValue("--owner-kind"),
		OwnerID:        parsed.FlagValue("--owner-id"),
		ResourceKind:   parsed.FlagValue("--resource-kind"),
		GPUIndex:       gpuIndex,
		PreferredBytes: preferred,
		FloorBytes:     floor,
		PriorityTier:   parsed.FlagValue("--priority"),
	}, nil
}

// ParseRefRequest parses a claim-id + generation + verb-specific flags.
func ParseRefRequest(id CommandID, command string, args []string) (capacityapp.Ref, error) {
	command = strings.TrimPrefix(strings.TrimSpace(command), "vrooli ")
	parsed, err := parse(id, command, args)
	if err != nil {
		return capacityapp.Ref{}, err
	}
	ref := capacityapp.Ref{
		ClaimID: parsed.FlagValue("--claim-id"),
		State:   parsed.FlagValue("--state"),
		ToStep:  parsed.FlagValue("--to"),
	}
	if strings.TrimSpace(ref.ClaimID) == "" {
		return capacityapp.Ref{}, clipolicy.UsageErrorf(command, "--claim-id is required")
	}
	if gen := parsed.FlagValue("--generation"); gen != "" {
		n, convErr := strconv.ParseInt(gen, 10, 64)
		if convErr != nil {
			return capacityapp.Ref{}, fmt.Errorf("invalid --generation %q: %w", gen, convErr)
		}
		ref.Generation = n
	}
	if amt := parsed.FlagValue("--amount"); amt != "" {
		n, convErr := parseBytes(amt)
		if convErr != nil {
			return capacityapp.Ref{}, convErr
		}
		ref.AmountByte = n
	}
	if ttl := parsed.FlagValue("--ttl"); ttl != "" {
		d, convErr := parseTTL(ttl)
		if convErr != nil {
			return capacityapp.Ref{}, convErr
		}
		ref.TTL = d
	}
	return ref, nil
}
