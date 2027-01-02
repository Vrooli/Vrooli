import { renderWithProviders as render } from "../test-utils";
import { it, expect, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import FullScreenComposer from "../components/FullScreenComposer";
import KeyComboPicker from "../components/KeyComboPicker";
import { useSessionGoal } from "../components/SessionGoal";
import { useComposerDraft } from "../hooks/useComposerDraft";
import {
  GoalDisplayConflict,
  getGoal,
  updateGoal,
  type GoalView,
} from "../api/sessionGoal";
vi.mock("../api/sessionGoal", async (original) => ({
  ...(await original<typeof import("../api/sessionGoal")>()),
  getGoal: vi.fn(),
  updateGoal: vi.fn(),
}));
const openPreview = vi.fn();
function Harness({ attached = false }: { attached?: boolean }) {
  const draft = useComposerDraft("goal-tab");
  const [open, setOpen] = useState(false);
  const ui = useSessionGoal(
    "goal-tab",
    draft,
    () => {
      setOpen(true);
    },
    openPreview,
  );
  const onInput = () => {
    throw new Error("Goal leaked to terminal");
  };
  return (
    <>
      <button
        onClick={() => {
          draft.setValue("Test every platform");
        }}
      >
        Dictate
      </button>
      <button
        onClick={() => {
          setOpen(true);
        }}
      >
        Compose message
      </button>
      {ui.badge}
      <KeyComboPicker
        triggerLabel="More"
        goalControl={ui.more}
        onInput={onInput}
        showKeyCombos={false}
      />
      <FullScreenComposer
        open={open}
        attachments={
          attached
            ? [
                {
                  id: "a",
                  kind: "file",
                  name: "test.txt",
                  path: "/tmp/test.txt",
                  source: "host",
                  isDirectory: false,
                  sizeBytes: 12,
                },
              ]
            : []
        }
        resolveAttachmentPaths={() =>
          Promise.resolve(attached ? ["/tmp/test.txt"] : [])
        }
        onRemoveAttachment={() => {}}
        draft={draft}
        goalOption={ui.option}
        goalTask={ui.task}
        onClose={() => {
          ui.close();
          setOpen(false);
        }}
        onInput={onInput}
      />
      {ui.overlays}
    </>
  );
}
const initial: GoalView = { revision: 0, builtin: false, managed: true };
const running: GoalView & { goal: NonNullable<GoalView["goal"]> } = {
  ...initial,
  revision: 1,
  goal: {
    mode: "managed",
    objective: "Test every platform",
    status: "running",
    turns: 1,
    updatedAt: "2026-01-01T00:00:00Z",
    history: [],
    checks: [{ label: "Desktop", verified: true, detail: "Passed" }],
  },
};
it("converts a shared draft, keeps rejected input, and controls the accepted goal by revision", async () => {
  vi.mocked(getGoal).mockResolvedValue(initial);
  vi.mocked(updateGoal)
    .mockRejectedValueOnce(new Error("Try later"))
    .mockResolvedValueOnce(running)
    .mockResolvedValueOnce({
      ...running,
      revision: 2,
      goal: { ...running.goal, status: "paused" },
    })
    .mockResolvedValueOnce({
      ...running,
      revision: 3,
      goal: { ...running.goal, status: "stopped" },
    });
  render(<Harness />);
  fireEvent.click(screen.getByText("Dictate"));
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(await screen.findByText("Use draft as goal"));
  expect(screen.queryByText("How should this goal run?")).toBeNull();
  expect(screen.queryByText("Built-in")).toBeNull();
  const input = await screen.findByTestId("composer-input");
  input.focus();
  expect(input).toHaveFocus();
  fireEvent.click(await screen.findByText("Start goal"));
  expect(input).not.toHaveFocus();
  await screen.findByText("Try later");
  expect(screen.getByTestId("composer-input")).toHaveValue(
    "Test every platform",
  );
  fireEvent.click(screen.getByText("Start goal"));
  fireEvent.click(await screen.findByLabelText("Goal details · Running"));
  expect(updateGoal).toHaveBeenCalledWith("goal-tab", 0, {
    action: "start",
    mode: "managed",
    objective: "Test every platform",
  });
  fireEvent.click(await screen.findByText("Objective"));
  expect(await screen.findByText("Desktop")).toBeTruthy();
  fireEvent.click(screen.getByText("Activity"));
  fireEvent.click(screen.getByText("Pause"));
  await screen.findByText("Resume");
  expect(updateGoal).toHaveBeenCalledWith("goal-tab", 1, { action: "pause" });
  fireEvent.click(screen.getByLabelText("More actions"));
  fireEvent.click(screen.getByText("Stop"));
  fireEvent.click(screen.getByRole("button", { name: "Stop goal" }));
  await waitFor(() => {
    expect(screen.getByTestId("goal-status")).toHaveAccessibleName(
      "Goal details · Stopped",
    );
  });
  expect(updateGoal).toHaveBeenCalledWith("goal-tab", 2, { action: "stop" });
});

it("starts from the full composer and retains the resolved attachment and text after rejection", async () => {
  vi.mocked(getGoal).mockResolvedValue({ ...initial, builtin: true });
  vi.mocked(updateGoal).mockRejectedValueOnce(new Error("Busy"));
  render(<Harness attached />);
  fireEvent.click(screen.getByText("Compose message"));
  fireEvent.click(await screen.findByTestId("composer-goal"));
  fireEvent.click(await screen.findByText("Built-in"));
  fireEvent.change(screen.getByTestId("composer-input"), {
    target: { value: "Review this" },
  });
  fireEvent.click(screen.getByTestId("composer-send"));
  await screen.findByText("Busy");
  expect(updateGoal).toHaveBeenLastCalledWith("goal-tab", 0, {
    action: "start",
    mode: "builtin",
    objective: "Review this /tmp/test.txt",
  });
  expect(screen.getByTestId("composer-input")).toHaveValue("Review this");
  expect(screen.getByTestId("composer-attachment-tray")).toBeTruthy();
});

it.each(["managed", "builtin"] as const)(
  "toggles the only available mode (%s) without a dialog or draft loss",
  async (mode) => {
    vi.mocked(getGoal).mockResolvedValue({
      revision: 0,
      managed: mode === "managed",
      builtin: mode === "builtin",
    });
    render(<Harness />);
    fireEvent.click(screen.getByText("Compose message"));
    const toggle = await screen.findByTestId("composer-goal");
    fireEvent.change(screen.getByTestId("composer-input"), {
      target: { value: "A draft" },
    });
    expect(toggle).not.toHaveAttribute("aria-haspopup");
    fireEvent.click(toggle);
    await screen.findByText("Start goal");
    expect(screen.queryByText("How should this goal run?")).toBeNull();
    fireEvent.click(toggle);
    expect(screen.queryByText("Start goal")).toBeNull();
    expect(screen.getByTestId("composer-input")).toHaveValue("A draft");
  },
);

it("opens goal paths in the owning session and dismisses the drawer", async () => {
  vi.mocked(getGoal).mockResolvedValue({
    ...running,
    goal: {
      ...running.goal,
      objective: "**Check** /tmp/plan.md and `README.md`",
    },
  });
  render(<Harness />);
  fireEvent.click(await screen.findByLabelText("Goal details · Running"));
  fireEvent.click(await screen.findByText("Objective"));
  expect((await screen.findByText("Check")).tagName).toBe("STRONG");
  fireEvent.click(screen.getByRole("link"));
  expect(openPreview).toHaveBeenCalledWith(
    "goal-tab",
    "/tmp/plan.md",
    "message_link",
  );
  await waitFor(() => {
    expect(screen.queryByTestId("goal-page")).toBeNull();
  });
  fireEvent.click(screen.getByLabelText("Goal details · Running"));
  fireEvent.click(await screen.findByText("Objective"));
  fireEvent.click(await screen.findByText("README.md"));
  expect(openPreview).toHaveBeenCalledWith(
    "goal-tab",
    "README.md",
    "inline_code",
  );
});

it("starts a goal from toolbar actions without occupying header space", async () => {
  vi.mocked(getGoal).mockResolvedValue(initial);
  render(<Harness />);
  expect(screen.queryByRole("button", { name: "New goal" })).toBeNull();
  expect(screen.queryByTestId("goal-status")).toBeNull();
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(await screen.findByText("New goal"));
  expect(await screen.findByText("Start goal")).toBeInTheDocument();
});

it("explains unavailable goals from toolbar actions", async () => {
  vi.mocked(getGoal).mockResolvedValue({
    ...initial,
    managed: false,
    reason: "Only a live session can run a goal",
  });
  render(<Harness />);
  expect(screen.queryByRole("button", { name: "New goal" })).toBeNull();
  expect(screen.queryByTestId("goal-status")).toBeNull();
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(await screen.findByText("New goal"));
  await screen.findByText("Only a live session can run a goal");
  vi.mocked(getGoal).mockResolvedValue({ ...initial, builtin: true });
  fireEvent.click(screen.getByText("Try again"));
  await screen.findByText("Goals are available in this session.");
  fireEvent.click(
    within(screen.getByTestId("goal-availability")).getByRole("button", {
      name: "New goal",
    }),
  );
  await screen.findByText("How should this goal run?");
});

it("keeps a failed goal lookup recoverable from toolbar actions", async () => {
  vi.mocked(getGoal).mockRejectedValue(new Error("offline"));
  render(<Harness />);
  expect(screen.queryByRole("button", { name: "New goal" })).toBeNull();
  expect(screen.queryByTestId("goal-status")).toBeNull();
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(await screen.findByText("New goal"));
  await screen.findByText(/Couldn’t check goals/);
  expect(screen.getByText("Try again")).toBeEnabled();
});

it.each([true, false])(
  "offers continuation on stalls and limits completion to evidence review (%s)",
  async (review) => {
    const stalled: GoalView = {
      ...running,
      goal: {
        ...running.goal,
        status: "stalled",
        checks: review
          ? [
              {
                label: "Review reported result",
                verified: false,
                detail: "Major slice delivered. Remaining direction.",
              },
            ]
          : [],
      },
    };
    vi.mocked(getGoal).mockResolvedValue(stalled);
    vi.mocked(updateGoal).mockResolvedValue(running);
    render(<Harness />);
    fireEvent.click(await screen.findByTestId("goal-status"));
    const keep = await screen.findByText(review ? "Keep working" : "Continue");
    expect(!!screen.queryByText("Mark complete")).toBe(review);
    expect(!!screen.queryByText("Is the goal met?")).toBe(review);
    fireEvent.click(keep);
    await waitFor(() => {
      expect(updateGoal).toHaveBeenLastCalledWith("goal-tab", 1, {
        action: "guide",
        message: expect.stringContaining("not complete"),
      });
    });
  },
);

it("keeps next steps visible alongside history for a long objective", async () => {
  const reason = "No new settled reply was found. Check the conversation.";
  const goal = {
    ...running.goal,
    status: "stalled" as const,
    reason,
    turns: 2,
    checks: [],
    objective:
      "Please drive forward our project ambitiously to fully achieve the intent of everything in this conversation. ".repeat(
        30,
      ),
    history: [
      { action: "Needs review", detail: reason, at: running.goal.updatedAt },
      {
        action: "Turn 2",
        detail: "Sent the next step to this conversation.",
        at: running.goal.updatedAt,
      },
    ],
  };
  vi.mocked(getGoal).mockResolvedValue({ ...running, goal });
  render(<Harness />);
  fireEvent.click(await screen.findByTestId("goal-status"));
  expect(await screen.findByText("Needs review")).toBeVisible();
  expect(screen.getByText("Turn 2")).toBeVisible();
  expect(screen.queryByText(goal.objective)).toBeNull();
  expect(screen.queryByText("Reconnect OpenCode and continue")).toBeNull();
  expect(screen.getByText("Continue")).toBeVisible();
});

it.each([
  ["recover", "Reconnect OpenCode and continue"],
  ["complete", "Mark complete"],
] as const)(
  "submits %s only after the operator selects it on the stalled revision",
  async (action, label) => {
    const stalled: GoalView = {
      ...running,
      revision: 17,
      goal: {
        ...running.goal,
        status: "stalled",
        reason:
          action === "recover"
            ? "No new settled reply was found."
            : "Review the reported result.",
        checks:
          action === "recover"
            ? []
            : [
                {
                  label: "Inspect the artifact",
                  verified: false,
                  detail: "Awaiting review",
                },
              ],
      },
    };
    vi.mocked(getGoal).mockResolvedValue(stalled);
    vi.mocked(updateGoal)
      .mockClear()
      .mockResolvedValue({
        ...running,
        revision: 18,
        goal: {
          ...running.goal,
          status: action === "complete" ? "completed" : "running",
        },
      });
    render(<Harness />);
    fireEvent.click(await screen.findByTestId("goal-status"));
    const button = await screen.findByText(label);
    expect(updateGoal).not.toHaveBeenCalled();
    fireEvent.click(button);
    await waitFor(() => {
      expect(updateGoal).toHaveBeenCalledWith("goal-tab", 17, { action });
    });
    expect(updateGoal).toHaveBeenCalledTimes(1);
  },
);

it("keeps new guidance in the composer when the goal revision changed", async () => {
  vi.mocked(getGoal).mockResolvedValue(running);
  vi.mocked(updateGoal).mockRejectedValueOnce(new Error("Goal changed"));
  render(<Harness />);
  fireEvent.click(await screen.findByTestId("goal-status"));
  fireEvent.click(await screen.findByText("Guide"));
  const input = await screen.findByTestId("composer-input");
  fireEvent.change(input, {
    target: { value: "Keep the original acceptance checks" },
  });
  fireEvent.click(screen.getByTestId("composer-send"));
  await screen.findByText("Goal changed");
  expect(input).toHaveValue("Keep the original acceptance checks");
  expect(updateGoal).toHaveBeenLastCalledWith("goal-tab", 1, {
    action: "guide",
    message: "Keep the original acceptance checks",
  });
});

it("returns to a plain message without losing a draft when both goal modes exist", async () => {
  vi.mocked(getGoal).mockResolvedValue({ ...initial, builtin: true });
  vi.mocked(updateGoal).mockClear();
  render(<Harness />);
  fireEvent.click(screen.getByText("Dictate"));
  fireEvent.click(screen.getByText("Compose message"));
  const toggle = await screen.findByTestId("composer-goal");
  fireEvent.click(toggle);
  const picker = await screen.findByTestId("goal-method");
  fireEvent.click(within(picker).getByLabelText("Close"));
  await waitFor(() => {
    expect(screen.queryByText("How should this goal run?")).toBeNull();
  });
  fireEvent.click(toggle);
  fireEvent.click(await screen.findByText("Built-in"));
  await screen.findByText("Start goal");
  fireEvent.click(toggle);
  fireEvent.click(await screen.findByText("Switch back to message"));
  expect(toggle).toHaveAttribute("aria-pressed", "false");
  expect(screen.getByTestId("composer-input")).toHaveValue(
    "Test every platform",
  );
  expect(updateGoal).not.toHaveBeenCalled();
});

it("inspects the last goal without starting another one", async () => {
  vi.mocked(getGoal).mockResolvedValue({
    ...running,
    builtin: true,
    goal: { ...running.goal, status: "completed" },
  });
  vi.mocked(updateGoal).mockClear();
  render(<Harness />);
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(await screen.findByText("New goal"));
  fireEvent.click(await screen.findByText("Last goal details"));
  expect(await screen.findByText("Test every platform")).toBeVisible();
  expect(updateGoal).not.toHaveBeenCalled();
});

it("tracks a submitted OpenCode message without sending fresh guidance", async () => {
  const stalled: GoalView = {
    ...running,
    canTrack: true,
    recent: [
      {
        action: "Agent requested another turn",
        at: running.goal.updatedAt,
        detail: "Review the next film",
      },
    ],
    goal: { ...running.goal, status: "stalled", checks: [] },
  };
  vi.mocked(getGoal).mockResolvedValue(stalled);
  vi.mocked(updateGoal).mockResolvedValue(running);
  render(<Harness />);
  fireEvent.click(await screen.findByTestId("goal-status"));
  expect(await screen.findByText("Review the next film")).toBeVisible();
  expect(screen.queryByText("Resume")).toBeNull();
  fireEvent.click(await screen.findByText("Resume from reply"));
  await waitFor(() => {
    expect(updateGoal).toHaveBeenLastCalledWith("goal-tab", 1, {
      action: "track",
    });
  });
});

it("groups activity by local day and reaches branch rules directly from Sessions", async () => {
  const history = [
    {
      at: "2026-02-04T12:00:00Z",
      action: "Turn 3",
      detail: "Checked playback",
    },
    { at: "2026-02-04T11:59:00Z", action: "Turn 2", detail: "Updated player" },
    {
      at: "2026-02-01T12:00:00Z",
      action: "Turn 1",
      detail: "Started research",
    },
  ];
  vi.mocked(getGoal).mockResolvedValue({
    ...running,
    goal: { ...running.goal, history },
  });
  vi.mocked(updateGoal).mockClear();
  render(<Harness />);
  fireEvent.click(await screen.findByTestId("goal-status"));
  const drawer = within(await screen.findByTestId("goal-page"));
  expect(drawer.getAllByRole("heading", { level: 4 })).toHaveLength(2);
  expect(drawer.getByText("Started research")).toBeVisible();
  fireEvent.click(drawer.getByText("Sessions"));
  expect(drawer.getByRole("button", { name: "Add rule" })).toBeEnabled();
  fireEvent.click(drawer.getByLabelText("Goal settings"));
  expect(drawer.getByLabelText(/Maximum per goal/)).toBeVisible();
  fireEvent.click(drawer.getByLabelText("Back to goal"));
  expect(drawer.getByText("Checked playback")).toBeVisible();
  expect(updateGoal).not.toHaveBeenCalled();
});

it.each([true, false])(
  "requires explicit one-send display confirmation (%s)",
  async (accept) => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(accept);
    vi.mocked(getGoal).mockResolvedValue({
      ...running,
      goal: { ...running.goal, status: "stalled" },
    });
    vi.mocked(updateGoal)
      .mockClear()
      .mockRejectedValueOnce(new GoalDisplayConflict("turn"))
      .mockResolvedValue(running);
    render(<Harness />);
    fireEvent.click(await screen.findByTestId("goal-status"));
    fireEvent.click(await screen.findByText("Continue"));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(updateGoal).toHaveBeenCalledTimes(accept ? 2 : 1);
    if (accept)
      expect(updateGoal).toHaveBeenLastCalledWith("goal-tab", 1, {
        ...vi.mocked(updateGoal).mock.calls[0]![2],
        displayConfirmation: "turn",
      });
    else
      expect(await screen.findByRole("alert")).toHaveTextContent(
        "No message was sent",
      );
    confirm.mockRestore();
  },
);

it("shows resume immediately and keeps progress through the manager handoff", async () => {
  vi.mocked(getGoal).mockResolvedValue({
    ...running,
    goal: { ...running.goal, status: "paused" },
  });
  let finish!: (view: GoalView) => void;
  vi.mocked(updateGoal).mockReturnValueOnce(new Promise<GoalView>((resolve) => {
    finish = resolve;
  }));
  render(<Harness />);
  const badge = await screen.findByTestId("goal-status");
  fireEvent.click(badge);
  fireEvent.click(await screen.findByText("Resume"));
  expect(badge).toHaveAccessibleName("Goal details · Resuming goal");
  expect(badge).toHaveAttribute("aria-busy", "true");
  finish({ ...running, revision: 2, progress: "Checking reply" });
  await waitFor(() => expect(badge).toHaveAccessibleName("Goal details · Checking reply"));
});
