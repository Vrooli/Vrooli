import { JoinUse, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { forgetKept } from "../hooks/useKept";
import { t } from "../i18n";
import { button, cleanup, expectNoA11yViolations, fireEvent, link, renderAt, row, screen, title, waitFor } from "../test-utils";
import { PASSPHRASE } from "../test-utils/fakeQuestions";

afterEach(() => {
  cleanup();
  forgetKept();
  vi.restoreAllMocks();
});

const MINI = { id: "mini", name: "Mac mini", os: "macOS 26", apps: 3 };
const OFFICE = { id: "office", name: "Office PC", level: Level.LOOK_ONLY, limitedThere: true };
/** Your own, and you set the limit from here. */
const LIMITED = { ...MINI, level: Level.LOOK_ONLY };
const BOOK = { id: "book", name: "MacBook", asleep: 7 };
const RENTED = { id: "rented", name: "Rented computer", rental: { costPerHour: "$0.60", costSoFar: "$1.80", stillCostsWhenOff: true } };
const ALL = [MINI, BOOK, OFFICE, RENTED];

describe("a question that setup left open", () => {
  const TITLE = "Open your saved keys";
  const field = async (): Promise<HTMLElement> => screen.findByLabelText("Type it here", { selector: "input" });

  it("is reached from Home in one press, and is gone with the right passphrase", async () => {
    const { user, library } = renderAt("/", { question: "passphrase" });
    await user.click(await link(/Vrooli has a question for you/));
    expect(await title("Studio PC.")).toBeInTheDocument();
    expect(await field()).toHaveAttribute("type", "password");
    await user.type(await field(), `${PASSPHRASE}{Enter}`);
    // Spaces belong to a passphrase.
    await waitFor(() => { expect(library.questions.answers).toEqual([{ requestId: "credential-store-access:passphrase", value: PASSPHRASE }]); });
    await waitFor(() => { expect(screen.queryByRole("heading", { name: TITLE })).toBeNull(); });
    await user.click(await link("Home"));
    await title(/./);
    expect(screen.queryByText("Vrooli has a question for you")).toBeNull();
  });

  it.each([[false, "That didn't open your saved keys."], [true, "That didn't open it. Check it and type it again."]])("says that a passphrase didn't open it, and keeps nothing of it (no reason given: %s)", async (noReason, said) => {
    const logged = (["log", "info", "warn", "error"] as const).map((level) => vi.spyOn(console, level));
    const { user, client } = renderAt("/computer", { question: "passphrase", noReason });
    await user.type(await field(), "not-the-one");
    await user.click(await button("Open"));
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(await field()).toHaveValue("");
    const kept = [document.documentElement.outerHTML, window.location.href, JSON.stringify(window.history.state), JSON.stringify([window.localStorage, window.sessionStorage].map((store) => Object.entries(store))),
      JSON.stringify([...client.getQueryCache().getAll().map((one) => [one.queryKey, one.state.error?.message]), ...client.getMutationCache().getAll().map((one) => one.state.variables)]),
      ...logged.map((spy) => JSON.stringify(spy.mock.calls.map((call) => call.map(String))))];
    expect(kept.join("\n")).not.toContain("not-the-one");
  });

  it("does not call a passphrase wrong that nobody could try", async () => {
    const { user } = renderAt("/computer", { question: "passphrase", noWay: true });
    await user.type(await field(), PASSPHRASE);
    await user.click(await button("Open"));
    expect(await screen.findByText(/The way to that computer is closed/)).toBeInTheDocument();
    expect(screen.queryByText(/That didn't open/)).toBeNull();
    expect(await field()).toBeInTheDocument();
  });

  it("says what is out of reach before the yes to start with no keys", async () => {
    const { user, library } = renderAt("/computer", { question: "start-over" });
    const yes = await button("Start with no saved keys");
    const said = screen.getByText(/The locked ones are kept\./);
    expect(said.compareDocumentPosition(yes) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(library.questions.answers).toEqual([]);
    await user.click(yes);
    await waitFor(() => { expect(library.questions.answers).toEqual([{ requestId: "credential-store-start-over:confirm", value: "true" }]); });
    await waitFor(() => { expect(screen.queryByRole("button", { name: "Start with no saved keys" })).toBeNull(); });
  });

  it("stands on the page of a joined computer too, and is answered there", async () => {
    const others = [{ id: "mini", name: "Mac mini", fake: { question: "passphrase" } }];
    const { user, library, there } = renderAt("/computers/mini", { others });
    await user.type(await field(), PASSPHRASE);
    await user.click(await button("Open"));
    await waitFor(() => { expect(there.mini?.questions.answers).toHaveLength(1); });
    expect(library.questions.answers).toEqual([]);
  });

  it("is only told where a limit forbids the answer", async () => {
    renderAt("/computers/mini", { others: [{ id: "mini", name: "Mac mini", level: Level.LOOK_ONLY, fake: { question: "start-over" } }] });
    expect(await button("Start with no saved keys")).toBeDisabled();
    expect(await screen.findByText("You may only look here.")).toBeInTheDocument();
  });

  it("cannot be answered by somebody who may only look at this computer, and that is said once", async () => {
    renderAt("/computer", { question: "start-over", lookOnly: true });
    expect(await button("Start with no saved keys")).toBeDisabled();
    expect(await screen.findAllByText(/You may only look/)).toHaveLength(1);
  });

  it("is not there when nothing is open", async () => {
    renderAt("/computer");
    await title("Studio PC.");
    await waitFor(() => { expect(screen.queryByText(t("wait.looking"))).toBeNull(); });
    expect(document.querySelector(".question")).toBeNull();
  });

  it("has no barrier", async () => {
    const { container } = renderAt("/computer", { question: "passphrase" });
    await field();
    await expectNoA11yViolations(container);
  });
});

describe("your computers", () => {
  it("says for each what it is, and what it costs", async () => {
    const { container } = renderAt("/computers", { others: ALL });
    expect(await link(/^Studio PC\s*You are here/)).toBeInTheDocument();
    expect(await link(/^Mac mini.*3 apps/)).toHaveAttribute("href", "/?target=mini");
    expect(await link(/^MacBook\s*Asleep since/)).toBeInTheDocument();
    expect(await link(/^Office PC\s*You may look/)).toBeInTheDocument();
    expect(await link(/^Rented computer\s*\$0\.60 an hour\s*\$1\.80/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("lists phones under the computers, with nothing to press", async () => {
    renderAt("/computers", { phones: [{ name: "iPhone", used: 24 }, { name: "Android tablet" }] });
    const phone = await screen.findByText("iPhone");
    const line = phone.closest("li");
    expect(line).toHaveTextContent(/Gets your alerts.*Last used yesterday/);
    expect(line?.querySelector("a, button")).toBeNull();
    // No light either: whether a phone is on is not known.
    expect(line?.querySelector(".dot")).toHaveAttribute("data-state", "unknown");
    // Nobody can say when, so nothing is said.
    expect(screen.getByText("Android tablet").closest("li")).not.toHaveTextContent("Last used");
  });

  it("folds many of one kind", async () => {
    const { user } = renderAt("/computers", { others: Array.from({ length: 40 }, (_, i) => ({ id: `cloud-${i}`, name: `Cloud ${i}`, group: "In the cloud" })) });
    expect(screen.queryByText("Cloud 3")).toBeNull();
    await user.click(await button(/^In the cloud\s*40 computers/));
    expect(await link(/^Cloud 3/)).toBeInTheDocument();
  });

  it("says when costs are not known, instead of nothing", async () => {
    renderAt("/computers", { others: ALL, costsUnknown: "The app that rents computers does not answer" });
    expect(await screen.findByText("The app that rents computers does not answer.")).toBeInTheDocument();
  });

  it("can be changed in the title of the list of apps", async () => {
    const { user } = renderAt("/apps", { others: [MINI] });
    await user.click(await button("Studio PC"));
    await user.click(await screen.findByRole("menuitemradio", { name: /Mac mini/ }));
    expect(window.location.search).toBe("?target=mini");
    await button("Mac mini");
  });
});

describe("somebody who may only look at this computer", () => {
  const others = [LIMITED, { ...OFFICE, id: "studio", limitedThere: true }, { ...MINI, id: "old", name: "Old PC" }, BOOK, RENTED];
  it.each([
    ["/computers/new", "Make the line"], ["/computers/knock/knock-1", "Yes, same words"], ["/computers/join", /./],
    ["/computers/mini", /Lift the limit/], ["/computers/mini?target=mini", /Lift the limit/], ["/?target=mini", "Lift the limit"], ["/computers/studio", "Choose"],
    ["/computers/old", /^Restart/], ["/computers/old", /^Forget|^Remove/], ["/computers/rented", /^Give it back/], ["/computers/bring/old", /^Bring/],
  ])("finds no live button at %s: %s", async (address, name) => {
    const { library } = renderAt(address, { lookOnly: true, knocks: true, nearby: ["Garage PC"], others });
    expect(await screen.findAllByText(/^You may only look/)).toHaveLength(1);
    const found = await screen.findAllByRole("button", { name });
    for (const one of found) expect(one).toBeDisabled();
    const live = [...document.querySelectorAll<HTMLButtonElement>("#screen button:not(:disabled)")].filter((one) => !one.hasAttribute("aria-expanded"));
    expect(live.map((one) => one.textContent)).toEqual([]);
    expect(library.computers.done).toEqual([]);
  });

  it("is let in again by the computer that said no, not by the one that is looked at", async () => {
    const { user, there } = renderAt("/computers/mini?target=mini", { others: [LIMITED] });
    await user.click(await button(/^Lift the limit/));
    await waitFor(() => { expect(there.mini?.options.lookOnly).toBe(false); });
  });
});

describe("inside another computer", () => {
  it("changes that one, and never this one", async () => {
    const { user, library, there } = renderAt("/apps?target=mini", { others: [MINI] });
    expect(await screen.findByText("All of this happens on Mac mini.")).toBeInTheDocument();
    await user.click(await (await row("Pan")).findByRole("button", { name: /When needed/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Always on/ }));
    await waitFor(() => { expect(there.mini?.apps.get("pan")?.mode).toBe(Mode.ALWAYS_ON); });
    expect(library.apps.get("pan")?.mode).toBe(Mode.WHEN_NEEDED);
  });

  it("refuses an answer that comes from another computer", async () => {
    renderAt("/?target=mini", { others: [{ ...MINI, fake: { target: "local" } }] });
    expect(await title("Another computer answered.")).toBeInTheDocument();
    expect(screen.queryByText("Aquila")).toBeNull();
  });

  it("switches off every control where you may only look", async () => {
    const { there } = renderAt("/apps?target=office", { others: [OFFICE] });
    expect(await screen.findByText("You may only look.")).toBeInTheDocument();
    expect(screen.queryByText(/on the computer itself/)).toBeNull();
    expect(await (await row("Book Room")).findByRole("button", { name: "Bring back" })).toBeDisabled();
    expect(await (await row("Pan")).findByRole("button", { name: /When needed/ })).toBeDisabled();
    fireEvent.click(await link(/^Aquila/));
    await title("Aquila");
    for (const answer of screen.getAllByRole("radio")) expect(answer).toBeDisabled();
    expect(await button("Restart")).toBeDisabled();
    expect(there.office?.granted).toEqual([]);
  });

  it("says nothing of rights where there is no limit", async () => {
    renderAt("/apps?target=mini", { others: [MINI] });
    await screen.findByText("All of this happens on Mac mini.");
    expect(screen.queryByRole("link", { name: "Ask for more" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Lift the limit" })).toBeNull();
    expect(await (await row("Pan")).findByRole("button", { name: /When needed/ })).toBeEnabled();
  });

  it("lifts a limit that was set from here at once, without asking anybody", async () => {
    const { user, library } = renderAt("/apps?target=mini", { others: [LIMITED] });
    expect(await (await row("Pan")).findByRole("button", { name: /When needed/ })).toBeDisabled();
    expect(screen.queryByRole("link", { name: "Ask for more" })).toBeNull();
    await user.click(await button("Lift the limit"));
    expect(await screen.findByText("You can do everything on Mac mini again.")).toBeInTheDocument();
    expect(await screen.findByText("All of this happens on Mac mini.")).toBeInTheDocument();
    await waitFor(async () => { expect(await (await row("Pan")).findByRole("button", { name: /When needed/ })).toBeEnabled(); });
    expect(library.computers.done).toEqual([expect.objectContaining({ what: "limit", target: "mini", level: Level.ANYTHING })]);
  });

  it("is limited on purpose on its own page, and back again", async () => {
    const { user, library, container } = renderAt("/computers/mini", { others: [MINI] });
    await user.click(await button("Do anything"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^Look only/ }));
    expect(await screen.findByText("On Mac mini you may now: Look only.")).toBeInTheDocument();
    expect(await button(/^Lift the limit/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Undo"));
    await waitFor(() => { expect(screen.queryByRole("button", { name: /^Lift the limit/ })).toBeNull(); });
    expect(library.computers.done.map(({ level }) => level)).toEqual([Level.LOOK_ONLY, Level.ANYTHING]);
  });

  it("cannot lift here what a person there has set", async () => {
    renderAt("/computers/office", { others: [OFFICE] });
    expect(await screen.findByText("Ask for more")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Lift the limit/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Look only" })).toBeNull();
  });

  it("says nothing of rights on a rented one", async () => {
    renderAt("/computers/rented", { others: [RENTED] });
    await button(/^Give it back/);
    expect(screen.queryByText("You may")).toBeNull();
    expect(document.body.textContent).not.toMatch(/Do anything|limit/i);
  });

  it("asks a person there for more", async () => {
    const { user, library } = renderAt("/apps?target=office", { others: [OFFICE] });
    await user.click(await link("Ask for more"));
    await user.click(await button("Choose"));
    expect(screen.queryByRole("menuitemradio", { name: "Look only" })).toBeNull();
    await user.click(await screen.findByRole("menuitemradio", { name: "Run jobs" }));
    expect(await screen.findByText("Waiting for a yes on Office PC")).toBeInTheDocument();
    expect(library.computers.done).toEqual([expect.objectContaining({ what: "ask for more", target: "office", level: Level.RUN_JOBS })]);
  });

  it("says first what a rented one costs", async () => {
    renderAt("/?target=rented", { others: [RENTED] });
    expect(await screen.findByText("$0.60 an hour.")).toBeInTheDocument();
    expect(screen.getByText("$1.80 so far")).toBeInTheDocument();
    expect(await link("Give it back")).toHaveAttribute("href", "/computers/rented?target=rented");
  });
});

describe("a computer that sleeps", () => {
  it("shows what it said last, and keeps what is asked until it wakes", async () => {
    const { user, library, there } = renderAt("/?target=book", { others: [BOOK] });
    expect(await screen.findByText(/^Asleep\. This is from /)).toBeInTheDocument();
    expect(await link(/^Aquila\s*Asleep with its computer/)).toBeInTheDocument();
    await user.click(await link("Apps"));
    await user.click(await (await row("Pan")).findByRole("button", { name: /When needed/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Always on/ }));
    expect(await screen.findByText("This waits until MacBook wakes.")).toBeInTheDocument();
    expect(library.computers.waiting).toHaveLength(1);
    expect(there.book?.granted).toEqual([]);
    await user.click(await button("Undo"));
    await waitFor(() => { expect(library.computers.waiting).toEqual([]); });
  });

  it("lists what waits, and lets it go", async () => {
    const { user, library } = renderAt("/apps?target=book", { others: [BOOK] });
    await user.click(await (await row("Pan")).findByRole("button", { name: /When needed/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Always on/ }));
    await user.click(await link(/1 change waits/));
    await screen.findByText("Waits until MacBook wakes");
    await user.click(await button(/^Take away/));
    await waitFor(() => { expect(library.computers.waiting).toEqual([]); });
  });
});

describe("joining", () => {
  it("compares three words, and gives this computer everything there with the one yes", async () => {
    const { user, library, container } = renderAt("/computers", { others: [MINI], knocks: true });
    await user.click(await link(/^Garage PC wants to join/));
    await title("Garage PC wants to join.");
    expect(screen.getAllByRole("listitem").map((word) => word.textContent)).toEqual(["lamp", "river", "seven"]);
    expect(screen.getByRole("radio", { name: "Do anything" })).toBeChecked();
    expect(screen.getByText("Studio PC can do everything on Garage PC from now on. Nobody has to say yes over there.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Yes, same words"));
    expect(await link(/^Garage PC/)).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: Level.ANYTHING }]);
  });

  it("can be let in with a limit, on purpose", async () => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true });
    await user.click(await screen.findByRole("radio", { name: "Look only" }));
    expect(screen.getByText(/^A limit: you see how Garage PC is doing/)).toBeInTheDocument();
    await user.click(await button("Yes, same words"));
    await waitFor(() => { expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: Level.LOOK_ONLY }]); });
  });

  it("turns somebody away", async () => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true });
    await user.click(await button("No"));
    await title("Your computers.");
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: undefined }]);
  });

  it("gives the one line there is, and says for which system", async () => {
    const { user } = renderAt("/computers/new", { oneLine: { windowsCommand: "vrooli.exe bridge join --invite made-up" } });
    await user.click(await button("Make the line"));
    expect(await screen.findByText("vrooli.exe bridge join --invite made-up")).toBeInTheDocument();
    expect(screen.getByText("Windows")).toBeInTheDocument();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(document.body.textContent).not.toMatch(/works until|undefined/);
  });

  it("gives one line for the other computer", async () => {
    const { user } = renderAt("/computers/new");
    await user.click(await button("Make the line"));
    expect(await screen.findByText("vrooli bridge join --invite made-up-invite")).toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "Windows" }));
    expect(screen.getByText("vrooli.exe bridge join --invite made-up-invite")).toBeInTheDocument();
  });

  it.each([["yes", "You are in."], ["no", "Studio PC said no."], ["late", "Nobody answered on Studio PC in time."]] as const)("joins another one, and hears %s", async (answers, said) => {
    const { user, library } = renderAt("/computers/join", { name: "Garage PC", nearby: ["Studio PC"], answers });
    await title("Studio PC is nearby.");
    expect(screen.getByText("Studio PC will be able to do everything on this computer.")).toBeInTheDocument();
    await user.click(await button(/^Lend Studio PC its power/));
    await title(said);
    expect(library.computers.done).toEqual([{ what: "ask", target: "near-0", use: JoinUse.LEND_POWER }]);
  });

  it("shows the words to compare while nobody has answered", async () => {
    const { user } = renderAt("/computers/join", { name: "Garage PC", nearby: ["Studio PC"] });
    await user.click(await button(/^A few apps of its own/));
    await title("Say yes on Studio PC.");
    expect(screen.getByText("river")).toBeInTheDocument();
  });
});

describe("moving an app", () => {
  it("says what goes along, and leaves the old one until the new one answers", async () => {
    const { user, library } = renderAt("/app/pan/move", { others: [OFFICE, BOOK, MINI] });
    await title(/^Move Pan to\s*Mac mini/);
    expect(await screen.findByText("What it knows and its rules")).toBeInTheDocument();
    expect(screen.getByText("The old one stays here")).toBeInTheDocument();
    expect(screen.getByText("Gmail goes along, encrypted")).toBeInTheDocument();
    expect(screen.getByText("Speech")).toBeInTheDocument();
    await user.click(await button("Move it"));
    await title("Pan lives on Mac mini now.");
    expect(library.computers.done).toEqual([{ what: "move", target: "mini" }]);
    expect(await link("See it on Mac mini")).toHaveAttribute("href", "/app/pan?target=mini");
  });

  it("says when it did not work, and that it runs here as before", async () => {
    const { user } = renderAt("/app/pan/move", { others: [MINI], moveFails: true });
    await user.click(await button("Move it"));
    await title("Pan stayed here.");
    expect(screen.getByText("It did not answer there. It runs here, as before.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^See it on/ })).toBeNull();
  });

  it("is not possible to a computer that sleeps or may only be looked at", async () => {
    renderAt("/app/pan/move", { others: [OFFICE, BOOK] });
    await title("There is no other computer to move to.");
  });
});

describe("a whole computer", () => {
  it("is given back only after a second yes with its name, and is gone when the provider says so", async () => {
    const { user, library } = renderAt("/computers/rented", { others: [RENTED] });
    expect(await screen.findByText(/Only giving it back does/)).toBeInTheDocument();
    await user.click(await button(/^Give it back/));
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Delete Rented computer"));
    await title("It is gone.");
    expect(screen.getByText("$1.80 in all. Nothing more will come.")).toBeInTheDocument();
    expect(screen.getByText(/^Deleted, confirmed at \d\d:\d\d$/)).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "give back", target: "rented", name: "Rented computer" }]);
  });

  it("never says that a bill has ended before that", async () => {
    const { user } = renderAt("/computers/rented", { others: [RENTED], billRuns: true });
    await user.click(await button(/^Give it back/));
    await user.click(await button("Delete Rented computer"));
    await title("It is being deleted.");
    expect(screen.getByText(/The bill may still run/)).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/Nothing more will come|It is gone/);
  });

  it("is given back from inside it, and leads home", async () => {
    const { user } = renderAt("/computers/rented?target=rented", { others: [RENTED] });
    expect(await screen.findByText("All of this happens on Rented computer.")).toBeInTheDocument();
    expect(await screen.findByText("Memory")).toBeInTheDocument();
    expect(await screen.findByText("Up to date")).toBeInTheDocument();
    await user.click(await button(/^Give it back/));
    await user.click(await button("Delete Rented computer"));
    await title("It is gone.");
    expect(window.location.search).toBe("");
  });

  it("is restarted, or leaves the list, after a second yes", async () => {
    const { user, library } = renderAt("/computers/mini", { others: [MINI] });
    await user.click(await button(/^Restart it/));
    await user.click(await button("Restart Mac mini"));
    await user.click(await link(/^Mac mini/));
    await user.click(await link("About this computer"));
    await user.click(await button(/^Remove from your computers/));
    await user.click(await button("Remove Mac mini"));
    await waitFor(() => { expect(screen.queryByRole("link", { name: /^Mac mini/ })).toBeNull(); });
    expect(library.computers.done.map(({ what, name }) => `${what} ${name}`)).toEqual(["restart Mac mini", "forget Mac mini"]);
  });
});
