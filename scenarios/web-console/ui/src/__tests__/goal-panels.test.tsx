import { it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { GoalPanels } from "../components/GoalPanels";
import type { GoalRule, SessionGoal } from "../api/sessionGoal";
vi.mock("../components/launcher/useModelPolicy", () => ({
  useModelPolicy: () => ({
    choices: [
      { model: "local", displayName: "Local model", source: "local" },
      { model: "paid", displayName: "Paid", metered: true },
    ],
  }),
  choiceBlocked: () => false,
  VROOLI_CREDITS_SOURCE: "vrooli-credits",
}));
const rule: GoalRule = {
  id: "first",
  enabled: true,
  action: "suggest",
  agent: "codex",
  model: "",
  guidance: "Check edits",
  trigger: "conflict",
};
const goal: SessionGoal = {
  objective: "Build",
  turns: 3,
  status: "running",
  mode: "managed",
  history: [],
  updatedAt: "",
  settings: { rules: [rule], guidance: "Stay focused" },
};
function setup(page: "objective" | "settings" | "sessions", data = goal) {
  const props = {
    goal: data,
    view: { managed: true, builtin: false, revision: 2 },
    page,
    sessionId: "main",
    revision: 2,
    pending: false,
    markdown: (s: string) => s,
    commit: vi.fn().mockResolvedValue(undefined),
    openSession: vi.fn(),
    onBack: vi.fn(),
  };
  const { rerender } = render(<GoalPanels {...props} />);
  return {
    ...props,
    refresh: () => {
      rerender(
        <GoalPanels
          {...props}
          revision={3}
          goal={{ ...data, objective: "Latest" }}
        />,
      );
    },
  };
}
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const change = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
it("saves the objective and checklist with the original revision", async () => {
  const { commit } = setup("objective");
  click("Edit objective");
  change("Objective message", "Ship");
  click("Add item");
  change("Checklist item 1", "Verify");
  fireEvent.click(screen.getByRole("checkbox"));
  click("Save objective");
  await waitFor(() => {
    expect(commit).toHaveBeenCalledWith(
      {
        action: "edit",
        objective: "Ship",
        checklist: [{ text: "Verify", done: true }],
      },
      2,
    );
  });
});
it("retains drafts across refresh and blocks stale writes", () => {
  const { refresh, commit } = setup("objective");
  click("Edit objective");
  change("Objective message", "New");
  refresh();
  expect(screen.getByLabelText("Objective message")).toHaveValue("New");
  expect(screen.getByRole("button", { name: "Save objective" })).toBeDisabled();
  click("Reload latest");
  expect(screen.getByText("Latest")).toBeVisible();
  expect(commit).not.toHaveBeenCalled();
});
it("preserves rules when changing follow-up settings", async () => {
  const { commit } = setup("settings");
  change("Maximum per goal", "9");
  expect(screen.getByText("2 used · 7 remaining")).toBeVisible();
  click("Save settings");
  await waitFor(() => {
    expect(commit).toHaveBeenCalledWith(
      { action: "configure", settings: { ...goal.settings, maxFollowUps: 9 } },
      2,
    );
  });
});
it("adds an independent rule and prevents duplicate active triggers", async () => {
  const { commit } = setup("sessions");
  click("Add rule");
  change("When the agent reports", "conflict");
  expect(screen.getByRole("button", { name: "Save rules" })).toBeDisabled();
  change("When the agent reports", "tool");
  change("Then", "parallel");
  change("Model", "local");
  expect(screen.queryByText("Paid")).toBeNull();
  click("Save rules");
  await waitFor(() => {
    expect(commit).toHaveBeenCalledWith(
      {
        action: "configure",
        settings: {
          ...goal.settings,
          rules: [
            rule,
            expect.objectContaining({
              action: "parallel",
              trigger: "tool",
              model: "local",
            }),
          ],
        },
      },
      2,
    );
  });
});
it("opens the actual linked session and accepts a separate suggestion", async () => {
  const { openSession, commit } = setup("sessions", {
    ...goal,
    links: [
      {
        id: "a",
        rule,
        sessionId: "child-id",
        status: "linked",
        summary: "Child",
        at: "",
      },
      { id: "b", rule, status: "suggested", summary: "Review", at: "" },
    ],
  });
  click("Open session");
  expect(openSession).toHaveBeenCalledWith("child-id");
  click("Start session");
  await waitFor(() => {
    expect(commit).toHaveBeenCalledWith({ action: "branch", linkId: "b" }, 2);
  });
});
