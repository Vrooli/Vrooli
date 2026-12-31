import { createElement } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup } from "@testing-library/react";
import { AgentLaunchForm, createLaunchSchema } from "@vrooli/agent-launch";
import { renderWithProviders, expectNoA11yViolations } from "../../test-utils";

const schema = createLaunchSchema({
  id: "a11y",
  title: "Start an agent",
  groups: [
    { id: "mode", fields: [{ id: "mode", kind: "segmented", label: "Agent configuration mode", options: [{ value: "custom", label: "Custom Config" }, { value: "profile", label: "Use Profile" }], default: "custom" }] },
    { id: "custom", title: "Custom configuration", fields: [
      { id: "roleRef", kind: "select", label: "Execution Role", required: true, optionsFrom: "roles", emptyOptionLabel: "Choose a role…", visibleWhen: (v) => v.mode === "custom" },
      { id: "maxTurns", kind: "number", label: "Max Turns", default: 500, min: 1, max: 10000 },
      { id: "skip", kind: "checkbox", label: "Skip Permission Prompts" },
    ] },
    { id: "permissions", kind: "permission", title: "What this run may do", statements: [
      { id: "sandbox", decision: "info", title: "Runs in an isolated sandbox" },
      { id: "deny-push", decision: "deny", title: "Blocked — bash: git push" },
    ] },
  ],
});

const sources = { roles: [{ value: "code.default", label: "code.default — balanced coding" }] };

afterEach(cleanup);

describe("AgentLaunchForm accessibility", () => {
  it("has no axe violations in its ready state", async () => {
    const { container } = renderWithProviders(createElement(AgentLaunchForm, { schema, values: { mode: "custom", maxTurns: 500 }, sources }));
    expect(container).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("has no axe violations in its error state", async () => {
    const { container } = renderWithProviders(createElement(AgentLaunchForm, { schema, values: {}, sources, state: "error" }));
    await expectNoA11yViolations(container);
  });
});
