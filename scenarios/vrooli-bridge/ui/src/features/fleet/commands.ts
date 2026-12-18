export const DEFAULT_INSTALL_BASE =
  "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install";

export function posixArg(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

export function powershellArg(value: string): string {
  return `'${value.replace(/'/g, "''")}'`;
}

interface NodeCommandInput {
  url: string;
  name: string;
  profile: string;
  base: string;
}

function normalizeNodeCommandInput(
  controlPlaneUrl: string,
  nodeName: string,
  profile: string | undefined,
  installBase: string | undefined,
): NodeCommandInput {
  return {
    url: controlPlaneUrl.trim() || "<CONTROL_PLANE_URL>",
    name: nodeName.trim(),
    profile: (profile ?? "").trim() || "minimal",
    base: (installBase ?? DEFAULT_INSTALL_BASE).trim().replace(/\/$/, "") || DEFAULT_INSTALL_BASE,
  };
}

function unixJoinArguments(input: NodeCommandInput): string {
  const name = input.name ? ` --node-name ${posixArg(input.name)}` : "";
  return `--control-plane-url ${posixArg(input.url)} --profile ${posixArg(input.profile)}${name}`;
}

function windowsJoinArguments(input: NodeCommandInput): string {
  const name = input.name ? ` -NodeName ${powershellArg(input.name)}` : "";
  return `-ControlPlaneUrl ${powershellArg(input.url)} -Profile ${powershellArg(input.profile)}${name}`;
}

function installScriptUrl(input: NodeCommandInput, target: "unix" | "windows"): string {
  return `${input.base}/install.${target === "windows" ? "ps1" : "sh"}`;
}

function windowsNodeCommand(input: NodeCommandInput, envAssignments: string[] = []): string {
  const script = `${input.base}/bridge-node.ps1`;
  // Keep the wrapper and the installer it downloads on the same release base,
  // including fork/self-hosted readiness endpoints.
  const assignments = [
    `$env:VROOLI_INSTALL_SCRIPT_URL = ${powershellArg(installScriptUrl(input, "windows"))}`,
    ...envAssignments,
  ];
  return [
    ...assignments,
    `irm ${script} -OutFile "$env:TEMP\\vrooli-bridge-node.ps1"`,
    `& "$env:TEMP\\vrooli-bridge-node.ps1" ${windowsJoinArguments(input)}`,
  ].join("; ");
}

function unixNodeCommand(input: NodeCommandInput, envAssignments: string[] = []): string {
  const script = `${input.base}/bridge-node.sh`;
  const assignments = [
    `VROOLI_INSTALL_SCRIPT_URL=${posixArg(installScriptUrl(input, "unix"))}`,
    ...envAssignments,
  ].join(" ");
  return `curl -fsSL ${script} | ${assignments} sh -s -- ${unixJoinArguments(input)}`;
}

/** Exact copyable machine-side command for the selected OS. */
export function buildJoinCommand(
  target: "unix" | "windows",
  controlPlaneUrl: string,
  nodeName: string,
  installBase = DEFAULT_INSTALL_BASE,
  profile = "minimal",
): string {
  const input = normalizeNodeCommandInput(controlPlaneUrl, nodeName, profile, installBase);
  if (target === "windows") {
    return windowsNodeCommand(input);
  }
  return unixNodeCommand(input);
}

export interface PairingCodeCommands {
  unix: string;
  windows: string;
}

/**
 * Exact node-side join commands for an owner-minted one-time code. The code is
 * passed through the environment rather than argv, matching the security
 * contract of the bootstrap and join engine.
 */
export function buildPairingCodeCommands(input: {
  code: string;
  controlPlaneUrl: string;
  nodeName?: string;
  installBase?: string;
  profile?: string;
}): PairingCodeCommands {
  const commandInput = normalizeNodeCommandInput(
    input.controlPlaneUrl,
    input.nodeName ?? "",
    input.profile,
    input.installBase,
  );
  return {
    unix: unixNodeCommand(commandInput, [`BRIDGE_PAIRING_CODE=${posixArg(input.code)}`]),
    windows: windowsNodeCommand(commandInput, [`$env:BRIDGE_PAIRING_CODE = ${powershellArg(input.code)}`]),
  };
}
