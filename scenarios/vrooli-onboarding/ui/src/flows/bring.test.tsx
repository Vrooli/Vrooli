import { forgetKept } from "../hooks/useKept";
import * as files from "../lib/saveFile";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const OLD = [{ id: "attic", name: "Attic PC" }];

describe("the recovery sheet", () => {
  it("counts from its own record, not from the last export", async () => {
    const library = new FakeLibrary({});
    library.keys.sheet = { exportedAt: "2026-01-02T03:04:05Z", uncovered: [] };
    renderAt("/rules/recovery", library);
    const made = await screen.findByText("Recovery sheet");
    // Its own date, not the export of 200 hours ago.
    await waitFor(() => { expect(made.nextElementSibling).toHaveTextContent(/Made .*Jan/); });
    expect(screen.queryByText(/newer than this sheet/)).not.toBeInTheDocument();
  });

  it("names the keys that are newer than it", async () => {
    const { library } = renderAt("/rules/recovery");
    const newer = await screen.findByText(/^One key is newer than this sheet: /);
    const name = library.keys.keys.find((key) => key.logicalId === "voices")?.name ?? "voices:value";
    expect(newer).toHaveTextContent(name);
  });

  it("is made at a press, shown once, and saved and printed from this window", async () => {
    const save = vi.spyOn(files, "saveFile").mockImplementation(() => undefined);
    const print = vi.spyOn(window, "print").mockImplementation(() => undefined);
    const { user, library, client, container } = renderAt("/rules/recovery");
    await user.click(await link("Print the sheet"));
    expect(await title("The recovery sheet.")).toBeInTheDocument();
    expect(library.rules.sheetWords).toEqual([]);
    await user.click(await button("Make it"));
    const [words = ""] = library.rules.sheetWords;
    expect(words).toMatch(/^([A-Z2-7]{4}-){5}[A-Z2-7]{4}$/);
    expect(await screen.findByText(words)).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Recovery sheet for Studio PC" })).toHaveTextContent("vrooli credentials recovery restore --input vrooli-keys-2026-01-02.recovery");
    // Paper is read on another day.
    expect(screen.getByText(/^Made on \d+ \w+ \d{4}$/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Save the file"));
    const [name, content] = save.mock.calls[0] ?? [];
    expect(name).toBe("vrooli-keys-2026-01-02.recovery");
    if (!ArrayBuffer.isView(content)) throw new Error("Expected recovery file bytes");
    expect(new TextDecoder().decode(content)).toBe("locked");
    await user.click(await button("Print the sheet"));
    expect(print).toHaveBeenCalled();
    // The words are in this window only: not in the address, the history, the browser or what is kept of answers.
    const kept = [window.location.href, JSON.stringify(window.history.state), JSON.stringify(window.localStorage), JSON.stringify(window.sessionStorage),
      JSON.stringify([...client.getQueryCache().getAll().map((query) => query.state.data), ...client.getMutationCache().getAll().map((one) => one.state.data)], (_, value: unknown) => (typeof value === "bigint" ? String(value) : value))];
    expect(kept.join()).not.toContain(words);
    // Leaving loses them. Coming back makes nothing by itself.
    await user.click(await link("‹ If this computer dies"));
    await user.click(await link("Print the sheet"));
    expect(await button("Make it")).toBeInTheDocument();
    expect(screen.queryByText(words)).not.toBeInTheDocument();
    expect(library.rules.sheetWords).toHaveLength(1);
    await user.click(await button("Make it"));
    await waitFor(() => { expect(library.rules.sheetWords).toHaveLength(2); });
    expect(library.rules.sheetWords[1]).not.toBe(words);
  });
});

describe("bringing the old house along", () => {
  it("asks for the old computer first", async () => {
    renderAt("/computers/bring");
    expect(await screen.findByText(/No other computer can be asked yet/)).toBeInTheDocument();
  });

  it("shows what comes, and follows app after app after one yes", async () => {
    const { user, library, container } = renderAt("/computers", { others: OLD });
    await user.click(await link("Bring the old house along"));
    await user.click(await link(/^Attic PC/));
    expect(await title("Bring Attic PC along.")).toBeInTheDocument();
    expect(await button(/^2 apps come/)).toBeInTheDocument();
    for (const [label, name] of [["Keys that come along", "Gmail"], ["Keys already here, kept as they are", "GitHub"], ["Keys to give here", "Weather"]] as const) {
      expect(screen.getByText(label).nextElementSibling).toHaveTextContent(name);
    }
    await user.click(await button(/^One stays there/));
    expect(screen.getByText("It keeps its things in a database, which cannot move yet.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Bring it"));
    expect(await title("Attic PC is coming.")).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "bring", target: "attic" }]);
    expect(screen.getByText("0 of 2 here")).toBeInTheDocument();
    library.computers.arrive(1);
    expect(await screen.findByText("1 of 2 here", undefined, { timeout: 5_000 })).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Stop after this one"));
    library.computers.arrive(1);
    // Stopped with nothing more to wait for is the end here: both arrived.
    expect(await screen.findByText("Attic PC is here.", undefined, { timeout: 15_000 })).toBeInTheDocument();
  }, 30_000);

  it("has the old computer lock its keys with words made here, inside the one yes", async () => {
    const { user, library, there } = renderAt("/computers/bring/attic", { others: OLD });
    expect(await screen.findByText("How much comes")).toBeInTheDocument();
    await user.click(await button("Bring it"));
    await waitFor(() => { expect(library.computers.keysSent).toBeDefined(); });
    const { keysSent } = library.computers;
    const packed = there.attic?.computers.packed;
    expect(packed?.target).toBe("attic");
    expect(packed?.keys).toEqual(["vrooli/gmail:key"]);
    expect(packed?.words).toMatch(/^([A-Z2-7]{4}-){5}[A-Z2-7]{4}$/);
    expect(keysSent).toEqual({ file: "locked", words: packed?.words });
    expect(JSON.stringify([Object.values(localStorage), Object.values(sessionStorage)]) + location.href).not.toContain(packed?.words ?? "none");
  });

  it("starts nothing without the keys until the person says so", async () => {
    const { user, library } = renderAt("/computers/bring/attic", { others: OLD, noKeys: true });
    expect(await screen.findByText("How much comes")).toBeInTheDocument();
    await user.click(await button("Bring it"));
    expect(await screen.findByText(/next Vrooli update on that computer/)).toBeInTheDocument();
    expect(library.computers.keysSent).toBeUndefined();
    await user.click(await button("Bring without these keys"));
    await waitFor(() => { expect(library.computers.keysSent).toEqual({ file: "", words: "" }); });
  });

  it("says what stopping leaves, and goes on later", async () => {
    const { user, library } = renderAt("/computers/bring/attic", { others: OLD, bringApps: 6 });
    await user.click(await button("Bring it"));
    await user.click(await button("Stop after this one"));
    library.computers.arrive(1);
    expect(await screen.findByText("What is here runs here. The rest runs on Attic PC, as before.", undefined, { timeout: 15_000 })).toBeInTheDocument();
    await user.click(await button("Go on"));
    expect(await button("Stop after this one")).toBeInTheDocument();
  }, 30_000);

  it.each([[0, "Nothing can come"], [100, "100 apps come"], [500, "500 apps come"]])("holds %i apps, a dozen at a time", async (bringApps, words) => {
    const { user, container } = renderAt("/computers/bring/attic", { others: OLD, bringApps });
    expect(await button(new RegExp(`^${words}`))).toBeInTheDocument();
    if (bringApps === 0) {
      expect(await button("Bring it")).toBeDisabled();
      return;
    }
    await user.click(await button(new RegExp(`^${words}`)));
    expect(container.querySelectorAll("li.row")).toHaveLength(12);
    await user.click(await button("Bring it"));
    await waitFor(() => { expect(container.querySelectorAll("li.row")).toHaveLength(12); });
  });
});
