import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Recording } from "../api/surfaces";
import { strings } from "../consts/strings";
import { Replay } from "./Replay";

const start = "2026-12-17T09:00:00.000Z";
const at = (ms: number) => new Date(Date.parse(start) + ms).toISOString();
const gesture = { action: "tap", x: 4, y: 2, width: 8, height: 6 };
const recording: Recording = {
  id: "trip", surface_id: "guest", kind: "emulator", state: "stopped",
  started_at: start, stopped_at: at(2000),
  events: [
    { seq: 1, at: start, ...gesture },
    { seq: 2, at: at(225), ...gesture, x: 3 },
    { seq: 3, at: at(225), action: "type", redacted: true, key: "never display" },
    { seq: 4, at: at(322), ...gesture, x: 5 },
  ],
};

function step(index: number) {
  const list = screen.getByRole("list", { name: strings.live.steps });
  const item = within(list).getAllByRole("button")[index];
  if (!item) throw new Error("missing action");
  return item;
}
const play = () => fireEvent.click(screen.getByRole("button", { name: strings.replay.play }));

describe("local review", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "performance"] });
    vi.stubGlobal("fetch", vi.fn());
  });
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("lets each action sharing a timestamp be inspected without exposing a private value", () => {
    const view = render(<Replay recording={recording} />);
    fireEvent.click(step(1));
    expect(step(1)).toHaveAttribute("aria-current", "step");
    expect(view.container.querySelector(".position-unknown")).toBeNull();
    fireEvent.click(step(2));
    expect(step(2)).toHaveAttribute("aria-current", "step");
    expect(view.container.querySelector(".position-unknown")).toHaveTextContent(strings.live.redacted);
    expect(view.container).not.toHaveTextContent("never display");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("keeps x before y and the recorded direction in a right-to-left view", () => {
    const swipe = { ...gesture, seq: 1, at: start, action: "swipe", x2: 1, y2: 5 };
    render(<div dir="rtl"><Replay recording={{ ...recording, events: [swipe] }} /></div>);
    const coordinates = within(step(0)).getByText("4, 2 → 1, 5");
    expect(coordinates).toHaveAttribute("dir", "ltr");
  });

  it("follows the current step inside its own list without moving keyboard focus", () => {
    render(<Replay recording={recording} />);
    const list = screen.getByRole("list", { name: strings.live.steps });
    const playButton = screen.getByRole("button", { name: strings.replay.play });
    Object.defineProperties(list, { clientHeight: { value: 100 }, scrollHeight: { value: 200 } });
    Array.from(list.children).forEach((row, index) =>
      Object.defineProperties(row, {
        offsetTop: { value: index * 50 },
        offsetHeight: { value: 50 },
      }),
    );
    playButton.focus();
    play();
    act(() => { vi.advanceTimersByTime(380); });
    expect(step(3)).toHaveAttribute("aria-current", "step");
    expect(list.scrollTop).toBe(100);
    expect(playButton).toHaveFocus();
    fireEvent.change(screen.getByRole("slider"), { target: { value: "0" } });
    expect(list.scrollTop).toBe(0);
    expect(playButton).toHaveFocus();

    // Tabbing into the steps gives the user's position priority.
    play();
    step(0).focus();
    act(() => { vi.advanceTimersByTime(380); });
    expect(step(3)).toHaveAttribute("aria-current", "step");
    expect(list.scrollTop).toBe(0);
    expect(step(0)).toHaveFocus();
    expect(fetch).not.toHaveBeenCalled();
  });

  it("uses real elapsed time for adjacent actions and pauses on a manual selection or page hide", () => {
    render(<Replay recording={recording} />);
    play();
    act(() => { vi.advanceTimersByTime(240); });
    expect(step(2)).toHaveAttribute("aria-current", "step");
    act(() => { vi.advanceTimersByTime(95); });
    expect(step(3)).toHaveAttribute("aria-current", "step");
    fireEvent.click(step(1));
    act(() => { vi.advanceTimersByTime(400); });
    expect(step(1)).toHaveAttribute("aria-current", "step");
    play();
    act(() => { window.dispatchEvent(new Event("pagehide")); });
    expect(screen.getByRole("button", { name: strings.replay.play })).toBeVisible();
    expect(fetch).not.toHaveBeenCalled();
  });
});
