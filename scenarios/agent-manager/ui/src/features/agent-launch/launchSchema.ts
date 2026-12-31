// The Agent Manager launch schema.
//
// This is the single declaration of "what you configure when you start a run"
// in Mizar. It is rendered by the shared @vrooli/agent-launch form, validated
// by the shared schema engine, and its permission sheet is derived from the
// same coding-role and desired-permission catalogs the run will actually use.
import {
  createLaunchSchema,
  normalizeRoleCatalog,
  permissionSheet,
  type CatalogRole,
  type LaunchField,
  type PermissionCatalog,
  type PermissionStatement,
} from "@vrooli/agent-launch";
import type { AgentProfile } from "../../types";
import { ExecutionMode, RunMode } from "../../types";

export const AGENT_LAUNCH_MODE = { PROFILE: "profile", CUSTOM: "custom" } as const;

export const NETWORK_ACCESS_OPTIONS: Array<{ value: string; label: string }> = [
  { value: "default", label: "Default · local runner and isolated browser" },
  { value: "none", label: "None" },
  { value: "localhost", label: "Localhost" },
  { value: "full", label: "Full" },
];

export function browserPolicyHint(networkAccess: string | undefined): string {
  if (networkAccess === "none" || networkAccess === "localhost") {
    return "This network limit turns off automatic browser access for the run.";
  }
  return "The agent can browse websites and test local apps in an isolated browser. Personal tabs need your approval. You handle passwords and sign-ins.";
}

export const DEFAULT_MAX_TURNS = 500;
export const DEFAULT_TIMEOUT_MINUTES = 120;

export const agentManagerLaunchSchema = createLaunchSchema({
  id: "agent-manager-quick-run",
  title: "Agent",
  description: "Configure what the run does and what it may do. The role resolves its runner and model through resource-owned policy at run creation.",
  groups: [
    {
      id: "mode",
      fields: [
        {
          id: "mode",
          kind: "segmented",
          label: "Agent configuration mode",
          default: AGENT_LAUNCH_MODE.CUSTOM,
          testId: "quick-run-config-tabs",
          options: [
            { value: AGENT_LAUNCH_MODE.PROFILE, label: "Use Profile" },
            { value: AGENT_LAUNCH_MODE.CUSTOM, label: "Custom Config" },
          ],
        },
      ],
    },
    {
      id: "profile",
      title: "Saved profile",
      description: "A profile is a named, reusable role and policy bundling the team keeps on record.",
      slots: true,
      fields: [
        {
          id: "profileId",
          kind: "select",
          label: "Agent Profile",
          required: true,
          optionsFrom: "profiles",
          emptyOptionLabel: "Select a profile…",
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.PROFILE,
        },
      ],
    },
    {
      id: "custom",
      title: "Custom configuration",
      description: "Set the role, execution shape and limits for a one-off run.",
      slots: true,
      fields: [
        {
          id: "roleRef",
          kind: "select",
          label: "Execution Role",
          required: true,
          optionsFrom: "roles",
          emptyOptionLabel: "No active roles available",
          testId: "quick-run-role",
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "maxTurns",
          kind: "number",
          label: "Max Turns",
          default: DEFAULT_MAX_TURNS,
          min: 1,
          max: 10000,
          testId: "quick-run-max-turns",
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "timeoutMinutes",
          kind: "number",
          label: "Timeout (minutes)",
          default: DEFAULT_TIMEOUT_MINUTES,
          min: 1,
          max: 1440,
          testId: "quick-run-timeout-minutes",
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "runMode",
          kind: "select",
          label: "Run Mode",
          required: true,
          default: String(RunMode.SANDBOXED),
          testId: "quick-run-mode",
          options: [
            { value: String(RunMode.SANDBOXED), label: "Sandboxed — normal audit path (recommended)" },
            { value: String(RunMode.IN_PLACE), label: "In-place — operator escape hatch (bypasses provenance + review queue)" },
          ],
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "executionMode",
          kind: "select",
          label: "Execution Mode",
          required: true,
          default: String(ExecutionMode.CODEC_PIPE),
          options: [
            { value: String(ExecutionMode.CODEC_PIPE), label: "Codec-pipe — agent-manager owns the CLI process (default)" },
            { value: String(ExecutionMode.INTERACTIVE), label: "Interactive — real CLI in a live web-console session (in-place runs only)" },
          ],
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "skipPermissionPrompt",
          kind: "checkbox",
          label: "Skip Permission Prompts",
          help: "Declared denies still apply through the runner's own policy; this only stops per-action prompts from the agent CLI.",
          default: true,
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "networkAccess",
          kind: "select",
          label: "Network Access",
          default: "default",
          options: NETWORK_ACCESS_OPTIONS,
          testId: "quick-run-network",
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
        {
          id: "existingSandboxId",
          kind: "text",
          label: "Reuse Sandbox ID (optional)",
          placeholder: "UUID of an existing sandbox to reuse",
          help: "Only applies to sandboxed runs. The sandbox must match the task scope.",
          summary: false,
          visibleWhen: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM,
        },
      ],
    },
    {
      id: "permissions",
      kind: "permission",
      title: "What this run may do",
      description: "Read from the active coding-role and desired-permission catalogs. The run cannot act beyond this.",
      statements: [
        {
          id: "sandboxed",
          decision: "info",
          title: "Runs in an isolated sandbox",
          detail: "Changes go through provenance and the review queue before they reach your project.",
          when: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM && values.runMode === String(RunMode.SANDBOXED),
        },
        {
          id: "in-place",
          decision: "danger",
          title: "Works directly in your project (in-place)",
          detail: "This escape hatch bypasses provenance and the review queue. Only choose it when you are watching the run.",
          when: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM && values.runMode === String(RunMode.IN_PLACE),
        },
        {
          id: "no-network",
          decision: "info",
          title: "No network access",
          detail: "The run cannot reach the network or websites.",
          when: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM && (values.networkAccess === "none" || values.networkAccess === "localhost"),
        },
        {
          id: "full-network",
          decision: "warning",
          title: "Full network access",
          detail: "The run can reach any host. Grant this only when the task needs it.",
          when: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM && values.networkAccess === "full",
        },
        {
          id: "no-prompts",
          decision: "warning",
          title: "Per-action prompts are skipped",
          detail: "The agent will not ask before each action. Declared denies still block through the runner.",
          when: (values: Record<string, unknown>) => values.mode === AGENT_LAUNCH_MODE.CUSTOM && values.skipPermissionPrompt === true,
        },
      ],
    },
  ],
});

export type LaunchValues = {
  mode: string;
  profileId: string;
  roleRef: string;
  maxTurns: number | string;
  timeoutMinutes: number | string;
  runMode: string;
  executionMode: string;
  skipPermissionPrompt: boolean;
  networkAccess: string;
  existingSandboxId: string;
  [key: string]: unknown;
};

export function roleFieldOf(schema = agentManagerLaunchSchema): LaunchField | undefined {
  return schema.groups.flatMap((group) => group.fields).find((field) => field.id === "roleRef");
}

export function profileOptions(profiles: AgentProfile[]) {
  return profiles.map((profile) => ({ value: profile.id, label: `${profile.name} (${profile.roleRef})` }));
}

export function roleOptions(roleCatalog: ReturnType<typeof normalizeRoleCatalog>) {
  return roleCatalog.roles.map((role) => ({ value: role.roleRef, label: `${role.roleRef} — ${role.description || role.intent}` }));
}

export function selectedRole(roleCatalogRaw: unknown, roleRef: string): CatalogRole | null {
  const catalog = normalizeRoleCatalog(roleCatalogRaw ?? {});
  return catalog.roles.find((role) => role.roleRef === roleRef) ?? null;
}

export function permissionSheetFor(values: LaunchValues, role: CatalogRole | null, permissionCatalog: PermissionCatalog | null): PermissionStatement[] {
  const permissionGroup = agentManagerLaunchSchema.groups.find((group) => group.kind === "permission") ?? null;
  return permissionSheet({ permissionGroup, role, permissionCatalog, values });
}
