import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { readCapture } from "../model/capture";
import { dayName, dayShort } from "../model/format";
import { hm, isoOf, addDays } from "../model/time";
import { OverlayProvider, useOverlays } from "../state/overlays";
import { ToastProvider } from "../state/toast";
import { CaptureLayer } from "./layers";

/** Every Connect client in the app is a stub keyed by service name. */
const rpc = vi.hoisted(() => ({
  captureWork: vi.fn(),
  undoWorkCommand: vi.fn(),
  listWorkItems: vi.fn(),
  listGoals: vi.fn(),
  listDayCapacity: vi.fn(),
  listCalendarFeed: vi.fn(),
  createRoutine: vi.fn(),
  deleteRoutine: vi.fn(),
}));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

vi.mock("../../api/search", () => ({
  searchTitles: vi.fn().mockResolvedValue({ items: [], has_more: false }),
}));

const s = strings.observatory.capture;
/** Plain key lookup; the keys come from the typed registry. */
const lookup = i18n.t as (key: string, values: Record<string, string | number>) => string;
const tx = (key: string, values: Record<string, string | number> = {}) => lookup(key, values);
/** The sentence as rendered: markup dropped, values filled in. */
const plain = (key: string, values?: Record<string, string | number>) => tx(key, values).replace(/<\/?b>/g, "");
const today = isoOf(new Date());
/** "Today", "Tomorrow" or "Tue, Dec 22" — the palette's own day wording. */
const dayPhrase = (date: string) => (date === today ? tx(s.today) : date === addDays(today, 1) ? tx(s.tomorrow) : dayShort(date));
const label = () => tx(s.inputLabel);
const changeDay = () => tx(s.change, { what: tx(s.chip.day).toLowerCase() });
const undoButton = () => screen.getByRole("button", { name: tx(strings.observatory.common.undo) });

function Open({ seed = "" }: { seed?: string }) {
  const { openPalette } = useOverlays();
  useEffect(() => openPalette(seed), [openPalette, seed]);
  return <CaptureLayer />;
}

function renderPalette() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <OverlayProvider>
          <ToastProvider>
            <Open />
          </ToastProvider>
        </OverlayProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const field = () => screen.getByRole("textbox", { name: label() });

async function type(text: string) {
  const input = await screen.findByRole("textbox", { name: label() });
  fireEvent.change(input, { target: { value: text } });
}

beforeEach(async () => {
  await setLocale("en");
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
  rpc.listGoals.mockResolvedValue({ goals: [] });
  rpc.listDayCapacity.mockResolvedValue({ days: [] });
  rpc.listCalendarFeed.mockResolvedValue({ items: [] });
  rpc.undoWorkCommand.mockResolvedValue({});
});
afterEach(cleanup);

describe("capture palette", () => {
  it("captures a dated task in one command, closes, and undoes it from the toast", async () => {
    rpc.captureWork.mockResolvedValue({ workItem: { title: "Lunch with Lia" }, undoToken: "undo-1" });
    renderPalette();
    await type("lunch with lia tue 1pm 1h");
    const tuesday = readCapture("lunch with lia tue 1pm 1h", {}, { today, goals: [] }).chips.day?.value ?? "";

    // The parsed phrases become chips and the destination line says where it goes.
    expect(screen.getByTitle(changeDay())).toBeInTheDocument();
    expect(document.querySelector(".pdest")).toHaveTextContent(plain(s.dest.atFor, { day: dayPhrase(tuesday), time: hm(780), len: "1 h" }));

    fireEvent.keyDown(field(), { key: "Enter" });
    await waitFor(() => expect(rpc.captureWork).toHaveBeenCalledTimes(1));
    expect(rpc.captureWork.mock.calls[0]?.[0]).toMatchObject({
      title: "Lunch with Lia", remainingMinutes: 60, goalId: "", dueDate: "",
      placement: { localDate: tuesday, startMinutes: 780 },
    });
    expect(rpc.captureWork.mock.calls[0]?.[0].idempotencyKey).toMatch(/^capture:[0-9a-f]{32}$/);

    const toast = await screen.findByRole("status");
    expect(toast).toHaveTextContent(plain(s.addedAt, { title: "Lunch with Lia", day: dayPhrase(tuesday), time: hm(780) }));
    expect(screen.queryByRole("textbox", { name: label() })).not.toBeInTheDocument();

    act(() => { fireEvent.click(undoButton()); });
    await waitFor(() => expect(rpc.undoWorkCommand).toHaveBeenCalledWith({ undoToken: "undo-1" }));
  });

  it("says so when the undo has lapsed because the work changed since", async () => {
    rpc.captureWork.mockResolvedValue({ workItem: { title: "Water plants" }, undoToken: "undo-4" });
    rpc.undoWorkCommand.mockRejectedValue(new ConnectError("changed", Code.FailedPrecondition));
    renderPalette();
    await type("water plants");
    fireEvent.keyDown(field(), { key: "Enter" });
    await screen.findByRole("status");
    act(() => { fireEvent.click(undoButton()); });
    expect(await screen.findByText(tx(s.undoExpired))).toBeInTheDocument();
  });

  it("sends an undated capture to the Inbox and keeps a typed title literal", async () => {
    rpc.captureWork.mockResolvedValue({ workItem: { title: "Fix <b>bold</b> bug" }, undoToken: "undo-2" });
    renderPalette();
    await type("fix <b>bold</b> bug");
    expect(document.querySelector(".pdest")).toHaveTextContent(plain(s.dest.inbox));

    fireEvent.keyDown(field(), { key: "Enter" });
    await waitFor(() => expect(rpc.captureWork).toHaveBeenCalledTimes(1));
    expect(rpc.captureWork.mock.calls[0]?.[0].placement).toBeUndefined();
    const toast = await screen.findByRole("status");
    expect(toast).toHaveTextContent(plain(s.captured, { title: "Fix <b>bold</b> bug" }).replace("Fix bold bug", "Fix <b>bold</b> bug"));
  });

  it("edits chips from the keyboard: Tab opens the day editor, a pick sets the day", async () => {
    rpc.captureWork.mockResolvedValue({ workItem: { title: "Call mum" }, undoToken: "undo-3" });
    renderPalette();
    await type("call mum");
    fireEvent.keyDown(field(), { key: "Tab" });
    fireEvent.click(screen.getByRole("button", { name: tx(s.today) }));
    expect(screen.getByTitle(changeDay())).toHaveTextContent(tx(s.today));

    fireEvent.keyDown(field(), { key: "Enter" });
    await waitFor(() => expect(rpc.captureWork).toHaveBeenCalledTimes(1));
    expect(rpc.captureWork.mock.calls[0]?.[0]).toMatchObject({ title: "Call mum", remainingMinutes: 30, placement: { localDate: today } });
  });

  it("checks the day: names an overlap from the calendar feed, else the engine's free time", async () => {
    const tuesday = readCapture("x tue", {}, { today, goals: [] }).chips.day?.value ?? "";
    rpc.listDayCapacity.mockResolvedValue({ days: [{ localDate: tuesday, wholeDay: { safeSpareMinutes: 300 }, overByMinutes: 0 }] });
    rpc.listCalendarFeed.mockResolvedValue({ items: [{ title: "Call with Dana", counts: true, dateOnly: false, startLocalDate: tuesday, endLocalDate: tuesday, startMinute: 780, endMinute: 840 }] });
    renderPalette();
    await type("lunch with lia tue 1pm 1h");
    expect(await screen.findByText(tx(s.fit.overlap, { title: "Call with Dana", start: hm(780), end: hm(840) }))).toBeInTheDocument();
    await type("lunch with lia tue 3pm 1h");
    expect(await screen.findByText(tx(s.fit.freeThen, { day: dayName(tuesday), free: "4 h" }))).toBeInTheDocument();
    await type("lunch with lia tue 6h");
    expect(await screen.findByText(tx(s.fit.full, { day: dayName(tuesday), over: "1 h" }))).toBeInTheDocument();
  });

  it("uses what is left of today, and adds the new length to an overbooked day", async () => {
    rpc.listDayCapacity.mockResolvedValue({ days: [{ localDate: today, wholeDay: { safeSpareMinutes: 300 }, remainingToday: { safeSpareMinutes: 90 }, overByMinutes: 0 }] });
    renderPalette();
    await type("pay rent today");
    expect(await screen.findByText(tx(s.fit.fits, { day: dayName(today), free: "1 h 30" }))).toBeInTheDocument();
    cleanup();
    rpc.listDayCapacity.mockResolvedValue({ days: [{ localDate: today, wholeDay: { safeSpareMinutes: 0 }, overByMinutes: 20 }] });
    renderPalette();
    await type("pay rent today");
    expect(await screen.findByText(tx(s.fit.full, { day: dayName(today), over: "50 min" }))).toBeInTheDocument();
  });

  it("keeps the palette open and says why when the capture fails", async () => {
    rpc.captureWork.mockRejectedValue(new Error("offline"));
    renderPalette();
    await type("water plants");
    fireEvent.keyDown(field(), { key: "Enter" });
    expect(await screen.findByRole("status")).toHaveTextContent(tx(s.failed, { message: "offline" }));
    expect(field()).toHaveValue("water plants");
  });
});
