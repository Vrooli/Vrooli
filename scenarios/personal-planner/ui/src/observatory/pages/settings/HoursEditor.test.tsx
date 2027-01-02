import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithShell } from "../../testing/rig";
import { defaultWeekHours, type WeekHours } from "../../model/hours";
import { ToastProvider } from "../../state/toast";
import { HoursEditor } from "./HoursEditor";

function renderEditor(onCommit: (week: WeekHours) => void, week: WeekHours = defaultWeekHours()) {
  const view = renderWithShell(
    <ToastProvider>
      <HoursEditor week={week} bufferMinutes={60} todayIndex={4} now={640} sunrise={430} sunset={990} phone={false} still onCommit={onCommit} />
    </ToastProvider>,
  );
  const track = (day: number) => view.container.querySelector<HTMLElement>(`[data-htrack="${day}"]`);
  return { ...view, track };
}

describe("HoursEditor keyboard", () => {
  it("moves one end by 15 minutes, or an hour with Shift, and commits each step", () => {
    const onCommit = vi.fn<(week: WeekHours) => void>();
    const { track } = renderEditor(onCommit);
    const end = track(0)?.querySelector<HTMLElement>('[data-hh="e"]');
    if (!end) throw new Error("Monday has no end handle");
    end.focus();
    fireEvent.keyDown(end, { key: "ArrowRight" });
    expect(onCommit).toHaveBeenLastCalledWith(expect.arrayContaining([{ on: true, start: 540, end: 1095 }]));
    expect(end).toHaveAttribute("aria-valuenow", "1095");
    expect(end).toHaveAttribute("aria-valuetext", "18:15");
    fireEvent.keyDown(end, { key: "ArrowLeft", shiftKey: true });
    expect(onCommit.mock.lastCall?.[0][0]).toEqual({ on: true, start: 540, end: 1035 });
    expect(document.activeElement).toBe(end);
  });

  it("moves the whole day from the span and keeps it on the track", () => {
    const onCommit = vi.fn<(week: WeekHours) => void>();
    const { track } = renderEditor(onCommit);
    const span = track(1)?.querySelector<HTMLElement>(".hspan");
    if (!span) throw new Error("Tuesday has no span");
    span.focus();
    fireEvent.keyDown(span, { key: "ArrowLeft", shiftKey: true });
    expect(onCommit.mock.lastCall?.[0][1]).toEqual({ on: true, start: 480, end: 1020 });
    for (let i = 0; i < 6; i += 1) fireEvent.keyDown(span, { key: "ArrowLeft", shiftKey: true });
    expect(onCommit.mock.lastCall?.[0][1]).toEqual({ on: true, start: 300, end: 840 });
    expect(span.querySelector(".hlab")).toHaveTextContent("05:00–14:00");
  });

  it("ignores keys other than arrows and keys on a day off", () => {
    const onCommit = vi.fn<(week: WeekHours) => void>();
    const { track } = renderEditor(onCommit);
    const span = track(0)?.querySelector<HTMLElement>(".hspan");
    if (!span) throw new Error("Monday has no span");
    fireEvent.keyDown(span, { key: "Enter" });
    const saturday = track(5);
    if (!saturday) throw new Error("no Saturday track");
    fireEvent.keyDown(saturday, { key: "ArrowRight" });
    expect(onCommit).not.toHaveBeenCalled();
    expect(saturday.querySelector(".hspan")).toBeNull();
  });

  it("turns a day on from its name and replays the open animation", () => {
    const onCommit = vi.fn<(week: WeekHours) => void>();
    const { track } = renderEditor(onCommit);
    const saturday = screen.getAllByRole("button", { pressed: false })[0];
    if (!saturday) throw new Error("no day-off button");
    fireEvent.click(saturday);
    expect(onCommit.mock.lastCall?.[0][5]).toEqual({ on: true, start: 600, end: 840 });
    expect(track(5)?.querySelector(".hspan.grow")).not.toBeNull();
  });
});
