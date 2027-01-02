import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { ComputerCardSchema, Level, Presence } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { mayWorkOn } from "../lib/computers";
import { act, cleanup, link, renderAt, screen, title, waitFor } from "../test-utils";

type Rendered = ReturnType<typeof renderAt>;

async function nextWatch(library: Rendered["library"], before: number) {
  await waitFor(() => { expect(library.liveChanges.calls.length).toBeGreaterThan(before); });
  return library.liveChanges.calls[before]!;
}

const laptop = () => create(ComputerCardSchema, {
  target: "laptop", name: "Windows Laptop", os: "Windows 11", presence: Presence.ONLINE, level: Level.ANYTHING, hasHouse: false,
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("computers live changes", () => {
  it("updates an open list from the shared change feed without waiting for the poll", async () => {
    const { library } = renderAt("/computers", { liveChanges: "live" });
    expect(await link(/^Studio PC\s*You are here/)).toBeInTheDocument();
    const first = await nextWatch(library, 0);
    expect(first.after).toBe("");
    // Every useComputers consumer shares one sequential subscription.
    expect(library.liveChanges.calls).toHaveLength(1);

    const before = library.computers.listCalls;
    first.respond("c1");
    await waitFor(() => { expect(library.computers.listCalls).toBeGreaterThan(before); });
    const settled = library.computers.listCalls;

    library.computers.cards.push(laptop());
    const changed = await nextWatch(library, 1);
    expect(changed.after).toBe("c1");
    changed.respond("c2");
    expect(await link(/^Windows Laptop/)).toBeInTheDocument();
    expect(library.computers.listCalls).toBeGreaterThan(settled);
    expect(library.computers.done).toEqual([]);
    expect(library.granted).toEqual([]);
    expect(window.location.search).toBe("");
    expect((await nextWatch(library, 2)).after).toBe("c2");
  });

  it("distinguishes an online inventory link from permission to manage apps", async () => {
    const { library } = renderAt("/computers", { liveChanges: "live" });
    const pending = await nextWatch(library, 0);
    const card = laptop();
    card.level = Level.LOOK_ONLY;
    library.computers.cards.push(card);
    pending.respond("connected");
    const row = await link(/^Windows Laptop/);
    expect(row).toHaveTextContent("Online");
    expect(row).toHaveTextContent("Vrooli and Bridge information only");
    expect(mayWorkOn(card)).toBe(false);
    const next = await nextWatch(library, 1);
    card.level = Level.ANYTHING;
    card.hasHouse = true;
    card.presence = Presence.UNSPECIFIED;
    next.respond("unknown");
    expect(await screen.findByText("Connection status unavailable")).toBeInTheDocument();
    expect(mayWorkOn(card)).toBe(false);
    expect(library.computers.done).toEqual([]);
  });

  it("does not start on Welcome or before the list confirms Bridge", async () => {
    const welcome = renderAt("/welcome", { liveChanges: "live" });
    await title(/./);
    await waitFor(() => { expect(welcome.library.computers.listCalls).toBeGreaterThan(0); });
    await act(async () => { await Promise.resolve(); });
    expect(welcome.library.liveChanges.calls).toHaveLength(0);
    cleanup();

    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    const waiting = renderAt("/computers", { liveChanges: "live", beforeList: () => gate });
    await waitFor(() => { expect(waiting.library.computers.listCalls).toBe(1); });
    await act(async () => { await Promise.resolve(); });
    expect(waiting.library.liveChanges.calls).toHaveLength(0);
    release();
    expect(await link(/^Studio PC\s*You are here/)).toBeInTheDocument();
    await waitFor(() => { expect(waiting.library.liveChanges.calls).toHaveLength(1); });
  });

  it("stays standalone when Bridge is unavailable", async () => {
    const { library } = renderAt("/computers", { unavailable: "The Bridge is unavailable.", liveChanges: "live" });
    expect(await screen.findByText("The Bridge is unavailable.")).toBeInTheDocument();
    await waitFor(() => { expect(library.computers.listCalls).toBeGreaterThan(0); });
    await act(async () => { await Promise.resolve(); });
    expect(library.liveChanges.calls).toHaveLength(0);
    expect(library.computers.done).toEqual([]);
  });

  it("falls back to the normal poll when an older server has no change feed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { library } = renderAt("/computers", { liveChanges: "unsupported" });
    expect(await link(/^Studio PC\s*You are here/)).toBeInTheDocument();
    await waitFor(() => { expect(library.liveChanges.calls).toHaveLength(1); });
    const listCalls = library.computers.listCalls;
    await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
    expect(library.liveChanges.calls).toHaveLength(1);
    expect(library.computers.listCalls).toBe(listCalls);

    library.computers.cards.push(laptop());
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000); });
    expect(await link(/^Windows Laptop/)).toBeInTheDocument();
    expect(library.liveChanges.calls).toHaveLength(1);
  });

  it("stops while hidden and on unmount, and resumes with one fresh read", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let hidden = false;
    const visibility = vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
    try {
      const view = renderAt("/computers", { liveChanges: "live" });
      expect(await link(/^Studio PC\s*You are here/)).toBeInTheDocument();
      const first = await nextWatch(view.library, 0);
      first.respond("c1");
      await waitFor(() => { expect(view.library.computers.listCalls).toBeGreaterThan(1); });
      const settled = view.library.computers.listCalls;
      const pending = await nextWatch(view.library, 1);
      const count = view.library.liveChanges.calls.length;

      hidden = true;
      act(() => { document.dispatchEvent(new Event("visibilitychange")); });
      await waitFor(() => { expect(pending.aborted).toBe(true); });
      await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
      expect(view.library.liveChanges.calls).toHaveLength(count);
      expect(view.library.computers.listCalls).toBe(settled);

      hidden = false;
      act(() => { document.dispatchEvent(new Event("visibilitychange")); });
      const resumed = await nextWatch(view.library, count);
      expect(resumed.after).toBe("");
      resumed.respond("c1");
      await waitFor(() => { expect(view.library.computers.listCalls).toBe(settled + 1); });

      const last = await nextWatch(view.library, count + 1);
      view.unmount();
      await waitFor(() => { expect(last.aborted).toBe(true); });
      const after = view.library.liveChanges.calls.length;
      await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
      expect(view.library.liveChanges.calls).toHaveLength(after);
    } finally {
      visibility.mockRestore();
    }
  });

  it("does not loop when the list stays readable but the watch is denied", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { library } = renderAt("/computers", { others: [{ id: "mini", name: "Mac mini" }], liveChanges: "live" });
    expect(await link(/^Mac mini/)).toBeInTheDocument();
    const pending = await nextWatch(library, 0);
    const reads = library.computers.listCalls;
    pending.fail(Code.PermissionDenied, "No change feed access.");
    await waitFor(() => { expect(library.computers.listCalls).toBeGreaterThan(reads); });
    expect(await link(/^Mac mini/)).toBeInTheDocument();
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(library.liveChanges.calls).toHaveLength(1);
    expect(library.computers.done).toEqual([]);
  });

  it("clears stale computers and rechecks through ListComputers on authorization denial without retrying", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { library } = renderAt("/computers", { others: [{ id: "mini", name: "Mac mini" }], liveChanges: "live" });
    expect(await link(/^Mac mini/)).toBeInTheDocument();
    const first = await nextWatch(library, 0);
    first.respond("c1");
    await waitFor(() => { expect(library.computers.listCalls).toBeGreaterThan(1); });
    const settled = library.computers.listCalls;
    const pending = await nextWatch(library, 1);

    library.computers.listFailure = new ConnectError("Not allowed to see these computers.", Code.PermissionDenied);
    pending.fail(Code.PermissionDenied, "Not allowed to watch changes.");
    await waitFor(() => { expect(library.computers.listCalls).toBeGreaterThan(settled); });
    expect(await screen.findByText(/No answer\. Not allowed to see these computers\./)).toBeInTheDocument();
    expect(screen.queryByText(/Mac mini/)).toBeNull();
    expect(library.computers.done).toEqual([]);
    const calls = library.liveChanges.calls.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
    expect(library.liveChanges.calls).toHaveLength(calls);
  });
});
