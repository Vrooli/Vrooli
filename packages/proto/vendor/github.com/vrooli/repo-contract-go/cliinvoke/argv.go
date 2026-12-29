package cliinvoke

// The argv catalog. Every supervisor-side invocation of the vrooli CLI is
// built here and nowhere else, so the invoker registry test in
// internal/cli/rootcli/invokers can parse the production argv of each site
// through the real root parser without any site retyping it. None of these
// argvs starts with a global flag: behavior switches travel as VROOLI_*
// environment variables that an older or newer CLI ignores harmlessly.

// ScenarioLifecycle returns `scenario <verb> <name> [--best-effort]`.
func ScenarioLifecycle(verb, scenario string, bestEffort bool) []string {
	argv := []string{"scenario", verb, scenario}
	if bestEffort {
		argv = append(argv, "--best-effort")
	}
	return argv
}

// ScenarioSetup returns `scenario setup <name>`.
func ScenarioSetup(scenario string) []string {
	return []string{"scenario", "setup", scenario}
}

// ScenarioRestartInstance returns `scenario restart <name> --instance <variant>`.
func ScenarioRestartInstance(scenario, variant string) []string {
	return []string{"scenario", "restart", scenario, "--instance", variant}
}

// ScenarioStatusJSON returns `scenario status <name> --json`.
func ScenarioStatusJSON(scenario string) []string {
	return []string{"scenario", "status", scenario, "--json"}
}

// ScenarioPort returns `scenario port <name> <key>`.
func ScenarioPort(scenario, key string) []string {
	return []string{"scenario", "port", scenario, key}
}

// ScenarioPortJSON returns `scenario port <name> <key> --json`.
func ScenarioPortJSON(scenario, key string) []string {
	return append(ScenarioPort(scenario, key), "--json")
}

// RuntimeSupervisorRun returns `runtime supervisor run`, the argv the native
// scheduler unit and the direct launcher share.
func RuntimeSupervisorRun() []string {
	return []string{"runtime", "supervisor", "run"}
}

// RuntimeInstanceInspect returns the argv that reads one lifecycle instance.
func RuntimeInstanceInspect(instance string) []string {
	return []string{"runtime", "instance", "inspect", instance, "--json"}
}

// AgentRecover returns the argv the autoheal API uses to hand a scenario to
// the recovery broker.
func AgentRecover(scenario, reason, requester string) []string {
	return []string{"agent", "recover", "--scenario", scenario, "--reason", reason, "--requester", requester}
}

// AgentLaunch returns the governed coding-agent launch argv. The existing
// `vrooli agent launch` command first attempts Agent Manager attachment and
// then falls back to the selected native runner, so recovery callers should
// use this builder instead of duplicating that ladder.
func AgentLaunch(runner, prompt, cwd string, claims []string) []string {
	argv := []string{"agent", "launch", "--runner", runner, "--prompt", prompt, "--cwd", cwd}
	for _, claim := range claims {
		if claim != "" {
			argv = append(argv, "--claim", claim)
		}
	}
	return argv
}

// Setup returns `setup` with an optional --json.
func Setup(jsonOutput bool) []string {
	if jsonOutput {
		return []string{"setup", "--json"}
	}
	return []string{"setup"}
}

// SetupStatusReadiness returns the readiness inspection argv the autoheal
// readiness check runs.
func SetupStatusReadiness() []string {
	return []string{"setup", "status", "--json", "--phase", "readiness"}
}

// DiagnosePort returns `diagnose-port <port> [scenario]`.
func DiagnosePort(port, scenario string) []string {
	argv := []string{"diagnose-port", port}
	if scenario != "" {
		argv = append(argv, scenario)
	}
	return argv
}

// VersionJSON returns `version --json`, the loop preflight's first probe.
func VersionJSON() []string {
	return []string{"version", "--json"}
}

// RuntimeLightingStatus reads typed lighting state without provisioning.
func RuntimeLightingStatus() []string  { return []string{"runtime", "lighting", "status", "--json"} }
func RuntimeLightingDisable() []string { return []string{"runtime", "lighting", "disable", "--json"} }
func RuntimeLightingSetup(source, version, digest, policy string) []string {
	return runtimeLightingSelection("setup", source, version, digest, policy)
}

func RuntimeLightingEnable(source, version, digest, policy string) []string {
	return runtimeLightingSelection("enable", source, version, digest, policy)
}

func runtimeLightingSelection(action, source, version, digest, policy string) []string {
	return []string{"runtime", "lighting", action, "--source", source, "--version", version, "--sha256", digest, "--device-policy-id", policy, "--json"}
}

func RuntimeLightingDevices() []string { return []string{"runtime", "lighting", "devices", "--json"} }
func RuntimeLightingPermissionPlan(ids []string) []string {
	argv := []string{"runtime", "lighting", "permissions", "plan"}
	for _, id := range ids {
		argv = append(argv, "--device-id", id)
	}
	return append(argv, "--json")
}

func RuntimeLightingPermissionApply(planID string) []string {
	return []string{"runtime", "lighting", "permissions", "apply", "--plan-id", planID, "--sudo-mode", "error", "--json"}
}

func RuntimeLightingPermissionRollback(planID string) []string {
	return []string{"runtime", "lighting", "permissions", "rollback", "--plan-id", planID, "--sudo-mode", "error", "--json"}
}

// NativeLightingQuiesce stops only the existing private lighting reconciler.
func NativeLightingQuiesce() []string { return []string{"__vrooli-native-lighting-quiesce"} }

// RuntimeLightingPrepare explicitly provisions headless native ownership.
func RuntimeLightingPrepare() []string { return []string{"runtime", "lighting", "prepare", "--json"} }

// NativeOperatorSupervisorRun starts the sole actual-operator lease supervisor
// inside the installed machine service. It accepts no caller args or source.
func NativeOperatorSupervisorRun() []string { return []string{"__vrooli-native-operator-supervisor"} }

// NativeOpenRGBSoftwareAcquire admits only the pinned OpenRGB SDA gateway.
func NativeOpenRGBSoftwareAcquire() []string {
	return []string{"__vrooli-native-openrgb-software-acquire"}
}
