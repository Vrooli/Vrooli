import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useRef, useState } from "react";
import { afterEach, expect, it, vi } from "vitest";
import { TargetScreenshotHistory, type ScreenshotCheckpoint } from "./TargetScreenshotHistory";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("loads authorized thumbnails in view, reuses the selected image, and scrubs to the Live edge", async () => {
  const checkpoint: ScreenshotCheckpoint = {
    id: "oldest", agent_run_id: "12345678-1234-4321-8123-123456789abc", action: "attached",
    captured_at: "2026-11-28T16:00:00Z", width: 1080, height: 2270, availability: "available",
  };
  const checkpoints: ScreenshotCheckpoint[] = [checkpoint,
    { ...checkpoint, id: "withheld", action: "tap", availability: "withheld" },
    { ...checkpoint, id: "latest", action: "navigate" },
  ];
  let reportVisibility: (entries: Pick<IntersectionObserverEntry, "target" | "isIntersecting">[]) => void = () => undefined;
  const observe = vi.fn();
  vi.stubGlobal("IntersectionObserver", class {
    constructor(callback: typeof reportVisibility) { reportVisibility = callback; }
    observe(target: Element) { observe(target); }
    disconnect() {}
  });
  const create = vi.fn(() => "blob:protected");
  const revoke = vi.fn();
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = create;
    static revokeObjectURL = revoke;
  });
  const request = vi.fn(async (_target: string, id: string | undefined, _signal: AbortSignal) => id
    ? new Response(new Uint8Array([1]), { headers: { "Content-Type": "image/jpeg" } })
    : Response.json({ checkpoints }));

  function History() {
    const [selected, onSelect] = useState<ScreenshotCheckpoint>();
    return <TargetScreenshotHistory targetId="browser" request={request} selected={selected} onSelect={onSelect} activeRunId={checkpoint.agent_run_id} />;
  }
  const user = userEvent.setup();
  render(<History />);
  const first = await screen.findByRole("button", { name: /^Agent connected/ });
  const withheld = screen.getByRole("button", { name: /^Tap · Withheld/ });
  const newest = screen.getByRole("button", { name: /^Navigation/ });
  const scrubber = screen.getByRole("slider", { name: "Review agent activity" });
  const live = screen.getByRole("button", { name: "Live" });
  expect(screen.getByText(/Last capture/)).toBeVisible();
  expect(scrubber).toHaveValue("3");
  expect(scrubber).toHaveAttribute("aria-valuetext", "Live");

  await waitFor(() => expect(observe).toHaveBeenCalledWith(first));
  act(() => reportVisibility([
    { target: first, isIntersecting: true },
    { target: withheld, isIntersecting: true },
    { target: newest, isIntersecting: false },
  ]));
  await waitFor(() => expect(first.querySelector("img")).toHaveAttribute("src", "blob:protected"));
  expect(request.mock.calls.map(([, id]) => id)).toEqual([undefined, "oldest"]);
  expect(first).toHaveAccessibleName(/Agent run 12345678…/);
  expect(first.querySelector("time")).toHaveAttribute("datetime", checkpoint.captured_at);
  expect(withheld.querySelector("img")).not.toBeInTheDocument();

  await user.click(first);
  const review = within(screen.getByRole("figure"));
  const image = review.getByRole("img");
  expect(image).toHaveAttribute("src", "blob:protected");
  await user.click(review.getByRole("button", { name: "Zoom image" }));
  expect(review.getByLabelText("Zoomed screenshot, scroll to inspect")).toContainElement(image);
  expect(image.style.width).toBe("1080px");
  await user.click(review.getByRole("button", { name: "Fit image" }));
  expect(review.queryByLabelText("Zoomed screenshot, scroll to inspect")).not.toBeInTheDocument();
  expect(scrubber).toHaveValue("0");
  expect(create).toHaveBeenCalledTimes(1);
  act(() => reportVisibility([{ target: first, isIntersecting: false }]));
  expect(revoke).not.toHaveBeenCalled();

  fireEvent.change(scrubber, { target: { value: "1" } });
  expect(withheld).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText("This screenshot was withheld by the capture policy.")).toBeVisible();
  expect(revoke).toHaveBeenCalledWith("blob:protected");
  act(() => scrubber.focus());
  await user.keyboard("{End}");
  expect(live).toHaveFocus();
  expect(live).toHaveAttribute("aria-pressed", "true");
  expect(scrubber).toHaveValue("3");
  expect(screen.queryByRole("figure")).not.toBeInTheDocument();
  expect(request.mock.calls.map(([, id]) => id)).toEqual([undefined, "oldest"]);
});

it("shows a verified actor and opens the source only when that conversation is available", async () => {
  const checkpoint: ScreenshotCheckpoint = {
    id: "checkpoint", agent_run_id: "run", actor_label: "Catalog review", actor_session_id: "source",
    action: "navigate", captured_at: "2026-11-28T16:00:00Z", width: 800, height: 600, availability: "withheld",
  };
  const request = async () => Response.json({ checkpoints: [checkpoint] });
  const open = vi.fn();
  const props = { targetId: "browser", request, selected: checkpoint, onSelect: vi.fn(), onOpenConversation: open };
  const view = render(<TargetScreenshotHistory {...props} canOpenConversation={() => false} />);
  expect(await screen.findByRole("button", { name: /Navigation.*Catalog review/ })).toBeVisible();
  expect(within(screen.getByRole("figure")).getByText("Catalog review")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Open source conversation" })).not.toBeInTheDocument();
  view.rerender(<TargetScreenshotHistory {...props} canOpenConversation={(id) => id === "source"} />);
  fireEvent.click(screen.getByRole("button", { name: "Open source conversation" }));
  expect(open).toHaveBeenCalledWith("source");
});

it("polls while closed and restores the browser toolbar focus when leaving review", async () => {
  const checkpoint: ScreenshotCheckpoint = {
    id: "checkpoint", agent_run_id: "run", action: "navigate",
    captured_at: "2026-11-28T16:00:00Z", width: 800, height: 600, availability: "withheld",
  };
  const request = vi.fn(async (_target: string, _id: string | undefined) => Response.json({ checkpoints: [checkpoint] }));
  const observe = vi.fn();
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("IntersectionObserver", class {
    observe(target: Element) { observe(target); }
    disconnect() {}
  });

  function History() {
    const [open, setOpen] = useState(false);
    const [selected, onSelect] = useState<ScreenshotCheckpoint>();
    const trigger = useRef<HTMLButtonElement>(null);
    return <>
      <button ref={trigger} type="button" onClick={() => setOpen(true)}>Agent activity</button>
      <TargetScreenshotHistory targetId="browser" request={request} selected={selected} onSelect={onSelect}
        overlay={{ open, onClose: () => setOpen(false), returnFocusRef: trigger }} />
    </>;
  }

  const user = userEvent.setup();
  render(<History />);
  const trigger = screen.getByRole("button", { name: "Agent activity" });
  expect(screen.queryByRole("region", { name: "Screenshot timeline" })).not.toBeInTheDocument();
  await waitFor(() => expect(request.mock.calls.length).toBeGreaterThanOrEqual(2), { timeout: 3_000 });
  expect(request.mock.calls.every(([, id]) => id === undefined)).toBe(true);
  expect(observe).not.toHaveBeenCalled();

  await user.click(trigger);
  const dialog = within(await screen.findByRole("dialog", { name: "Agent activity" }));
  const screenshot = dialog.getByRole("button", { name: /^Navigation/ });
  await waitFor(() => expect(observe).toHaveBeenCalledWith(screenshot));
  await user.click(screenshot);
  expect(dialog.getByRole("figure", { name: "Screenshot review" })).toBeVisible();
  const scrubber = dialog.getByRole("slider", { name: "Review agent activity" });
  expect(scrubber).toHaveValue("0");
  act(() => scrubber.focus());
  await user.keyboard("{End}");
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(trigger).toHaveFocus();

  await user.click(trigger);
  expect(await screen.findByRole("dialog", { name: "Agent activity" })).toBeVisible();
  expect(screen.queryByRole("figure")).not.toBeInTheDocument();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(trigger).toHaveFocus();
});

it("jumps across a populated timeline and preserves review when a new capture arrives", async () => {
  const turns = [
    { run: "catalog", control: "catalog-1", actor: "Catalog review", start: "attached" },
    { run: "inventory", control: "inventory-1", actor: "Inventory check", start: "attach" },
    { run: "inventory", control: "inventory-2", actor: "Inventory check", start: "tap" },
    { run: "inventory", control: undefined, actor: "Inventory check", start: "attach" },
  ];
  const checkpoints = turns.flatMap(({ run, control, actor, start }, turn) =>
    Array.from({ length: 8 }, (_, frame): ScreenshotCheckpoint => ({
      id: `${turn}-${frame}`, agent_run_id: run, control_id: control, actor_label: actor,
      action: frame === 0 ? start : "navigate",
      captured_at: new Date(Date.UTC(2026, 10, 28, 16, turn * 8 + frame)).toISOString(),
      width: 800, height: 600, availability: "withheld",
    })));
  const request = async () => Response.json({ checkpoints });

  function History() {
    const [selected, onSelect] = useState<ScreenshotCheckpoint>();
    return <TargetScreenshotHistory targetId="browser" request={request} selected={selected} onSelect={onSelect} activeRunId="inventory" />;
  }

  const user = userEvent.setup();
  render(<History />);
  const picker = await screen.findByRole("combobox", { name: "Jump to turn" });
  const strip = screen.getByRole("region", { name: "Saved screenshots, oldest to newest" });
  const groups = within(strip).getAllByRole("group");
  expect(groups.map((group) => within(group).getAllByRole("button").map((tile) => tile.dataset.checkpointId).at(0)))
    .toEqual(["0-0", "1-0", "2-0", "3-0"]);
  const scrub = screen.getByRole("slider", { name: "Review agent activity" });
  const live = screen.getByRole("button", { name: "Live" });
  expect(strip).not.toContainElement(live);
  expect(scrub).toHaveValue("32");
  expect(screen.queryByText(/Last capture/)).not.toBeInTheDocument();

  picker.focus();
  expect(within(picker).getAllByRole("option")).toHaveLength(5);
  await user.selectOptions(picker, "3-0");
  expect(scrub).toHaveValue("24");
  expect(picker).toHaveFocus();
  await user.selectOptions(picker, "0-0");
  const first = within(strip).getByRole("button", { name: /Agent connected.*Catalog review/ });
  expect(first).toHaveAttribute("aria-pressed", "true");
  expect(scrub).toHaveValue("0");

  checkpoints.push({
    id: "3-8", agent_run_id: "inventory", actor_label: "Inventory check", action: "tap",
    captured_at: "2026-11-28T16:32:00Z", width: 800, height: 600, availability: "available",
  });
  await waitFor(() => expect(scrub).toHaveAttribute("max", "33"), { timeout: 3_000 });
  expect(screen.getByText(/Last capture/).querySelector("time")).toHaveAttribute("datetime", "2026-11-28T16:32:00Z");
  expect(first).toHaveAttribute("aria-pressed", "true");
  expect(within(screen.getByRole("figure")).getByText("Catalog review")).toBeVisible();
  expect(scrub).toHaveValue("0");

  act(() => scrub.focus());
  await user.keyboard("{End}");
  expect(live).toHaveFocus();
  expect(scrub).toHaveValue("33");
  expect(screen.queryByRole("figure")).not.toBeInTheDocument();
});
