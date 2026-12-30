import { assert } from "vitest";
import { openedPage } from "../test-utils/openedPage";
import { create, fromJson } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { Light } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { AppState, Availability, ComputerSchema, EligibilitySchema, LibraryService, KeptDataSchema, KeptWhy, Mode, PartState, Shelf, UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { App } from "../App";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, fireEvent, link, renderAt, row, screen, title, waitFor, within } from "../test-utils";
import { PLAN_LINK, planLink } from "../test-utils/planLink";

const MINI = { id: "mini", name: "Mac mini" };

afterEach(() => {
  cleanup();
  forgetKept();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("changing how an app runs", () => {
  it("happens at once when nothing is lost, and can be undone", async () => {
    const { user, library } = renderAt("/apps");
    await user.click(await (await row("Pan")).findByRole("button", { name: /When needed/ }));
    const menu = await screen.findByRole("menu", { name: "When does Pan run?" });
    await user.click(within(menu).getByRole("menuitemradio", { name: /Always on/ }));
    expect(await screen.findByText("Pan now starts with the computer.")).toBeInTheDocument();
    expect(library.apps.get("pan")?.mode).toBe(Mode.ALWAYS_ON);
    await user.click(await button("Undo"));
    expect(await screen.findByText("Back as it was.")).toBeInTheDocument();
    expect(library.apps.get("pan")?.mode).toBe(Mode.WHEN_NEEDED);
  });

  it("moves a put-away app to the attic, and brings it back", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByRole("radio", { name: "Put away" }));
    await waitFor(() => { expect(library.apps.get("pan")?.shelf).toBe(Shelf.PUT_AWAY); });
    await user.click(await button("Bring back"));
    await waitFor(() => { expect(library.apps.get("pan")?.shelf).toBe(Shelf.YOURS); });
  });

  it("walks through the choices with the arrow keys and closes with Escape", async () => {
    const { user } = renderAt("/apps");
    const slot = await (await row("Pan")).findByRole("button", { name: /When needed/ });
    await user.click(slot);
    await waitFor(() => { expect(screen.getByRole("menuitemradio", { name: /When needed/ })).toHaveFocus(); });
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitemradio", { name: /Put away/ })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitemradio", { name: /Always on/ })).toHaveFocus();
    await user.keyboard("{End}");
    expect(screen.getByRole("menuitemradio", { name: /Put away/ })).toHaveFocus();
    await user.keyboard("{Home}");
    expect(screen.getByRole("menuitemradio", { name: /Always on/ })).toHaveFocus();
    await expectNoA11yViolations(document.body);
    await user.keyboard("{Escape}");
    await waitFor(() => { expect(screen.queryByRole("menu")).toBeNull(); });
  });

  it("releases dismissed choices immediately, even if the menu is reopened during exit", async () => {
    const { user, library } = renderAt("/apps");
    const slot = await (await row("Pan")).findByRole("button", { name: /When needed/ });
    await user.click(slot);
    const old = await screen.findByRole("menuitemradio", { name: /Always on/ });
    await user.keyboard("{Escape}");
    expect(slot).toHaveFocus();
    // A second press can land before an exit animation finishes.
    old.focus();
    expect(slot).toHaveFocus();
    fireEvent.click(old);
    expect(library.apps.get("pan")?.mode).toBe(Mode.WHEN_NEEDED);
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("menuitemradio", { name: /When needed/ })).toHaveFocus();
    await user.click(await button("Close"));
    expect(screen.queryByRole("menu")).toBeNull();
    expect(slot).toHaveFocus();
  });

  it("locks what keeps the house standing, and says why", async () => {
    renderAt("/app/key-cabinet");
    expect(await screen.findByText(/Without it, no app can sign in\./)).toBeInTheDocument();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();
  });
});

describe("a change that costs something", () => {
  it("shows the plan first, and does nothing without a yes", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByText("More about Pan"));
    await user.click(await button("Remove"));
    expect(await title("Is this right?")).toHaveFocus();
    expect(library.granted).toEqual([]);
    await user.click(await button("Leave it as it is"));
    expect(await title("Pan")).toBeInTheDocument();
    expect(library.granted).toEqual([]);
  });

  it("surfaces a plan that only got older, then takes a fresh yes", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByText("More about Pan"));
    await user.click(await button("Remove"));
    await title("Is this right?");
    library.forgetPlans();
    await user.click(await button("Yes, do it"));
    expect(await screen.findByText("That did not work. That plan is too old")).toBeInTheDocument();
    expect(library.granted).toEqual([]);
    await waitFor(async () => { expect(await button("Yes, do it")).toBeEnabled(); });
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted).toHaveLength(1); });
  });

  it("takes no yes for a plan that nobody has read", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByText("More about Pan"));
    await user.click(await button("Remove"));
    await title("Is this right?");
    // The finger is down on the old plan while the new one comes.
    const yes = await button("Yes, do it");
    await user.pointer({ target: yes, keys: "[MouseLeft>]" });
    const pan = library.apps.get("pan");
    if (pan) pan.name = "Pan the second";
    library.forgetPlans();
    library.touch();
    expect(await screen.findByText("This changed while you were reading.", undefined, { timeout: 4000 })).toBeInTheDocument();
    await waitFor(async () => { expect(await button("Yes, do it")).toBeEnabled(); });
    await user.pointer({ target: await button("Yes, do it"), keys: "[/MouseLeft]" });
    fireEvent.click(await button("Yes, do it"));
    expect(library.granted).toEqual([]);
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted).toHaveLength(1); });
  });

  it("cannot be said yes to when something is in the way", async () => {
    const { user, library } = renderAt("/apps/more");
    await user.click(await button("Add Song Room"));
    expect(await title("This cannot be done yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /do it/i })).toBeNull();
    expect(library.granted).toEqual([]);
  });

  const NO_ROOM = { letterbox: { data: { bytes: 3n * 1024n ** 3n, copyFirst: false } } };

  describe("from the link an agent gives", () => {
    it("shows a fresh plan, waits for the yes, and proposes it once", async () => {
      const { user, library } = renderAt(PLAN_LINK);
      await title("Is this right?");
      expect(screen.getByText("Somebody proposed this. Nothing has happened yet.")).toBeInTheDocument();
      expect(await screen.findByText("Pan changes when it runs.")).toBeInTheDocument();
      expect(screen.getByText("Letterbox gets the new version.")).toBeInTheDocument();
      expect(library.granted).toEqual([]);
      await user.click(await button("Yes, do it"));
      await title("Done.");
      expect(library.apps.get("pan")?.mode).toBe(Mode.ALWAYS_ON);
      expect(window.location.href).not.toContain("wishes");
    });

    it.each([["is cut off", PLAN_LINK.slice(0, -20)], ["asks for something unknown", planLink([{ sellHouse: {} }])], ["asks for nothing", planLink([{}])], ["is too long", planLink(Array.from({ length: 900 }, () => ({ restartApp: { appId: "pan" } })))]])("says so when it %s, and leads home", async (_, address) => {
      renderAt(address);
      await title("This link does not work.");
      expect(await link("Go home")).toHaveAttribute("href", "/");
    });

    it("adds an app that is not here yet, as another app of ours asks", async () => {
      const { user, library } = renderAt(planLink([{ addApp: { appId: "chimesail" } }]));
      await title("Is this right?");
      expect(await screen.findByText("Chimesail moves in.")).toBeInTheDocument();
      await user.click(await button("Yes, do it"));
      await waitFor(() => { expect(library.apps.get("chimesail")?.shelf).toBe(Shelf.YOURS); });
    });

    it("says so when nobody knows the app, and leads home", async () => {
      const { user, library } = renderAt(planLink([{ addApp: { appId: "nobody-knows" } }]));
      await title("This cannot be done yet.");
      expect(screen.getByText('There is no app called "nobody-knows" here.')).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Yes, do it" })).toBeNull();
      await user.click(await button("Go home"));
      await title("All quiet.");
      expect(library.granted).toEqual([]);
    });

    it("leads home when somebody leaves it as it is", async () => {
      const { user } = renderAt(PLAN_LINK);
      await user.click(await button("Leave it as it is"));
      await title("All quiet.");
      expect(window.location.search).toBe("");
    });

    it("names the other computer it is about", async () => {
      const { user, library, there } = renderAt(`${PLAN_LINK}&target=mini`, { others: [MINI] });
      await title("Is this right for Mac mini?");
      await user.click(await button("Yes, do it"));
      await waitFor(() => { expect(there.mini?.granted).toHaveLength(2); });
      expect(library.granted).toEqual([]);
    });

    it("never brings along what only a person may allow", async () => {
      renderAt(planLink([{ updateApp: { appId: "letterbox", withoutCopy: true } }, { updateApp: { appId: "day-plan", setMineAside: true, tryAgain: true } }, { addApp: { appId: "chimesail", tryAgain: true } }]), { made: NO_ROOM, failedBefore: ["chimesail"] });
      await title("This cannot be done yet.");
      expect(await button("Update without a copy")).toBeInTheDocument();
      expect(await button("Keep mine beside it")).toBeInTheDocument();
      expect(await button("Try it again")).toBeInTheDocument();
    });
  });

  it.each([
    ["http://localhost:3000/plan?wishes=W10", true], ["https://elsewhere.example/plan?wishes=W10", false],
  ])("shows the way on from a refusal only when it is ours: %s", async (way, offered) => {
    const { user, library } = renderAt("/apps");
    library.refuse = new ConnectError(`a person has to say yes: ${way}`, Code.PermissionDenied, { "Vrooli-Way-Url": way });
    await user.click(await (await row("Pan")).findByRole("button", { name: /When needed/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Always on/ }));
    expect(await screen.findByText(/a person has to say yes\.?$/i)).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("wishes=");
    const look = screen.queryByRole("link", { name: "Look" });
    if (offered) expect(look).toHaveAttribute("href", way);
    else expect(look).toBeNull();
  });

  it("goes on without a copy only when a person says so here", async () => {
    const { user, library } = renderAt("/app/letterbox", { made: NO_ROOM });
    await user.click(await button(/Update$/));
    await title("This cannot be done yet.");
    expect(screen.queryByRole("button", { name: /do it/ })).toBeNull();
    // The safe way comes first.
    expect((await link("Make some room")).className).toContain("mainlink");
    await user.click(await button("Update without a copy"));
    await title("Is this right?");
    expect(screen.getByText("There is not enough room to copy what you made with Letterbox first.")).toBeInTheDocument();
    expect(library.granted).toEqual([]);
    await user.click(await button("Do it anyway"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "updateApp", value: { appId: "letterbox", withoutCopy: true } }]); });
  });

  it("tries a version that failed here again only when a person says so", async () => {
    const { user, library } = renderAt("/app/letterbox", { failedBefore: ["letterbox"] });
    await user.click(await button(/Update$/));
    await title("This cannot be done yet.");
    expect(screen.getByText("This version of Letterbox was used here and then failed.")).toBeInTheDocument();
    expect(screen.getByText(/^It is tried once more\..* takes 12 MB\.$/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /do it/ })).toBeNull();
    expect(library.granted).toEqual([]);
    await user.click(await button("Try it again"));
    await title("Is this right?");
    expect(library.granted).toEqual([]);
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "updateApp", value: { appId: "letterbox", tryAgain: true } }]); });
  });

  it("offers the same for an app that is not here yet", async () => {
    const { user, library, container } = renderAt("/app/chimesail", { failedBefore: ["chimesail"] });
    expect(await screen.findByText("This version of Chimesail was used here and then failed.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    expect(library.granted).toEqual([]);
    await user.click(await button("Try it again"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "addApp", value: { appId: "chimesail", tryAgain: true } }]); });
  });

  it("leaves an app that needs an answer of its own out of many", async () => {
    const { user, library } = renderAt("/updates", { made: NO_ROOM });
    const ready = [...library.apps.values()].filter((app) => app.update === UpdateState.AVAILABLE).length;
    await user.click(await button(/^Update all/));
    expect(await screen.findByText(/Letterbox needs an answer from you\./)).toBeInTheDocument();
    expect(library.granted).toHaveLength(ready - 1);
    expect(library.apps.get("letterbox")?.update).toBe(UpdateState.AVAILABLE);
  });

  const COPIES = { pan: { data: { bytes: 5n * 1024n ** 2n, copyFirst: true, copies: [{ id: "copy-1", bytes: 10n * 1024n ** 2n }] }, keptReleases: [{ release: "mine-1", version: "1.4", changedFiles: 2 }] } };

  it("lets you choose what an app goes back to", async () => {
    const { user, library, container } = renderAt(planLink([{ goBack: { appId: "pan" } }]), { made: COPIES });
    await user.click(await button("The one before this"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^Your changed one, 1\.4/ }));
    await user.click(await button("As it is now"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^An older copy/ }));
    await expectNoA11yViolations(container);
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "goBack", value: { appId: "pan", release: "mine-1", dataCopy: "copy-1" } }]); });
  });

  it("shows the older copies on the page of their app, and deletes one, named, after its own yes", async () => {
    const { user, library, container } = renderAt("/app/pan", { made: COPIES });
    await user.click(await screen.findByText("1 older copy of what you made with Pan, 10 MB"));
    await expectNoA11yViolations(container);
    await user.click(await button("Delete this copy: An older copy, 10 MB"));
    expect(await screen.findByText(/^The copy of what you made with Pan until 24 December 2026, 14:10 is deleted \(10\.5 MB\)\./)).toBeInTheDocument();
    expect(library.granted).toEqual([]);
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "removeApp", value: { appId: "pan", deleteCopy: "copy-1" } }]); });
    expect(library.apps.get("pan")?.shelf).toBe(Shelf.YOURS);
  });

  const FOLDER = "/home/someone/apps/pan/kept/copy-1";
  const kept = (why?: KeptWhy) => ({ pan: { data: { bytes: 1n, copyFirst: true, copies: [{ id: "copy-1", bytes: 10n * 1024n ** 2n, why, folder: FOLDER }] } } });

  it.each([
    [KeptWhy.TRIED, "What you made with a new version, before it failed"], [KeptWhy.CUT_OFF, "A change was cut off halfway"], [KeptWhy.MADE_MEANWHILE, "Made after a change was cut off halfway"],
    [KeptWhy.REPLACED, "An older copy took its place"], [KeptWhy.BEFORE_ARRIVAL, "What was here before another computer's copy took its place"],
  ])("says why a copy was kept: %s", async (why, words) => {
    renderAt("/app/pan", { made: kept(why) });
    expect(await screen.findByText(`10 MB. ${words}`)).toBeInTheDocument();
  });

  it.each([undefined, fromJson(KeptDataSchema, { why: 99 }).why])("says only the size when it does not know why: %s", async (why) => {
    renderAt("/app/pan", { made: kept(why) });
    expect(await screen.findByText("10 MB")).toBeInTheDocument();
  });

  it("names the day of a copy in good words", async () => {
    vi.setSystemTime(new Date(2026, 11, 24, 12));
    try {
      renderAt("/app/pan", { made: { pan: { data: { bytes: 1n, copyFirst: true, copies: [{ id: "copy-1", bytes: 1n, keptAt: timestampFromDate(new Date(2026, 11, 21, 9, 5)) }] } } } });
      expect(await screen.findByText("From Monday at 09:05")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("shows where a copy lies, and copies the folder", async () => {
    const written = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue();
    const { user, container } = renderAt("/app/pan", { made: kept(KeptWhy.TRIED) });
    await user.click(await screen.findByText(/^1 older copy/));
    expect(screen.getByText(FOLDER)).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Copy the folder of this copy: An older copy"));
    expect(written).toHaveBeenCalledWith(FOLDER);
    expect(await screen.findByText("Copied.")).toBeInTheDocument();
  });

  it("shows no folder to somebody who may only look", async () => {
    renderAt("/app/pan", { made: kept(KeptWhy.TRIED), lookOnly: true });
    expect(await screen.findByText(/^10 MB\. What you made/)).toBeInTheDocument();
    expect(document.body.textContent).not.toContain(FOLDER);
    expect(screen.queryByRole("button", { name: /^Copy the folder/, hidden: true })).toBeNull();
  });

  it("says nothing of older copies when there are none", async () => {
    renderAt("/app/pan");
    await title("Pan");
    expect(screen.queryByText(/older cop/)).toBeNull();
  });

  it("shows a removed app’s current data without inventing a backup", async () => {
    const { user, container } = renderAt("/apps", { left: [{ id: "loom", name: "Loom", copies: [], retainedBytes: 30n * 1024n ** 2n }] });
    await user.click(await link(/^Loom\s*Removed\. App data kept here \(30 MB\)/));
    expect(await screen.findByText("Loom is removed. Its current app data (30 MB) is still on this computer.")).toBeVisible();
    expect(screen.queryByText(/older copies/)).toBeNull();
    expect(screen.queryByRole("button", { name: /^Delete this copy/ })).toBeNull();
    expect(await button("Bring back")).toBeVisible();
    await expectNoA11yViolations(container);
  });

  it("keeps what a removed app left in the attic, and can bring the app back", async () => {
    const { user, library, container } = renderAt("/apps", { left: [{ id: "loom", name: "Loom", copies: [{ id: "a", bytes: 30n * 1024n ** 2n }, { id: "b", bytes: 10n * 1024n ** 2n }] }] });
    await user.click(await link(/^Loom\s*Removed\. Kept: 2 copies, 40 MB/));
    expect(await screen.findByText("2 older copies of what you made with Loom, 40 MB")).toBeInTheDocument();
    expect(await screen.findAllByRole("button", { name: /^Delete this copy/ })).toHaveLength(2);
    await expectNoA11yViolations(container);
    await user.click(await button("Bring back"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "addApp", value: { appId: "loom" } }]); });
  });

  it("resets one app's data with a retained copy by default", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByText("More about Pan"));
    await user.click(await button("Reset saved data"));
    expect(await screen.findByText(/Pan starts again with no saved data/)).toBeInTheDocument();
    await user.click(await button("Reset and keep a copy"));
    expect(await title("Is this right?")).toBeInTheDocument();
    expect(await screen.findByText(/What you made with it is kept as an older copy/)).toBeInTheDocument();
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "resetApp", value: { appId: "pan", deleteData: false } }]); });
  });

  it("requires a separate explicit consent to reset and delete the data", async () => {
    const { user, library } = renderAt("/app/pan");
    await user.click(await screen.findByText("More about Pan"));
    await user.click(await button("Reset saved data"));
    expect(await button("Reset and delete my data")).toBeDisabled();
    await user.click(await screen.findByLabelText("Also delete everything I made with Pan. This cannot be undone."));
    await user.click(await button("Reset and delete my data"));
    expect((await screen.findAllByText(/Everything you made with Pan is deleted. This cannot be undone./)).length).toBeGreaterThan(0);
    await user.click(await button("Do it anyway"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "resetApp", value: { appId: "pan", deleteData: true } }]); });
  });

  it("puts back a reset copy after its own review", async () => {
    const { user, library } = renderAt("/app/pan", { made: { pan: { data: { bytes: 1n, copyFirst: true, copies: [{ id: "copy-1", bytes: 1024n, why: KeptWhy.RESET }] } } } });
    await user.click(await screen.findByText(/^1 older copy/));
    expect(await screen.findByText(/What was there before the app was reset/)).toBeInTheDocument();
    await user.click(await button("Put back this copy: An older copy"));
    expect(await title("Is this right?")).toBeInTheDocument();
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.map(({ wish }) => wish)).toMatchObject([{ case: "goBack", value: { appId: "pan", dataCopy: "copy-1" } }]); });
  });

  it("leads to the logs only where there are some", async () => {
    renderAt("/app/pan");
    expect(await screen.findByRole("link", { name: "Logs", hidden: true })).toHaveAttribute("href", "https://logs.example/");
  });

  it("has nothing to show when nobody asked", async () => {
    renderAt("/plan");
    expect(await title("Nothing to decide.")).toBeInTheDocument();
  });
});

describe("adding an app", () => {
  it("says what comes along, then moves in", async () => {
    const { user, library } = renderAt("/app/chimesail");
    expect(await screen.findByText("Sign-in")).toBeInTheDocument();
    await user.click(await button("Add Chimesail"));
    expect(await title("Moved in.")).toBeInTheDocument();
    expect(library.apps.get("chimesail")?.shelf).toBe(Shelf.YOURS);
    await user.click(await link("Go home"));
    expect(await link(/^Chimesail/)).toBeInTheDocument();
  });

  it("keeps a yes pressed while the same plan is being refreshed", async () => {
    const { user, library, client } = renderAt("/app/chimesail");
    const yes = await button("Add Chimesail");
    await waitFor(() => { expect(yes).toBeEnabled(); });
    let finish!: () => void;
    let waiting = false;
    library.beforePlanReply = () => {
      waiting = true;
      return new Promise<void>((done) => { finish = done; });
    };
    const refreshed = client.refetchQueries({ queryKey: ["library", "local", "plan"] });
    await waitFor(() => { expect(waiting).toBe(true); });
    expect(yes).toBeEnabled();
    await user.click(yes);
    finish();
    await refreshed;
    await waitFor(() => { expect(library.granted).toHaveLength(1); });
  });

  it("keeps one failure one failure", async () => {
    const { user } = renderAt("/app/chimesail", { stuck: ["chimesail"] });
    await user.click(await button("Add Chimesail"));
    expect(await title("Chimesail is stuck.")).toBeInTheDocument();
    expect(screen.getByText("The others work.")).toBeInTheDocument();
    expect(screen.getByText("The disk is full. Make some room, then try again.")).toBeInTheDocument();
    expect(await button("Try again")).toBeEnabled();
    expect(await button("Put everything back")).toBeEnabled();
  });

  it("says who made it when nobody checked it", async () => {
    renderAt("/app/mushroom-log");
    expect(await title("Mushroom Log is new here.")).toBeInTheDocument();
    expect(screen.getByText("Checked by Vrooli").nextSibling).toHaveTextContent("No");
    expect(screen.queryByText(/vrooli\.com, checked/)).toBeNull();
  });

  it("withdraws an old app price after a failed recheck and recovers without accepting it", async () => {
    const { user, client, library } = renderAt("/app/paint-box");
    await waitFor(async () => { expect(await button("Add Paint Box")).toBeEnabled(); });
    const failed = vi.spyOn(library, "plan").mockImplementation(() => { throw new ConnectError("Price unavailable", Code.Unavailable); });
    await act(() => client.refetchQueries({ queryKey: ["library", "local", "plan"] }));
    expect(await screen.findByText(/Price unavailable/)).toBeVisible();
    expect(screen.queryByRole("button", { name: "Add Paint Box" })).toBeNull();
    failed.mockRestore();
    await user.click(await button("Try again"));
    await waitFor(async () => { expect(await button("Add Paint Box")).toBeEnabled(); });
    expect(library.granted).toEqual([]);
  });

  it("names the one part that is larger than the computer, and the free way out", async () => {
    renderAt("/app/song-room", { others: [MINI] });
    expect(await title("Song Room is too big for Studio PC.")).toBeInTheDocument();
    expect(screen.getByText("Song models needs 128 GB. Studio PC has 64 GB in all.")).toBeInTheDocument();
    expect((await link(/Look at it on Mac mini/)).getAttribute("href")).toBe("/app/song-room?target=mini");
  });

  it("shows a withdrawn offer with a real catalog retry and no route to approve it", async () => {
    const library = new FakeLibrary();
    const app = library.apps.get("paint-box");
    assert(app);
    app.update = UpdateState.WITHDRAWN;
    app.eligibility = create(EligibilitySchema, { state: Availability.UNAVAILABLE, reason: "This app was withdrawn from the list." });
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, fresh: true, reachable: true, canRefresh: true });
    const { user } = renderAt("/app/paint-box", library);
    await title("Can’t add this app.");
    expect(await screen.findByRole("alert")).toHaveTextContent("withdrawn");
    expect(await link("See all apps")).toBeVisible();
    expect(screen.queryByRole("button", { name: /^Add / })).toBeNull();
    await user.click(await button("Check again"));
    await waitFor(() => expect(library.refreshes).toBe(1));
    expect(library.granted).toEqual([]);
  });

  it("works without the internet for what is already here", async () => {
    renderAt("/apps/more", { offline: true });
    expect(await screen.findByText(/vrooli\.com does not answer\. This is the list from/)).toBeInTheDocument();
    expect(await button("Add Worlds")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Add Paint Box" })).toBeNull();
    expect(screen.getAllByRole("link", { name: "Details" })[0]).toHaveAttribute("href");
    expect(screen.getAllByText("Needs the internet").length).toBeGreaterThan(0);
  });

  it("keeps each catalog Add beside its app before the other ways to add, even with a long name", async () => {
    const library = new FakeLibrary();
    const app = library.apps.get("paint-box");
    assert(app);
    app.name = "Paint Box for Very Long Project Names";
    renderAt("/apps/more", library);
    const add = await button("Add Paint Box for Very Long Project Names");
    expect(screen.getByText("Paint Box for Very Long Project Names")).toBeVisible();
    expect(add).toBeEnabled();
    expect(add.closest("li")).toHaveClass("card");
    const source = await link("Add from a link or file");
    expect(add.compareDocumentPosition(source) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("finds by what an app does, shows what you have, and hides the unfinished", async () => {
    const { user } = renderAt("/apps/more");
    expect(await screen.findByText("Paint Box")).toBeInTheDocument();
    expect(screen.queryByText("Half Built")).toBeNull();
    await user.click(await screen.findByRole("switch", { name: /Show 2 unfinished apps/ }));
    expect(await screen.findByText("Half Built")).toBeInTheDocument();
    await user.type(await screen.findByRole("searchbox"), "meals");
    expect(await screen.findByText("You have this")).toBeInTheDocument();
    await waitFor(() => { expect(screen.queryByText("Paint Box")).toBeNull(); });
  });

  it("can be dragged into the house", async () => {
    const { container, library } = renderAt("/apps/more");
    const carried = new Map<string, string>();
    const dataTransfer = { setData: (type: string, value: string) => carried.set(type, value), getData: (type: string) => carried.get(type) ?? "", get types() { return [...carried.keys()]; } };
    const card = (await screen.findByText("Paint Box")).closest("li");
    assert(card, "The app card must be in a list");
    fireEvent.dragStart(card, { dataTransfer });
    await waitFor(() => { expect(container.querySelector(".stage canvas")).not.toBeNull(); });
    const stage = container.querySelector(".stage");
    assert(stage, "The house must be present");
    fireEvent.dragOver(stage, { dataTransfer });
    fireEvent.drop(stage, { dataTransfer });
    await waitFor(() => { expect(library.apps.get("paint-box")?.shelf).toBe(Shelf.YOURS); });
  });
});

describe("a light went out", () => {
  it("is one message about the cause, with one button that mends it", async () => {
    const { user, library } = renderAt("/", { apps: 100, trouble: true });
    expect(await title("One thing for you.")).toBeInTheDocument();
    await user.click(await link(/Records stopped/));
    expect(await title("Records stopped.")).toHaveFocus();
    await user.click(await button(/Who is waiting/));
    await expectNoA11yViolations(document.body);
    await user.click(await button(/Start it again/));
    expect(await title("All good again.")).toBeInTheDocument();
    expect(library.parts.get("records")?.state).toBe(PartState.AWAKE);
  });
});

describe("shared parts", () => {
  it("says who loses it before it is turned off", async () => {
    const { user, library } = renderAt("/apps/parts");
    await user.click(await button(/^Speech/));
    expect(window.location.pathname).toBe("/apps/parts/speech");
    await user.click(await button("Turn off"));
    expect(await screen.findByText("Pan cannot work without it, so it goes to the attic too. Its data stays.")).toBeInTheDocument();
    await user.click(await button("Keep it"));
    expect(library.granted).toEqual([]);
    await user.click(await button("Turn off"));
    await user.click(await button("Put away Pan and turn Speech off"));
    expect(await screen.findByText("Speech is off.")).toBeInTheDocument();
    // Both in one yes: turning it off alone would leave the app broken.
    expect(library.granted.map(({ wish }) => wish.case)).toEqual(["setMode", "setPart"]);
    expect(library.apps.get("pan")?.mode).toBe(Mode.PUT_AWAY);
    await user.click(await button("Turn on"));
    expect(await screen.findByText("Speech is on again.")).toBeInTheDocument();
  });

  it("keeps on what the house stands on", async () => {
    renderAt("/apps/parts/vault");
    expect(await screen.findByText(/^Key Cabinet keeps this on\. ./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Turn off" })).toBeNull();
  });

  it("lets one leave that nobody needs, after a yes", async () => {
    const { user, library } = renderAt("/apps/parts/old-search");
    await user.click(await button("Remove"));
    expect(await title("Is this right?")).toBeInTheDocument();
    await user.click(await button("Yes, do it"));
    expect(await title("Done.")).toBeInTheDocument();
    expect(library.parts.get("old-search")?.state).toBe(PartState.NOT_INSTALLED);
  });

  it("finds a small program in the toolbox by what it does", async () => {
    const { user } = renderAt("/apps/parts");
    await user.click(await button(/^Toolbox/));
    await user.type(await screen.findByRole("searchbox"), "films");
    expect(await screen.findByText("Cuts films into pieces. For Film Room.")).toBeInTheDocument();
    expect(screen.queryByText("Tool 2")).toBeNull();
  });

  it("folds by job when there are many, and opens the fold of the one asked for", async () => {
    const { user } = renderAt("/apps/parts/part-1", { apps: 100 });
    expect(await screen.findByText(/Its real name is Product 2/)).toBeInTheDocument();
    await user.click(await button(/^Storing things/));
    await expectNoA11yViolations(document.body);
  });
});

describe("many apps", () => {
  it("keeps the On and Asleep counts and filters in step with Home", async () => {
    const library = new FakeLibrary({ apps: 25 });
    for (const [id, state] of Object.entries({ aquila: AppState.STARTING, "day-plan": AppState.STOPPED, letterbox: AppState.TROUBLE, pan: AppState.ASLEEP, vega: AppState.ON })) {
      const app = library.apps.get(id);
      if (!app) throw new Error(id);
      app.state = state;
      app.line = "Studio set";
    }
    const { user } = renderAt("/", library);
    const all = await link(/^All 25 apps/);
    expect(all).toHaveTextContent("4 on, 18 asleep");
    await user.click(all);
    const on = await button("On 4");
    const asleep = await button("Asleep 18");
    await user.type(await screen.findByRole("searchbox"), "studio set");
    await user.click(on);
    expect((await row("Vega")).getByText(/^On,/)).toBeVisible();
    expect(screen.queryByText("Pan")).toBeNull();
    await user.click(asleep);
    expect((await row("Pan")).getByText(/^Asleep,/)).toBeVisible();
    expect(screen.queryByText("Vega")).toBeNull();
    for (const name of ["Aquila", "Day Plan", "Letterbox"]) expect(screen.queryByText(name)).toBeNull();
    await user.click(await button("All 25"));
    expect((await row("Aquila")).getByText("Starting")).toBeVisible();
    expect((await row("Day Plan")).getByText("Stopped")).toBeVisible();
    expect((await row("Letterbox")).getByText("Does not answer")).toBeVisible();
  });

  it("shows matches from the attic, helpers and protected apps without asking people to unfold them", async () => {
    const { user } = renderAt("/apps", { apps: 100 });
    const search = await screen.findByRole("searchbox");
    for (const [query, name] of [["book-room", "Book Room"], ["outside", "Tunnel"], ["keys", "Key Cabinet"]] as const) {
      await user.clear(search);
      await user.type(search, query);
      expect(await screen.findByText(name)).toBeVisible();
      expect(screen.queryByText("Nothing by that name here.")).toBeNull();
    }
    await user.clear(search);
    await user.type(search, "nowhere-123");
    expect(await screen.findByText("Nothing by that name here.")).toBeInTheDocument();
  });

  it("folds by kind, finds one of five hundred, and never draws them all", async () => {
    const { user, container } = renderAt("/apps", { apps: 500 });
    const kind = await button(/^Code and tools/);
    expect(container.querySelectorAll("main li").length).toBeLessThan(60);
    await user.click(kind);
    await expectNoA11yViolations(document.body);
    expect(container.querySelectorAll("main li").length).toBeLessThan(80);
    await user.type(await screen.findByRole("searchbox"), "nooch");
    expect(await link(/^Nooch/)).toBeInTheDocument();
    await user.clear(await screen.findByRole("searchbox"));
    await user.click(await button("On 75"));
    expect(await button("On 75")).toHaveAttribute("aria-pressed", "true");
  }, 20_000);

  it("clears out what nobody opened for months, in one go", async () => {
    const { user, library } = renderAt("/apps", { apps: 100 });
    await user.click(await button(/^Put \d+ apps in the attic/));
    expect(await screen.findByText(/apps moved to the attic/)).toBeInTheDocument();
    expect(library.granted.length).toBeGreaterThan(5);
    expect(library.granted.every(({ wish }) => wish.case === "setMode" && wish.value.mode === Mode.PUT_AWAY)).toBe(true);
    expect(library.apps.get("aquila")?.shelf).toBe(Shelf.YOURS);
  });

  it("puts apps of a kind next to each other", async () => {
    const { user, library } = renderAt("/apps", { apps: 100 });
    await user.click(await button(/^Tidy the house/));
    expect(await screen.findByText("The house is tidy.")).toBeInTheDocument();
    expect(library.granted.map(({ wish }) => wish.case)).toEqual(["tidyHouse"]);
  });

  it("shows more only when asked", async () => {
    const { user } = renderAt("/needs/part%3Arecords", { apps: 100, trouble: true });
    await user.click(await button(/Who is waiting/));
    expect(await button("Show 12 more of 17")).toBeInTheDocument();
    await user.click(await button("Show 12 more of 17"));
    expect(await button("Show 5 more of 5")).toBeInTheDocument();
    expect(document.activeElement).toBe(document.querySelector("li:nth-child(13)[tabindex='-1']"));
  });
});

describe("finding your way", () => {
  it("has a real address for every screen, moves the focus, and returns to the list as it was", async () => {
    const { user } = renderAt("/apps", { apps: 100 });
    await user.type(await screen.findByRole("searchbox"), "vega");
    await user.click(await link(/^Vega/));
    expect(await title("Vega")).toHaveFocus();
    expect(window.location.pathname).toBe("/app/vega");
    expect(document.title).toBe("App · Cepheus");
    await user.click(await link("‹ Apps"));
    await waitFor(() => { expect(window.location.pathname).toBe("/apps"); });
    expect(await screen.findByRole("searchbox")).toHaveValue("vega");
  });

  it("jumps over the navigation", async () => {
    const { user } = renderAt("/");
    await title("All quiet.");
    await user.click(await link("Skip to the page"));
    expect(await title("All quiet.")).toHaveFocus();
  });

  it("works the same without the picture", async () => {
    const { user, container } = renderAt("/apps", {}, false);
    await user.click(await link(/^Aquila/));
    expect(await title("Aquila")).toBeInTheDocument();
    expect(container.querySelector("canvas")).toBeNull();
    await user.click(await link("Choose your world"));
    expect(await title("No picture here.")).toBeInTheDocument();
  });
});

describe("an app that came along", () => {
  it("says with whom", async () => {
    renderAt("/apps");
    expect(await screen.findByText("Came with Letterbox and Pan")).toBeInTheDocument();
  });
});

describe("the answers", () => {
  it("say that nobody answered, and ask again", async () => {
    const library = new FakeLibrary();
    let silent = true;
    let attempts = 0;
    const transport = createRouterTransport((router) => {
      router.service(LibraryService, {
        getOverview: () => {
          attempts += 1;
          if (silent) throw new ConnectError("the line is dead", Code.Unavailable);
          return { computer: create(ComputerSchema, { target: "local", name: "Studio PC" }), rooms: [...library.apps.values()].slice(0, 1) };
        },
      });
    });
    window.history.replaceState(null, "", "/");
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><App transport={transport} picture={() => Promise.reject(new Error("no"))} /></QueryClientProvider>);
    expect(await title("No answer.")).toBeInTheDocument();
    expect(screen.getByText("The line is dead.", { exact: false, normalizer: (text) => text.replace(/^t/, "T") })).toBeInTheDocument();
    expect(attempts).toBe(1);
    silent = false;
    fireEvent.click(await button("Try again"));
    expect(await title("All quiet.")).toBeInTheDocument();
  });

  it("follow what somebody else changed", async () => {
    const { library } = renderAt("/");
    expect(await link(/^Pan/)).toHaveTextContent("Asleep");
    const pan = library.apps.get("pan");
    assert(pan, "Missing Pan fixture");
    pan.name = "Pan the Second";
    library.touch();
    expect(await screen.findByText("Pan the Second")).toBeInTheDocument();
  });
});

describe("memory", () => {
  it("appears by itself once it is measured, though nothing else changed", async () => {
    const { library } = renderAt("/app/aquila");
    const aquila = library.apps.get("aquila");
    assert(aquila, "Missing Aquila fixture");
    const measured = aquila.memoryBytes;
    aquila.memoryBytes = undefined;
    library.touch();
    expect(await screen.findByText("On")).toBeInTheDocument();
    aquila.memoryBytes = measured;
    expect(await screen.findByText("On, 305 MB", {}, { timeout: 12_000 })).toBeInTheDocument();
  });
});

describe("inside an app", () => {
  it("opens it in its own window", async () => {
    const page = openedPage();
    const { user } = renderAt("/app/pan");
    await user.click(await button("Open"));
    await waitFor(() => { expect(page.location.replace).toHaveBeenCalledWith("http://localhost:9/pan"); });
    expect(page.opener).toBeNull();
  });

  it("gives a link when the browser allows no window", async () => {
    vi.spyOn(window, "open").mockReturnValue(null);
    const { user } = renderAt("/app/pan");
    await user.click(await button("Open"));
    expect((await screen.findByText("Pan is ready.")).parentElement?.querySelector("a")?.getAttribute("href")).toBe("http://localhost:9/pan");
  });

  it("starts it again, gives it another room, and takes the new version", async () => {
    const { user, library } = renderAt("/app/letterbox");
    await user.click(await button("Restart"));
    expect(await screen.findByText("Letterbox answers again.")).toBeInTheDocument();
    await user.click(screen.getByText("More about Letterbox"));
    await user.click(await button("Another room"));
    await expectNoA11yViolations(document.body);
    await user.click(await screen.findByRole("menuitemradio", { name: "Writing and publishing" }));
    await waitFor(() => { expect(library.apps.get("letterbox")?.room?.kind).toBe("press"); });
    await user.click(await button(/There is a new version/));
    expect(await screen.findByText("Letterbox is up to date.")).toBeInTheDocument();
  });
});

describe("updates", () => {
  it("offers what is new, and leaves alone what must be left alone", async () => {
    const { user, library } = renderAt("/updates");
    expect(await title("2 new versions.")).toBeInTheDocument();
    expect(screen.getByText("No longer offered. Yours keeps working.")).toBeInTheDocument();
    expect(await link("Choose")).toHaveAttribute("href", "/app/day-plan/update");
    await user.click(await button("Update all 2"));
    expect(await title("Everything is up to date.")).toBeInTheDocument();
    expect(library.apps.get("day-plan")?.update).toBe(UpdateState.CHANGED_HERE);
  });

  it("takes the new one beside your own, and says that yours is kept", async () => {
    const { user, library } = renderAt("/app/day-plan/update");
    await title("You changed Day Plan.");
    expect(await button(/^Take the new one.*Your copy is kept, and you can go back to it/)).toBeInTheDocument();
    await user.click(await button(/^Take the new one/));
    await waitFor(() => { expect(library.apps.get("day-plan")?.update).toBe(UpdateState.CURRENT); });
  });

  it("stops asking about a version you do not want", async () => {
    const { user, library } = renderAt("/app/day-plan/update");
    await user.click(await button(/^Keep mine/));
    await waitFor(() => { expect(library.granted.at(-1)?.wish.case).toBe("keepMine"); });
    expect(library.apps.get("day-plan")?.update).not.toBe(UpdateState.CHANGED_HERE);
  });
});

describe("the world", () => {
  it("keeps a free one, only shows another, and lets it stay the night", async () => {
    const { user, library } = renderAt("/world");
    await user.click(await button("Log house"));
    await waitFor(() => { expect(library.world.house).toBe("log"); });
    await user.click(await button(/Castle/));
    expect(await screen.findByText("Castle, rolling hills.")).toBeInTheDocument();
    expect(library.world.house).toBe("log");
    await user.click(await button("Stay the night, free"));
    await waitFor(() => { expect(library.trying?.house).toBe("castle"); });
    expect(await screen.findByText(/Yours until morning/)).toBeInTheDocument();
    await user.click(await link("Home"));
    expect(await screen.findByText("The castle goes home in the morning")).toBeInTheDocument();
    await user.click(await link(/The castle goes home/));
    await user.click(await button("Send it home"));
    await waitFor(() => { expect(library.trying).toBeUndefined(); });
    expect(library.world.house).toBe("log");
  });

  it("keeps the look you hold up now when the one before is saved", async () => {
    const { user, library } = renderAt("/world");
    const saved = library.waitWithWorld();
    await user.click(await button("Day"));
    await user.click(await button(/Castle/));
    expect(await button("Stay the night, free")).toBeInTheDocument();
    saved();
    await waitFor(() => { expect(library.world.light).toBe(Light.DAY); });
    // Long enough for the house to be read again.
    await act(async () => { await new Promise((done) => { setTimeout(done, 100); }); });
    expect(await button("Stay the night, free")).toBeInTheDocument();
  });

  it("puts a look down again when you leave, and dresses the card for the day", async () => {
    const { user } = renderAt("/world");
    await user.click(await button("Day"));
    await waitFor(() => { expect(document.documentElement.dataset.theme).toBe("light"); });
    await user.click(await button("Place"));
    await user.click(await button(/The Moon/));
    expect(await screen.findByText("Town house, the moon.")).toBeInTheDocument();
    await user.click(await link("Rules"));
    await user.click(await link("Choose your world"));
    expect(screen.queryByText("Town house, the moon.")).toBeNull();
  });
});
