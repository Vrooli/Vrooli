// Standalone preview of the shared agent-launch form, for screenshots only.
// Bundled with esbuild; not part of the app build.
import React from "react";
import { createRoot } from "react-dom/client";
import { AgentLaunchForm, PermissionSheet, normalizePermissionCatalog, normalizeRoleCatalog } from "@vrooli/agent-launch";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import {
  AGENT_LAUNCH_MODE,
  agentManagerLaunchSchema,
  permissionSheetFor,
  profileOptions,
  roleOptions,
  selectedRole,
} from "../src/features/agent-launch/launchSchema";
import roleCatalogRaw from "../../config/role-policy-catalog.json";
import permissionCatalogRaw from "../../config/permission-policy-catalog.json";

const roleCatalog = normalizeRoleCatalog(roleCatalogRaw);
const permissionCatalog = normalizePermissionCatalog(permissionCatalogRaw);
const profiles = [
  { id: "p1", name: "Reliable Investigator", roleRef: "code.inspection", description: "Read-only inspection and review evidence." },
];

const customValues = {
  mode: AGENT_LAUNCH_MODE.CUSTOM,
  profileId: "",
  roleRef: "code.default",
  maxTurns: 500,
  timeoutMinutes: 120,
  runMode: "1",
  executionMode: "1",
  skipPermissionPrompt: true,
  networkAccess: "default",
  existingSandboxId: "",
};

const profileValues = { ...customValues, mode: AGENT_LAUNCH_MODE.PROFILE, profileId: "p1" };

function Frame({ label, children }) {
  return (
    <div className="frame">
      <p className="frame-label">{label}</p>
      <div className="frame-card">{children}</div>
    </div>
  );
}

function Preview() {
  const role = selectedRole(roleCatalogRaw, customValues.roleRef);
  const statements = permissionSheetFor(customValues, role, permissionCatalog);
  return (
    <div className="page">
      <header className="page-head">
        <h1>Start an agent — the shared launch form</h1>
        <p>One data-driven component, driven by the coding-role and desired-permission catalogs.</p>
      </header>
      <Frame label="Custom configuration, with the permission sheet inline">
        <AgentLaunchForm
          schema={agentManagerLaunchSchema}
          values={customValues}
          sources={{
            profiles: profileOptions(profiles as never),
            roles: roleOptions(roleCatalog),
            roleCatalog,
            permissionCatalog,
            roleFieldId: "roleRef",
          }}
          state="ready"
          testId="preview-custom"
        />
      </Frame>
      <Frame label="Loading state">
        <AgentLaunchForm schema={agentManagerLaunchSchema} values={customValues} state="loading" />
      </Frame>
      <Frame label="The review step's permission sheet, on its own">
        <PermissionSheet
          title="What this run may do"
          description="Derived from the active coding-role and desired-permission catalogs. The run cannot act beyond this."
          statements={statements}
          counts={{ allow: 0, ask: 0, deny: 0, info: 0 }}
        />
      </Frame>
    </div>
  );
}

const root = createRoot(document.getElementById("root"));
root.render(
  <React.StrictMode>
    <BaseStyles />
    <Preview />
  </React.StrictMode>,
);
