import { Code, ConnectError } from "@connectrpc/connect";
import { onlineManager } from "@tanstack/react-query";
import { JoinUse, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { forgetKept } from "../hooks/useKept";
import { t } from "../i18n";
import { act, button, cleanup, expectNoA11yViolations, fireEvent, link, renderAt, row, screen, title, waitFor, type FakeOptions } from "../test-utils";
import { PASSPHRASE } from "../test-utils/fakeQuestions";
import { MANAGED_PUBLISHER } from "../test-utils/fakeManaged";

afterEach(() => {
  cleanup();
  onlineManager.setOnline(true);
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
  it("names the signed-in host and keeps enrollment out of a viewer's browser", async () => {
    const { library, container } = renderAt("/computers", { lookOnly: true, viaTunnel: true, knocks: true });
    expect(await screen.findByText("View only. Your apps and data stay on Studio PC. Both devices need to be online.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
    expect(container.querySelector('a[href*="/computers/knock/"], a[href="/computers/bring"], a[href="/rules/copy"]')).toBeNull();
    expect(library.computers.done).toEqual([]);
    await expectNoA11yViolations(container);
  });

  it("offers both connection directions at once, even with only this computer", async () => {
    const { container } = renderAt("/computers");
    expect(await link("Add a computer")).toHaveAttribute("href", "/computers/new");
    expect(await link("Join this computer to an existing setup")).toHaveAttribute("href", "/computers/join");
    expect(screen.getByText(/^Add a computer to see its Vrooli status here/)).toBeInTheDocument();
    expect(screen.getByText(/Device Control and app data sharing each need separate permission, and Device Control needs the full local install\.$/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("keeps Join this computer reachable when Bridge is unavailable and discovery is absent", async () => {
    const { user } = renderAt("/computers", { unavailable: "The Bridge is unavailable." });
    expect(await screen.findByText("The Bridge is unavailable.")).toBeInTheDocument();
    expect(await link("Add a computer")).toHaveAttribute("href", "/computers/new");
    const join = await link("Join this computer to an existing setup");
    expect(join).toHaveAttribute("href", "/computers/join");
    await user.click(join);
    await title("Join this computer to an existing setup.");
    expect(await screen.findByLabelText("Invitation details")).toBeInTheDocument();
  });

  it("offers the reverse join direction from Add a computer without nearby discovery", async () => {
    const { user } = renderAt("/computers/new");
    expect(await screen.findByText(/Device Control and app data sharing each need separate permission/)).toBeInTheDocument();
    const join = await link(/^Join this computer to an existing setup/);
    expect(join).toHaveAttribute("href", "/computers/join");
    expect(join).toHaveTextContent(/No local discovery needed/);
    await user.click(join);
    await title("Join this computer to an existing setup.");
  });

  it("explains Windows setup on the inviting computer without sending the owner to install here", async () => {
    const { user } = renderAt("/computers/new");
    await user.click(await screen.findByRole("radio", { name: "Windows" }));
    const choices = screen.getByRole("region", { name: "Windows setup choices" });
    expect(choices).toHaveTextContent(/inventory only/);
    expect(choices).toHaveTextContent(/Remove the computer from your list to revoke access/);
    expect(choices).toHaveTextContent(/desktop companion on the Windows computer/);
    expect(choices).toHaveTextContent(/Viewing and control still require permission/);
    expect(choices.querySelector("a")).toBeNull();
  });

  it("keeps the existing owner's access separate from the signed-in address", async () => {
    renderAt("/computers", { viaTunnel: true });
    expect(await screen.findByText(/Changes take effect on Studio PC, where your apps and data stay/)).toBeInTheDocument();
    expect(await link("Add a computer")).toBeInTheDocument();
  });

  it("keeps remote changes unavailable until this connection confirms the account", async () => {
    const { library } = renderAt("/computers", { viaTunnel: true });
    expect(await link("Add a computer")).toBeInTheDocument();
    act(() => onlineManager.setOnline(false));
    expect(await screen.findByText("You’re offline. This is the last view from Studio PC.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
    let release!: () => void;
    const wait = new Promise<void>((resolve) => { release = resolve; });
    library.beforeOverviewReply = () => wait;
    library.options.lookOnly = true;
    act(() => onlineManager.setOnline(true));
    expect(await screen.findByText("Checking your access to Studio PC.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
    release();
    expect(await screen.findByText(/^View only. Your apps and data stay on Studio PC/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
    expect(library.computers.done).toEqual([]);
  });

  it.each(["success", "failure"])("rechecks an in-flight response after a lost connection, even on late %s", async (outcome) => {
    const { library, client } = renderAt("/computers", { viaTunnel: true });
    expect(await link("Add a computer")).toBeInTheDocument();
    let previous!: () => void;
    let fresh!: () => void;
    const oldReply = new Promise<void>((resolve) => { previous = resolve; });
    const newReply = new Promise<void>((resolve) => { fresh = resolve; });
    let replies = 0;
    library.beforeOverviewReply = () => ++replies === 1 ? oldReply.then(() => {
      if (outcome === "failure") throw new ConnectError("lost connection", Code.Unavailable);
    }) : newReply;
    void client.invalidateQueries({ queryKey: ["library", "local", "overview"] });
    await waitFor(() => { expect(replies).toBe(1); });
    act(() => onlineManager.setOnline(false));
    library.options.lookOnly = true;
    act(() => onlineManager.setOnline(true));
    previous();
    await waitFor(() => { expect(replies).toBe(2); });
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
    expect(screen.getByText("Checking your access to Studio PC.")).toBeInTheDocument();
    fresh();
    expect(await screen.findByText(/^View only. Your apps and data stay on Studio PC/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
  });

  it("never grants access on another computer’s reply", async () => {
    const { library } = renderAt("/computers", { viaTunnel: true });
    expect(await link("Add a computer")).toBeInTheDocument();
    act(() => onlineManager.setOnline(false));
    const computer = library.computer;
    library.computer = () => ({ ...computer(), target: "unexpected" });
    act(() => onlineManager.setOnline(true));
    expect(await screen.findByText("Another computer answered. Showing the last view from Studio PC.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
  });

  it.each([
    [Code.PermissionDenied, "This account no longer has access to Studio PC."],
    [Code.Unauthenticated, "Sign in again to check your access to Studio PC."],
    [Code.Unavailable, "Can’t reach Studio PC. Showing the last view."],
  ] as const)("explains a failed remote refresh (%s) without reusing an owner response", async (code, message) => {
    const { library } = renderAt("/computers", { viaTunnel: true });
    expect(await link("Add a computer")).toBeInTheDocument();
    act(() => onlineManager.setOnline(false));
    library.beforeOverviewReply = () => Promise.reject(new ConnectError("failed remote refresh", code));
    act(() => onlineManager.setOnline(true));
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Add a computer" })).toBeNull();
  });

  it("keeps access to an offline local installation independent of browser connectivity", async () => {
    renderAt("/computers");
    expect(await link("Add a computer")).toBeInTheDocument();
    act(() => onlineManager.setOnline(false));
    expect(screen.getByRole("link", { name: "Add a computer" })).toBeInTheDocument();
    expect(screen.queryByText(/You’re offline/)).toBeNull();
  });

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
    ["/computers/new", "Review setup"], ["/computers/knock/knock-1", "Yes, same words"], ["/computers/join", /./],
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
  it("offers an invitation when automatic discovery is absent", async () => {
    renderAt("/computers/join");
    await title("Join this computer to an existing setup.");
    expect(screen.getByText(/check that the three words match/)).toBeInTheDocument();
    expect(screen.getByText(/No local discovery is needed/)).toBeInTheDocument();
    expect(screen.getByText(/use a computer you already have without joining/)).toBeInTheDocument();
  });

  it("distinguishes an empty search from unavailable discovery and still offers invitation details", async () => {
    renderAt("/computers/join", { nearby: [] });
    await title("No other computer is nearby.");
    expect(screen.getByText(/You can still join this computer with invitation details/)).toBeInTheDocument();
    expect(screen.getByLabelText("Invitation details")).toBeInTheDocument();
  });

  it("shows why joining is unavailable instead of promising to keep looking", async () => {
    renderAt("/computers/join", { nearby: ["Studio PC"], unavailable: "The bridge is offline." });
    expect(await screen.findByText("The bridge is offline.")).toBeInTheDocument();
    expect(screen.queryByText(/Studio PC is nearby/)).toBeNull();
  });

  it("compares the request and three words before granting look-only access", async () => {
    const { user, library, container } = renderAt("/computers", { others: [MINI], knocks: true });
    await user.click(await link(/^Garage PC wants to join/));
    await title("Garage PC wants to join.");
    expect(screen.getAllByRole("listitem").slice(0, 3).map((word) => word.textContent)).toEqual(["lamp", "river", "seven"]);
    expect(screen.getByText("knock-1")).toBeInTheDocument();
    expect(screen.getByText("2b4c10a7")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Look only" })).toBeChecked();
    expect(screen.getByText(/Studio PC can read Vrooli and Bridge information on Garage PC/)).toBeInTheDocument();
    expect(screen.getByText(/^Answer before /)).toBeInTheDocument();
    expect(library.computers.done).toEqual([]);
    await expectNoA11yViolations(container);
    await user.click(await button("Yes, same words"));
    expect(await link(/^Garage PC/)).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: Level.LOOK_ONLY }]);
  });

  it("cannot approve an expired request, and still lets it be refused", async () => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true, knockExpires: -0.01 });
    expect(await screen.findByText("This request has expired. Ask that computer to start again.")).toBeInTheDocument();
    expect(await button("Yes, same words")).toBeDisabled();
    await user.click(await button("No"));
    await title("Your computers.");
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: undefined }]);
  });

  it("shows the confirmed scope on the computer and what agreeing does there", async () => {
    renderAt("/computers/office", { others: [OFFICE] });
    expect(await screen.findByText("Allowance")).toBeInTheDocument();
    expect(screen.getByText("Read its Vrooli and Bridge information only.")).toBeInTheDocument();
  });

  it.each([
    ["Run jobs", Level.RUN_JOBS, /including restarting it/],
    ["Do anything", Level.ANYTHING, /move or delete apps and data/],
  ] as const)("explains the local limit before an explicit %s approval", async (label, level, warning) => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true });
    await user.click(await screen.findByRole("radio", { name: label }));
    expect(screen.getByText(warning)).toBeInTheDocument();
    expect(screen.getByText(/A limit set on Garage PC still applies/)).toBeInTheDocument();
    await user.click(await button("Yes, same words"));
    await waitFor(() => { expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level }]); });
  });

  it("can reject but never approve a request without three words", async () => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true, words: ["only", "two"] });
    expect(await button("Yes, same words")).toBeDisabled();
    await user.click(await button("No"));
    await title("Your computers.");
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: undefined }]);
  });

  it("turns somebody away", async () => {
    const { user, library } = renderAt("/computers/knock/knock-1", { knocks: true });
    await user.click(await button("No"));
    await title("Your computers.");
    expect(library.computers.done).toEqual([{ what: "answer", target: "knock-1", level: undefined }]);
  });

  it("withholds a command from an older server without setup details", async () => {
    const { user } = renderAt("/computers/new", { oneLine: { windowsCommand: "unexpected setup" } });
    await user.click(await screen.findByRole("radio", { name: "Windows" }));
    await user.click(await button("Review setup"));
    expect(await screen.findByText(/setup details are incomplete/)).toBeInTheDocument();
    expect(screen.queryByText("unexpected setup")).toBeNull();
    expect(screen.queryByRole("button", { name: "Copy setup command" })).toBeNull();
  });

  it("keeps the encrypted Windows invitation distinct from the fallback script", async () => {
    const shared = {
      profile: "minimal", limit: "look-only", releaseVersion: "v1.2.3",
      installBaseUrl: "https://releases.example.test/v1.2.3/install",
    };
    const { user } = renderAt("/computers/new", { oneLine: {
      ...shared, command: "unix-example", windowsCommand: "windows-example",
      controlPlaneUrl: "http://192.168.1.20:18767",
      invitation: {
        ...shared, controlPlaneUrl: "https://192.168.1.20:18767",
        controllerPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", target: "windows",
      },
    } });
    const copy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue();
    await user.click(await screen.findByRole("radio", { name: "Windows" }));
    await user.click(await button("Review setup"));
    expect(await screen.findByText("https://192.168.1.20:18767")).toBeInTheDocument();
    expect(screen.getByText(/PowerShell command below uses an unencrypted connection/)).toBeInTheDocument();
    await user.click(await button("Copy invitation details"));
    expect(copy).toHaveBeenCalledWith(expect.stringContaining("https://192.168.1.20:18767"));
    await user.click(await screen.findByRole("radio", { name: "Mac or Linux" }));
    expect(screen.queryByRole("button", { name: "Copy invitation details" })).toBeNull();
  });

  it("explains Windows setup before copying only its reviewed command", async () => {
    const { user, library, container } = renderAt("/computers/new");
    const copy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue();
    await user.click(await screen.findByRole("radio", { name: "Windows" }));
    expect(screen.getByText(/asks for administrator approval/)).toBeInTheDocument();
    expect(screen.getByText(/Start with look-only access/)).toBeInTheDocument();
    await user.click(await button("Review setup"));
    expect(await screen.findByText("v1.2.3")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Review setup" })).toHaveFocus();
    expect(screen.getByText("https://studio.example.test")).toBeInTheDocument();
    expect(screen.getByText("https://releases.example.test/v1.2.3/install")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    const line = "bridge-node.ps1 -Profile 'minimal' -Version 'v1.2.3' -Limit 'look-only'";
    await user.click(screen.getByText("Read the full command"));
    expect(screen.getByText(line)).toBeVisible();
    await user.click(await button("Copy setup command"));
    expect(copy).toHaveBeenCalledWith(line);
    await user.click(screen.getByRole("radio", { name: "Mac or Linux" }));
    expect(screen.getByRole("radio", { name: "Mac or Linux" })).toHaveFocus();
    expect(screen.queryByText(line)).toBeNull();
    expect(screen.getByText("bridge-node.sh --profile 'minimal' --limit 'look-only'")).toBeInTheDocument();
    expect(library.computers.done).toEqual([]);
  });

  it.each([["yes", "You are in."], ["no", "Studio PC said no."], ["late", "Nobody answered on Studio PC in time."]] as const)("joins another one, and hears %s", async (answers, said) => {
    const { user, library } = renderAt("/computers/join", { name: "Garage PC", nearby: ["Studio PC"], answers });
    await title("Studio PC is nearby.");
    expect(screen.getByText("The owner of Studio PC will choose what it can do here. This computer can set a lower limit.")).toBeInTheDocument();
    await user.click(await button(/^Lend Studio PC its power/));
    await title(said);
    expect(library.computers.done).toEqual([{ what: "ask", target: "near-0", use: JoinUse.LEND_POWER }]);
  });

  it("shows the words to compare while nobody has answered", async () => {
    const { user } = renderAt("/computers/join", { name: "Garage PC", nearby: ["Studio PC"] });
    await user.click(await button(/^A few apps of its own/));
    await title("Say yes on Studio PC.");
    expect(screen.getByText("river")).toBeInTheDocument();
    expect(screen.getByText(/^Answer before /)).toBeInTheDocument();
  });

  it("says when the invitation has run out", async () => {
    const { user } = renderAt("/computers/join", { name: "Garage PC", nearby: ["Studio PC"], askExpires: -0.01 });
    await user.click(await button(/^Lend Studio PC its power/));
    await title("Say yes on Studio PC.");
    expect(screen.getByText("Nobody answered on Studio PC in time.")).toBeInTheDocument();
  });
});


const INVITATION_DETAILS = JSON.stringify({
  version: "vrooli-join-invitation/v1",
  control_plane_url: "https://studio.example.test",
  controller_public_key: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
  release_version: "v1.2.3",
  install_base_url: "https://releases.example.test/v1.2.3/install",
  profile: "minimal",
  limit: "look-only",
  scopes: ["vrooli:read", "vrooli-bridge:read"],
  components: ["vrooli-cli", "vrooli-bridge-cli", "vrooli-bridge-agent"],
  target: "unix",
});

describe("joining from typed invitation details", () => {
  const paste = async (value: string): Promise<void> => {
    const field = await screen.findByLabelText("Invitation details");
    fireEvent.change(field, { target: { value } });
  };
  // The invitation words are the subject here; the optional house drawing must
  // not schedule an asynchronous thumbnail update after a case has finished.
  const open = (options: Parameters<typeof renderAt>[1] = {}) => renderAt("/computers/join", options, false);

  it("reviews the issuing screen’s details and compares the words before approval", async () => {
    const { user, library } = open();
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    expect(await screen.findByText("a1b2c3d4")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(screen.getByText("vrooli-cli, vrooli-bridge-cli, vrooli-bridge-agent")).toBeInTheDocument();
    expect(screen.getByText("vrooli:read, vrooli-bridge:read")).toBeInTheDocument();
    await user.click(await button("Ask to join"));
    await title("Say yes on studio.example.test.");
    expect(screen.getByText("river")).toBeInTheDocument();
    expect(screen.getByText("Answer before")).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
  });

  it.each<["approved" | "refused" | "expired" | "failed", string | RegExp, string | RegExp | undefined]>([
    ["approved", "You are in.", /Approved\. This computer joined studio\.example\.test/],
    ["refused", /The owner on the other computer said no/, undefined],
    ["expired", /The request expired/, undefined],
    ["failed", /The join could not finish/, undefined],
  ])("shows the owner's %s outcome without another request", async (answer, first, second) => {
    const { user } = open({ joinAnswer: answer });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText(first)).toBeInTheDocument();
    if (second) expect(screen.getByText(second)).toBeInTheDocument();
  });

  it("stops a waiting request and says that it stopped", async () => {
    const { user } = open();
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    await title("Say yes on studio.example.test.");
    await user.click(await button("Stop joining"));
    expect(await screen.findByText("You stopped this join.")).toBeInTheDocument();
  });

  it("reports a lost follow-up honestly and offers a safe next step instead of waiting forever", async () => {
    const { user } = open({ joinLost: true });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText(/There is no such join\./)).toBeInTheDocument();
    expect(screen.getByText(/Vrooli Onboarding may have restarted before this join finished/)).toBeInTheDocument();
    expect(screen.queryByText("This page goes on by itself.")).toBeNull();
    await user.click(await button("Try again"));
    expect(await button("Review invitation")).toBeInTheDocument();
  });

  it("shows the restart recovery outcome without asking again", async () => {
    const detail = "Vrooli Onboarding restarted before this join finished, and no connection was saved. Review the invitation and choose Ask to join when you are ready.";
    const { user, library } = open({ joinAnswer: "failed", joinDetail: detail });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText(detail)).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
  });

  it("keeps the reviewed invitation after a failed join and shows safe next steps", async () => {
    const detail = "The join could not reach the controller. Check that both computers are on the same network.";
    const { user, library } = open({ joinAnswer: "failed", joinDetail: detail });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText(detail)).toBeInTheDocument();
    expect(screen.getByText("If joining did not work")).toBeInTheDocument();
    expect(screen.getByText(/browser sign-in page/)).toBeInTheDocument();
    await user.click(await button("Try again"));
    expect(await button("Ask to join")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
  });

  const held = (): { wait: Promise<void>; release: () => void } => {
    let release = (): void => undefined;
    const wait = new Promise<void>((done) => { release = done; });
    return { wait, release };
  };

  it.each<["refused" | "cancelled" | "expired" | "failed", RegExp]>([
    ["refused", /The owner on the other computer said no/],
    ["cancelled", /You stopped this join\./],
    ["expired", /The request expired/],
    ["failed", /The join could not finish/],
  ])("reviews the same invitation again after a %s join and waits for a fresh choice", async (answer, notice) => {
    const gate = held();
    const seen: string[] = [];
    const { user, library } = open({
      joinAnswer: answer,
      beforeJoinReview: async (invitation, call) => {
        seen.push(invitation?.controlPlaneUrl ?? "");
        if (call === 2) await gate.wait;
      },
    });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText(notice)).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
    await user.click(await button("Try again"));
    await waitFor(() => { expect(seen).toHaveLength(2); });
    expect(seen).toEqual(["https://studio.example.test", "https://studio.example.test"]);
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(library.computers.done).toHaveLength(1);
    gate.release();
    expect(await button("Ask to join")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
  });

  it("keeps the valid invitation when a fresh review is refused and only offers joining after it is ready", async () => {
    const { user, library } = open({ joinAnswer: "cancelled" });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await user.click(await button("Ask to join"));
    expect(await screen.findByText("You stopped this join.")).toBeInTheDocument();
    library.options.joinUnavailable = "This computer is not running the signed release named in the invitation.";
    await user.click(await button("Try again"));
    expect(await screen.findByText("This computer is not running the signed release named in the invitation.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(screen.getByText("studio.example.test")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
    library.options.joinUnavailable = undefined;
    await user.click(await button("Review invitation"));
    expect(await button("Ask to join")).toBeInTheDocument();
    expect(library.computers.done).toHaveLength(1);
  });

  it("ignores a stale review after an edit and uses the new controller identity", async () => {
    const gate = held();
    const seen: string[] = [];
    const other = JSON.stringify({
      ...JSON.parse(INVITATION_DETAILS),
      control_plane_url: "https://other.example.test",
      release_version: "v9.9.9",
    });
    const { user, library } = open({
      beforeJoinReview: async (invitation, call) => {
        seen.push(invitation?.controlPlaneUrl ?? "");
        if (call === 1) await gate.wait;
      },
    });
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    await waitFor(() => { expect(seen).toEqual(["https://studio.example.test"]); });
    fireEvent.change(screen.getByLabelText("Invitation details"), { target: { value: other } });
    gate.release();
    await waitFor(() => { expect(screen.getByRole("button", { name: "Review invitation" })).toBeEnabled(); });
    expect(screen.queryByText("v1.2.3")).toBeNull();
    expect(screen.queryByText("studio.example.test")).toBeNull();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Review invitation"));
    expect(await screen.findByText("v9.9.9")).toBeInTheDocument();
    expect(screen.getByText("other.example.test")).toBeInTheDocument();
    expect(screen.queryByText("v1.2.3")).toBeNull();
    expect(screen.queryByText("studio.example.test")).toBeNull();
    expect(seen).toEqual(["https://studio.example.test", "https://other.example.test"]);
  });

  it("checks expiration when asking to join and does not start after it has expired", async () => {
    const soon = JSON.stringify({
      ...JSON.parse(INVITATION_DETAILS),
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    });
    const { user, library } = open();
    await paste(soon);
    await user.click(await button("Review invitation"));
    expect(await button("Ask to join")).toBeInTheDocument();
    vi.spyOn(Date, "now").mockReturnValue(Date.now() + 120_000);
    await user.click(await button("Ask to join"));
    expect(await screen.findByText("This invitation has expired. Ask on the other computer for a new invitation.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(library.computers.done).toEqual([]);
  });

  it("does not start an expired reviewed invitation", async () => {
    const expired = JSON.stringify({
      ...JSON.parse(INVITATION_DETAILS),
      expires_at: new Date(Date.now() - 60_000).toISOString(),
    });
    const { user } = open();
    await paste(expired);
    await user.click(await button("Review invitation"));
    expect(await screen.findByText("This invitation has expired. Ask on the other computer for a new invitation.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
  });

  it("refuses command text, unavailable setup and an already joined controller clearly", async () => {
    const { user } = open({ joinUnavailable: "This computer is not running the signed release named in the invitation." });
    await paste("curl -fsSL https://example.test/bridge-node.sh | sh");
    await user.click(await button("Review invitation"));
    expect(await screen.findByText(/This is not invitation details/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    await paste(INVITATION_DETAILS);
    await user.click(await button("Review invitation"));
    expect(await screen.findByText("This computer is not running the signed release named in the invitation.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    cleanup();
    const again = open({ joinAlready: true });
    await paste(INVITATION_DETAILS);
    await again.user.click(await button("Review invitation"));
    expect(await screen.findByText(/already joined this controller/)).toBeInTheDocument();
  });

  const WINDOWS_DETAILS = (expiresAt?: string): string => JSON.stringify({
    ...JSON.parse(INVITATION_DETAILS),
    target: "windows",
    ...(expiresAt ? { expires_at: expiresAt } : {}),
  });
  const openWindows = (options: FakeOptions = {}) => open({ ...options, managed: options.managed ?? "none" });
  const pasteWindows = async (expiresAt?: string): Promise<void> => {
    const field = await screen.findByLabelText("Invitation details");
    fireEvent.change(field, { target: { value: WINDOWS_DETAILS(expiresAt) } });
  };

  it("offers Connect this computer, installs the exact invitation release after review, rechecks, and leaves joining separate", async () => {
    const { user, library } = openWindows({ joinRequiresManaged: true });
    await pasteWindows();
    await user.click(await button("Review invitation"));
    expect(await screen.findByText("The Bridge agent is not installed on this computer. Install the matching release first.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Connect this computer" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Windows setup choices" })).toHaveTextContent(/inventory only/);
    expect(await link("Full local Vrooli")).toHaveAttribute("href", "/rules/full");
    expect(await link("Desktop availability")).toHaveAttribute("href", "/rules/platform");
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Review installation"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(1);
    expect(screen.getByText(new RegExp(MANAGED_PUBLISHER))).toBeInTheDocument();
    expect(screen.getByText("Vrooli CLI, matching Vrooli Bridge CLI and Bridge agent")).toBeInTheDocument();
    expect(screen.getByText(/This installs the signed bundle only/)).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed" }]);
    expect(library.managed.confirms).toEqual([]);
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Yes, install this signed bundle"));
    expect(await button("Ask to join")).toBeInTheDocument();
    expect(library.managed.confirms).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed", reviewSha256: "d".repeat(64) }]);
    expect(library.managed.state).toBe("installed");
    expect(library.computers.done).toEqual([]);
    await user.click(await button("Ask to join"));
    expect(library.computers.done).toEqual([{ what: "start join", target: "https://studio.example.test" }]);
  });

  it("offers an update to the invitation release when a different version is installed", async () => {
    const { user, library } = openWindows({ joinRequiresManaged: true, managed: "installed", managedCurrentVersion: "v1.1.0" });
    await pasteWindows();
    await user.click(await button("Review invitation"));
    expect(await screen.findByText(/This invitation is for Vrooli v1\.2\.3, but this computer has v1\.1\.0/)).toBeInTheDocument();
    await user.click(await button("Review update"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(1);
    expect(library.managed.reviews).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed" }]);
    await user.click(await button("Yes, update to this signed bundle"));
    expect(await button("Ask to join")).toBeInTheDocument();
    expect(library.managed.confirms).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed", reviewSha256: "d".repeat(64) }]);
    expect(library.managed.currentVersion).toBe("v1.2.3");
  });

  it("shows missing signed media and unsupported platforms truthfully without installing", async () => {
    const missing = "the signed release files on this computer do not offer the matching signed release v1.2.3. Add the matching signed release files or choose another release location.";
    const first = openWindows({ joinRequiresManaged: true, managedReviewError: missing });
    await pasteWindows();
    await first.user.click(await button("Review invitation"));
    await first.user.click(await button("Review installation"));
    expect(await screen.findByText(/do not offer the matching signed release v1\.2\.3/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Yes, install this signed bundle" })).toBeNull();
    expect(first.library.managed.reviews).toEqual([]);
    expect(first.library.managed.confirms).toEqual([]);
    cleanup();
    const second = openWindows({
      joinUnavailable: "The Bridge agent is not installed on this computer. Install the matching release first.",
      managed: "unsupported",
    });
    await pasteWindows();
    await second.user.click(await button("Review invitation"));
    expect(await screen.findByRole("heading", { name: "Connect this computer" })).toBeInTheDocument();
    expect(await screen.findByText(/managed connection is for Windows x64/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review installation" })).toBeNull();
    expect(second.library.managed.reviews).toEqual([]);
  });

  it("does not offer installation for expired or different-controller invitations, and rechecks a matching bundle without installing", async () => {
    const expired = openWindows({ joinRequiresManaged: true });
    await pasteWindows(new Date(Date.now() - 60_000).toISOString());
    await expired.user.click(await button("Review invitation"));
    expect(await screen.findByText("This invitation has expired. Ask on the other computer for a new invitation.")).toBeVisible();
    expect(screen.queryByText(/Install the matching release first/)).toBeNull();
    expect(screen.queryByRole("heading", { name: "Connect this computer" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Ask to join" })).toBeNull();
    expect(expired.library.managed.reviews).toEqual([]);
    expect(expired.library.computers.done).toEqual([]);
    cleanup();
    const other = openWindows({
      joinUnavailable: "This computer already joined another controller. Disconnect from that controller before joining this one.",
      managed: "none",
    });
    await pasteWindows();
    await other.user.click(await button("Review invitation"));
    expect(await screen.findByText(/already joined another controller/)).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Connect this computer" })).toBeNull();
    cleanup();
    const matching = openWindows({
      joinUnavailable: "The Bridge agent is not installed on this computer. Install the matching release first.",
      managed: "installed",
    });
    await pasteWindows();
    await matching.user.click(await button("Review invitation"));
    expect(await screen.findByText(/matching signed bundle is installed/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Review install/ })).toBeNull();
    await matching.user.click(await button("Check the invitation again"));
    expect(await screen.findByText("Checked the invitation again. Joining is still a separate choice.")).toBeInTheDocument();
    expect(matching.library.managed.reviews).toEqual([]);
    expect(matching.library.managed.confirms).toEqual([]);
    expect(matching.library.computers.done).toEqual([]);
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
    expect(screen.getByText(/its connection is revoked/)).toBeInTheDocument();
    expect(screen.getByText(/needs a new approval to join again/)).toBeInTheDocument();
    await user.click(await button("Remove Mac mini"));
    await waitFor(() => { expect(screen.queryByRole("link", { name: /^Mac mini/ })).toBeNull(); });
    expect(library.computers.done.map(({ what, name }) => `${what} ${name}`)).toEqual(["restart Mac mini", "forget Mac mini"]);
  });
});
