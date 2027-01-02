import { createElement, useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AgentLaunchForm, PermissionSheet, createLaunchSchema, type AgentLaunchSchema } from "@vrooli/agent-launch";
import { renderWithProviders } from "../../test-utils";

const schema: AgentLaunchSchema = createLaunchSchema({
  id: "test-launch",
  title: "Start an agent",
  description: "Configure the run.",
  groups: [
    {
      id: "mode",
      fields: [
        {
          id: "mode",
          kind: "segmented",
          label: "Agent configuration mode",
          options: [
            { value: "profile", label: "Use Profile" },
            { value: "custom", label: "Custom Config" },
          ],
          default: "custom",
        },
      ],
    },
    {
      id: "custom",
      title: "Custom configuration",
      fields: [
        { id: "roleRef", kind: "select", label: "Execution Role", required: true, optionsFrom: "roles", emptyOptionLabel: "Choose a role…", visibleWhen: (v) => v.mode === "custom" },
        { id: "maxTurns", kind: "number", label: "Max Turns", default: 500, min: 1, max: 10000 },
        { id: "skip", kind: "checkbox", label: "Skip Permission Prompts", default: false },
      ],
    },
    {
      id: "permissions",
      kind: "permission",
      title: "What this run may do",
      statements: [
        { id: "sandbox", decision: "info", title: "Runs in an isolated sandbox" },
        { id: "danger", decision: "danger", title: "Can delete files", when: (v) => v.skip === true },
      ],
    },
  ],
});

const sources = { roles: [{ value: "code.default", label: "code.default — balanced coding" }] };

/** A controlled host, like the real adoption: values live in the parent. */
function Stateful({ values: initialValues, onValuesChange, onSubmit, ...rest }: { values: Record<string, unknown>; onValuesChange?: (next: Record<string, unknown>) => void; onSubmit?: (values: Record<string, unknown>) => void; [key: string]: unknown }) {
  const [values, setValues] = useState(initialValues);
  return createElement(AgentLaunchForm, {
    schema,
    sources,
    ...rest,
    values,
    onSubmit,
    onValuesChange: (next: Record<string, unknown>) => {
      setValues(next);
      onValuesChange?.(next);
    },
  });
}

function renderForm(overrides: Record<string, unknown> = {}, values: Record<string, unknown> = { mode: "custom", maxTurns: 500, skip: false }) {
  const onValuesChange = vi.fn();
  const onSubmit = vi.fn();
  const result = renderWithProviders(createElement(Stateful, { values, onValuesChange, onSubmit, ...overrides }));
  return { onValuesChange, onSubmit, ...result };
}

describe("AgentLaunchForm", () => {
  it("renders the schema: title, groups, labelled fields and the permission sheet", () => {
    renderForm();
    expect(screen.getByRole("heading", { name: "Start an agent" })).toBeInTheDocument();
    expect(screen.getByLabelText(/Execution Role/)).toBeInTheDocument();
    expect(screen.getByLabelText("Max Turns")).toHaveValue(500);
    expect(screen.getByLabelText("Skip Permission Prompts")).toBeInTheDocument();
    const permissions = screen.getByTestId("agent-launch-permissions-permissions");
    expect(within(permissions).getByText("Runs in an isolated sandbox")).toBeInTheDocument();
    expect(within(permissions).queryByText("Can delete files")).toBeNull();
  });

  it("shows a value-dependent permission statement only when its condition holds", () => {
    renderForm({}, { mode: "custom", maxTurns: 500, skip: true });
    expect(screen.getByText("Can delete files")).toBeInTheDocument();
  });

  it("changing a field reports the whole next values object", async () => {
    const user = userEvent.setup();
    const { onValuesChange } = renderForm();
    await user.selectOptions(screen.getByLabelText(/Execution Role/), "code.default");
    expect(onValuesChange).toHaveBeenLastCalledWith(expect.objectContaining({ roleRef: "code.default", mode: "custom" }));
  });

  it("moves the segmented selection with the arrow keys", () => {
    renderForm();
    const custom = screen.getByRole("tab", { name: "Custom Config" });
    fireEvent.keyDown(custom, { key: "ArrowLeft" });
    expect(screen.getByRole("tab", { name: "Use Profile" })).toHaveAttribute("aria-selected", "true");
  });

  it("blocks submission on an unmet requirement, focuses the field and announces the error", async () => {
    const user = userEvent.setup();
    const { onSubmit } = renderForm();
    await user.click(screen.getByTestId("agent-launch-submit"));
    expect(onSubmit).not.toHaveBeenCalled();
    const role = screen.getByLabelText(/Execution Role/);
    expect(role).toHaveAttribute("aria-invalid", "true");
    expect(role).toHaveFocus();
    expect(screen.getByRole("alert")).toHaveTextContent("Execution Role is required.");
  });

  it("submits the resolved values once the requirement is met", async () => {
    const user = userEvent.setup();
    const { onSubmit } = renderForm();
    await user.selectOptions(screen.getByLabelText(/Execution Role/), "code.default");
    await user.click(screen.getByTestId("agent-launch-submit"));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ roleRef: "code.default" }));
  });

  it("renders empty, loading, error and disabled states with their reason", () => {
    const { unmount } = renderForm({ state: "empty", emptyTitle: "No targets" });
    expect(screen.getByText("No targets")).toBeInTheDocument();
    unmount();

    renderForm({ state: "loading", loadingLabel: "Warming up" });
    expect(screen.getByText("Warming up")).toBeInTheDocument();
    unmount();

    const onRetry = vi.fn();
    renderForm({ state: "error", onRetry });
    expect(screen.getByRole("alert")).toHaveTextContent("Could not load launch options");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalled();
    unmount();

    renderForm({ state: "disabled", disabledReason: "No machine is available" });
    expect(screen.getByText("No machine is available")).toBeInTheDocument();
    expect(screen.getByLabelText("Max Turns")).toBeDisabled();
  });

  it("reports busy on the submit action", () => {
    renderForm({ busy: true, submitLabel: "Start Run", busyLabel: "Starting…" });
    const submit = screen.getByTestId("agent-launch-submit");
    expect(submit).toHaveTextContent("Starting…");
    expect(submit).toHaveAttribute("aria-busy", "true");
    expect(submit).toBeDisabled();
  });

  it("PermissionSheet shows decision counts", () => {
    renderWithProviders(
      createElement(PermissionSheet, {
        statements: [
          { id: "a", decision: "allow", tone: "success", title: "Read", detail: null, source: "catalog" },
          { id: "b", decision: "deny", tone: "danger", title: "Push", detail: null, source: "catalog" },
        ],
        counts: { allow: 1, ask: 0, deny: 1, info: 0 },
      }),
    );
    expect(screen.getByText("1 allowed")).toBeInTheDocument();
    expect(screen.getByText("1 blocked")).toBeInTheDocument();
  });
});
