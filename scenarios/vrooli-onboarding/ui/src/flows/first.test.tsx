import { assert } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { act } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { Availability, ChangeKind, ChangeSchema, EligibilitySchema, Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

type Rendered = ReturnType<typeof renderAt>;
const want = (name: RegExp) => screen.findByRole("button", { name });

async function pick({ user }: Rendered, ...names: RegExp[]): Promise<void> {
  for (const name of names) await user.click(await want(name));
}

describe("the first ten minutes", () => {
  it("names a verified offline task first and puts the hardware behind a disclosure", async () => {
    const library = new FakeLibrary({ apps: 0 });
    const nooch = library.apps.get("nooch");
    assert(nooch, "Missing nooch fixture");
    library.apps.clear();
    nooch.eligibility = create(EligibilitySchema, { nativeVerified: true, included: true, state: Availability.NEEDS_APPROVAL });
    nooch.downloadBytes = 0n;
    library.apps.set(nooch.id, nooch);
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true });
    const { user, container } = renderAt("/welcome/look", library);
    await title("Start with an offline app.");
    expect(screen.getByText("Plan dinners and the shopping with Nooch. The app is included.")).toBeVisible();
    expect(screen.getByText("Computer details").closest("details")).not.toHaveAttribute("open");
    expect(screen.queryByText(/Plenty of room/)).toBeNull();
    await expectNoA11yViolations(container);
    await user.click(await link("Choose a task"));
    const choice = await want(/^Plan dinners/);
    expect(choice).toHaveTextContent("No download");
    await user.click(choice);
    await user.click(screen.getByText("What do the other tasks need?"));
    await user.click(screen.getByText("Make pictures offline"));
    await user.click(await button("Leave this out · Make pictures offline"));
    expect(screen.getByText("Left out of setup. Nothing will download for this task.")).toBeVisible();
    expect(screen.getByText("Make pictures offline")).toHaveFocus();
    expect(choice).toHaveAttribute("aria-pressed", "true");
  });

  it("shows the same owner-approved private-folder refusal on the task review as an app Add", async () => {
    const library = new FakeLibrary({ apps: 0 });
    const nooch = library.apps.get("nooch");
    assert(nooch, "Missing nooch fixture");
    library.apps.clear();
    nooch.eligibility = create(EligibilitySchema, { nativeVerified: true, included: true, state: Availability.NEEDS_APPROVAL });
    nooch.downloadBytes = 0n;
    library.apps.set(nooch.id, nooch);
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true });
    const safe = "Vrooli could not verify private access to this app’s folders. Check the account and folder permissions, then try again.";
    vi.spyOn(library, "plan").mockReturnValue({ changes: [], warnings: [], blockers: [safe], lifts: [] });
    const { user } = renderAt("/welcome/look", library);
    await user.click(await link("Choose a task"));
    await user.click(await want(/^Plan dinners/));
    await user.click(await button("Review setup"));
    expect(await title("Setup needs attention")).toBeInTheDocument();
    expect(await screen.findByText(safe)).toBeVisible();
    expect(screen.queryByText("No answer.")).toBeNull();
    expect(await button("Check again")).toBeEnabled();
    expect(library.granted).toEqual([]);
  });

  it("leaves a real unknown plan failure as unavailable instead of inventing a refusal", async () => {
    const library = new FakeLibrary({ apps: 0 });
    const nooch = library.apps.get("nooch");
    assert(nooch, "Missing nooch fixture");
    library.apps.clear();
    nooch.eligibility = create(EligibilitySchema, { nativeVerified: true, included: true, state: Availability.NEEDS_APPROVAL });
    nooch.downloadBytes = 0n;
    library.apps.set(nooch.id, nooch);
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true });
    vi.spyOn(library, "plan").mockImplementation(() => { throw new ConnectError("App check failed.", Code.Internal); });
    const { user } = renderAt("/welcome/look", library);
    await user.click(await link("Choose a task"));
    await user.click(await want(/^Plan dinners/));
    await user.click(await button("Review setup"));
    expect(await title("No answer.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.queryByText(/private access/)).toBeNull();
    expect(library.granted).toEqual([]);
  });

  it("explains a fresh download with no matching apps and lets the person recheck", async () => {
    const library = new FakeLibrary({ apps: 0, offline: true });
    const pan = library.apps.get("pan");
    assert(pan, "Missing pan fixture");
    library.apps.clear();
    const { user, container } = renderAt("/welcome/want", library);
    await title("No suggestions are available yet.");
    expect(screen.queryByRole("button", { name: "Next" })).toBeNull();
    expect(screen.queryByText(/Pick at least one/)).toBeNull();
    await user.click(screen.getByText("Why can’t I choose these apps?"));
    expect(screen.getByText("Type by talking").parentElement).toHaveTextContent("The app for this is not on this computer.");
    await expectNoA11yViolations(container);
    library.apps.set("pan", pan);
    await user.click(await button("Check again"));
    await title("What do you want from it?");
    expect(library.refreshes).toBe(1);
    await user.click(await want(/^Type by talking/));
    expect(await button("Next")).toBeEnabled();
    expect(library.granted).toEqual([]);
  });

  it("does not claim that all apps are installed when the list is empty", async () => {
    const library = new FakeLibrary({ apps: 0, offline: true });
    library.apps.clear();
    const { user } = renderAt("/welcome/want", library);
    await user.click(await link("See all apps"));
    expect(await screen.findByText("There are no apps to add right now.")).toBeVisible();
    expect(library.granted).toEqual([]);
  });

  it("keeps a failed packaged list distinct from a verified empty list", async () => {
    const library = new FakeLibrary({ apps: 0, offline: true });
    library.apps.clear();
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, refusedReason: "Repair the missing app list." });
    const { container } = renderAt("/apps/more", library);
    expect(await screen.findByText("Repair the missing app list.")).toBeVisible();
    expect(screen.queryByText("There are no apps to add right now.")).toBeNull();
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
    await expectNoA11yViolations(container);
    expect(library.granted).toEqual([]);
  });

  it("checks the signed list once on retry while keeping the search", async () => {
    const library = new FakeLibrary({ apps: 0, offline: true });
    library.apps.clear();
    const unavailable = vi.spyOn(library, "site").mockReturnValue({ desktop: true, canRefresh: true });
    const { user } = renderAt("/apps/more", library);
    expect(await screen.findByText(/couldn’t check the app list/)).toBeVisible();
    const search = screen.getByRole("searchbox");
    await user.type(search, "paper");
    expect(library.refreshes).toBe(0);
    unavailable.mockRestore();
    await user.click(await button("Check again"));
    expect(await screen.findByText(/Nothing by that name/)).toBeVisible();
    expect(search).toHaveValue("paper");
    expect(library.refreshes).toBe(1);
  });

  it("go from the front door to a house in four presses", async () => {
    const view = renderAt("/", { apps: 0 });
    const { user, library, container } = view;
    await title("Put this computer to work.");
    // Nothing to walk to yet.
    expect(screen.queryByRole("navigation")).toBeNull();
    await user.click(await link("Look around"));
    await title("Your computer at a glance.");
    expect(screen.getByText("64 GB of memory, 48 GB free now")).toBeInTheDocument();
    expect(screen.getByText("We could not see whether Vrooli keeps apps on.")).toBeInTheDocument();
    await user.click(await link("Choose what moves in"));
    await title("What do you want from it?");
    expect(await button("Next")).toBeDisabled();
    await pick(view, /^Type by talking/);
    expect(screen.getByText("A cabin. Apps sleep when you’re done with them.")).toBeInTheDocument();
    await pick(view, /^Fix my code/);
    expect(screen.getByText("A house. It stays on, so Aquila can work without you.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(await button("Next"));
    expect((await title(/^Aquila and Pan move in\. Vrooli\s*stays on\s*\./)).textContent).toContain("on Sundays at 04:00");
    await expectNoA11yViolations(container);
    // Looking and choosing changed nothing.
    expect(library.granted).toEqual([]);
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Moved in.");
    expect(library.apps.get("aquila")?.mode).toBe(Mode.ALWAYS_ON);
    expect(library.apps.get("pan")?.mode).toBe(Mode.WHEN_NEEDED);
    await user.click(await link("Give Aquila its first job"));
    await title(/^Run the tests in\s*acme-shop/);
  });

  it("puts a changed rule in the same yes", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, library } = view;
    await pick(view, /^Plan my day/);
    await user.click(await button("Next"));
    await title(/^Day Plan moves in\./);
    await user.click(await button("on Sundays at 04:00"));
    await user.click(await screen.findByRole("menuitemradio", { name: /Every night at 04:00/ }));
    expect(await button("every night at 04:00")).toBeInTheDocument();
    expect(library.rules.value("updates")).toBe("sundays");
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Moved in.");
    expect(library.rules.value("updates")).toBe("nightly");
  });

  it("surfaces a plan that only got older, then takes a fresh yes", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, library } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    library.forgetPlans();
    await user.click(await button("Move in"));
    expect(await screen.findByText("That did not work. That plan is too old")).toBeInTheDocument();
    expect(library.granted).toEqual([]);
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Moved in.");
  });

  it("requires a fresh review when checking the plan again fails", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, client, library } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    const failed = vi.spyOn(library, "plan").mockImplementation(() => { throw new ConnectError("Review offline", Code.Unavailable); });
    await act(() => client.refetchQueries({ queryKey: ["library", "local", "setup plan"] }));
    expect(await screen.findByText(/Review offline/)).toBeVisible();
    expect(screen.queryByRole("button", { name: "Move in" })).toBeNull();
    expect(library.granted).toEqual([]);
    failed.mockRestore();
    await user.click(await button("Try again"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    expect(library.granted).toEqual([]);
  });

  it("does not continue with a partial selection after an offer disappears", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, client, library } = view;
    await pick(view, /^Type by talking/, /^Plan my day/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    library.apps.delete("pan");
    await act(() => client.refetchQueries({ queryKey: ["library", "local", "wants"] }));
    expect(await title("Your selection is no longer available.")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Move in" })).toBeNull();
    expect(await link("Choose a task")).toBeVisible();
    expect(library.granted).toEqual([]);
  });

  it("says when the plan is another one now, and takes the yes only after that", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, library } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    const pan = library.apps.get("pan");
    if (pan) pan.name = "Pan the second";
    library.forgetPlans();
    await user.click(await button("Move in"));
    expect(await screen.findByText("This changed while you were reading.")).toBeInTheDocument();
    expect(library.granted).toEqual([]);
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Moved in.");
  });

  it("says why something cannot be picked, when it is touched", async () => {
    const { user } = renderAt("/welcome/want", { apps: 0 });
    const offline = await button(/^Make pictures offline/);
    expect(offline).toHaveAccessibleName(/Why not/);
    expect(offline).toHaveAttribute("aria-expanded", "false");
    offline.focus();
    await user.keyboard("{Enter}");
    expect(offline).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("Make pictures offline", { selector: ".need b" }).parentElement).toHaveTextContent("The app for this is not on this computer.");
    expect(await button("Next")).toBeDisabled();
    await user.click(offline);
    expect(offline).toHaveAttribute("aria-expanded", "false");
  });

  it("explains why it stays on, and leads back to the choice", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user } = view;
    await pick(view, /^Fix my code/);
    await user.click(await button("Next"));
    await user.click(await button("stays on"));
    expect(await screen.findByText("Aquila works while nobody looks")).toBeInTheDocument();
    await user.click(await screen.findByRole("menuitemradio", { name: /^Only when I open it/ }));
    await title("What do you want from it?");
  });

  it("says once that it stays on", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    await pick(view, /^Fix my code/);
    await view.user.click(await button("Next"));
    expect((await title(/^Aquila moves in\./)).textContent.match(/stays on/g)).toHaveLength(1);
    expect(screen.getByText(/What stays as it is:/).textContent).not.toContain("stays on");
  });

  it("does not promise zero downloads when a required part has no size yet", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const plan = view.library.plan.bind(view.library);
    vi.spyOn(view.library, "plan").mockImplementation((wishes) => {
      const result = plan(wishes);
      result.changes.unshift(create(ChangeSchema, {
        id: "part", kind: ChangeKind.INSTALL_PART, subjectName: "Records", sentence: "Records is added.",
      }));
      return result;
    });
    await pick(view, /^Fix my code/);
    await view.user.click(await button("Next"));
    await title(/^Aquila moves in/);
    expect(await screen.findByText(/Vrooli may need to download/)).toBeInTheDocument();
    expect(screen.queryByText(/Nothing to download/)).toBeNull();
  });

  const PAID = { id: "one", name: "Claude Code", cost: "Uses the plan you already pay for." };
  const METERED = { id: "two", name: "OpenCode", cost: "You pay OpenRouter for what it uses.", costsExtra: true };
  it.each([
    ["nobody works here", [], true],
    ["its plan is paid for", [PAID], true],
    ["one adds to a bill", [PAID, METERED], false],
    ["the one that would can't work", [PAID, { ...METERED, missing: "It needs a key from OpenRouter." }], true],
  ])("says whether there is nothing to pay: %s", async (_when, agents, free) => {
    const view = renderAt("/welcome/want", { apps: 0, agents });
    await pick(view, /^Type by talking/);
    await view.user.click(await button("Next"));
    const note = await screen.findByText(/^(Downloads about|Nothing to download)/);
    expect(note.textContent.includes("Nothing to pay.")).toBe(free);
  });

  it("keeps what this plan does not change out of the question", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    const asked = (await title(/^Pan moves in\./)).textContent;
    expect(asked).toMatch(/Apps sleep when they’re no longer needed\. My apps are updated/);
    // Nobody can change who gets in here, so it is told in plain words. It is still asked about on the first day.
    expect(asked).toMatch(/Vrooli is set up for personal use\.$/);
    expect(asked).not.toContain("office shelf");
    // Who does a job is asked on the page of the job.
    expect(asked).not.toContain("Jobs are done by");
    const rest = screen.getByText(/What stays as it is:/).textContent;
    expect(rest).toContain("office shelf");
    expect(rest).not.toContain("get in");
    // What was picked decides whether Vrooli stays on. The old answer would say something else.
    expect(rest).not.toContain("stays on");
  });

  it("can be undone on the page that says how it went", async () => {
    const { user, library } = renderAt("/app/chimesail");
    await user.click(await button("Add Chimesail"));
    await title("Moved in.");
    expect(screen.queryByText("Chimesail moved in.")).toBeNull();
    await user.click(await button("Undo"));
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.granted.at(-1)?.wish.case).toBe("removeApp"); });
  });

  it("keeps one that is stuck apart from the others", async () => {
    const view = renderAt("/welcome/want", { apps: 0, stuck: ["pan"] });
    const { user } = view;
    await pick(view, /^Type by talking/, /^Fix my code/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Pan is stuck.");
    expect(screen.getByText("The others work.")).toBeInTheDocument();
    expect(await link("Go on without Pan")).toBeInTheDocument();
  });

  it("does not lose its picks on the way back", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await title(/^Pan moves in\./);
    await user.click(await link("‹ Back"));
    expect(await want(/^Type by talking/)).toHaveAttribute("aria-pressed", "true");
  });

  it("goes on where it was when somebody closed the window", async () => {
    const { user } = renderAt("/", { interrupted: true, stepsPerLook: 0 });
    await title("One thing for you.");
    expect(screen.queryByText("All quiet.")).toBeNull();
    await user.click(await link(/^Something was not finished/));
    await title("Working on it.");
  });

  it("counts what was not finished with the other things that need a person", async () => {
    renderAt("/", { interrupted: true, stepsPerLook: 0, trouble: true });
    expect(await link(/^Something was not finished/)).toBeInTheDocument();
    await title(/^[2-9] things for you\.$/);
  });

  it("does not offer setting up where a person may only look", async () => {
    renderAt("/", { apps: 0, lookOnly: true });
    await title("An empty house.");
  });

  it("says once, before anything is pressed, how somebody who may only look goes on", async () => {
    for (const address of ["/", "/apps", "/computers", "/computer"]) {
      const { container } = renderAt(address, { lookOnly: true });
      expect(await screen.findAllByText("You may only look here. To change something, open Cepheus on the computer itself or through your own address.")).toHaveLength(1);
      await expectNoA11yViolations(container);
      cleanup();
    }
  });

  it("says nothing of looking only to somebody who may change things", async () => {
    renderAt("/");
    await title(/./);
    await waitFor(() => { expect(document.title).toContain("Cepheus"); });
    expect(screen.queryByText(/only look/)).toBeNull();
  });

  it("gives one sleeping app a cabin, and a way to grow", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, library } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    await user.click(await button("Move in"));
    await title("Moved in.");
    await user.click(await link("Go home"));
    await title("Pan, on its own.");
    await user.click(await button(/^Let it stay on/));
    await title("All quiet.");
    expect(library.apps.get("pan")?.mode).toBe(Mode.ALWAYS_ON);
  });
});

describe("a ready-made job", () => {
  it("works on a copy, shows each file, and is kept only after a yes", async () => {
    const { user, library, container } = renderAt("/app/aquila");
    await user.click(await link(/^Give Aquila a job/));
    await title(/^Run the tests in\s*acme-shop\s*and\s*fix what fails\s*\.\s*Claude Code\s*does the work\./);
    await user.click(await button("acme-shop"));
    await user.click(await screen.findByRole("menuitemradio", { name: /Letters/ }));
    await user.click(await button("Start"));
    await title("3 broke. 3 fixed.");
    expect(library.jobs.asked).toEqual([{ project: "/home/me/letters", what: "fix", who: "one", ask: "show" }]);
    expect(screen.getByText("4 minutes. Nothing is saved yet.")).toBeInTheDocument();
    await user.click(screen.getByText("cart/total.ts"));
    expect(container.textContent).toContain("round2(sum");
    await expectNoA11yViolations(container);
    await user.click(await button("Keep the fixes"));
    await title("Same again every night?");
    expect([...library.jobs.runs.values()][0]?.canUndo).toBe(true);
    await user.click(await button("Yes, do that"));
    await title("All quiet.");
    expect(library.jobs.repeats[0]).toMatchObject({ at: "02:00", days: [], on: true });
    await user.click(await button("Undo"));
    await waitFor(() => { expect(library.jobs.repeats).toEqual([]); });
  });

  it("does not promise a repeat when its copy is not ready", async () => {
    const { user, library, client } = renderAt("/app/aquila/job", { job: "nothing" });
    await user.click(await button("Start"));
    await title("All 214 tests pass.");
    library.jobs.repeatUnavailable = true;
    await act(() => client.invalidateQueries());
    await user.click(await link("Same again every night"));
    await title("Not ready to repeat yet.");
    expect(screen.getByText("The app that makes safe copies does not answer. Start it, then try again.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Yes, do that" })).toBeNull();
    expect(await link("Try again")).toBeInTheDocument();
    expect(library.jobs.repeats).toHaveLength(0);
  });

  it("can be thrown away", async () => {
    const { user } = renderAt("/app/aquila/job");
    await user.click(await button("Start"));
    await user.click(await button("Throw away"));
    await title("Thrown away.");
  });

  it("waits for confirmation before saying a copy was discarded", async () => {
    const { user, library } = renderAt("/app/aquila/job", { yesElsewhere: true });
    await user.click(await button("Start"));
    await user.click(await button("Throw away"));
    expect(await link("http://localhost:9/runs/7")).toBeInTheDocument();
    expect(screen.queryByText("Thrown away.")).toBeNull();
    library.jobs.answeredThere();
    expect(await screen.findByRole("heading", { name: "Thrown away." }, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.queryByText(/localhost:9/)).toBeNull();
  });

  it.each(["legacy", "changed"] as const)("offers a new review for a %s patch", async (job) => {
    const { user } = renderAt("/app/aquila/job", { job });
    await user.click(await button("Start"));
    await title("3 broke. 3 fixed.");
    if (job === "changed") await user.click(await button("Keep the fixes"));
    expect(await screen.findByText(/older review|copy changed/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Keep the fixes" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Throw away" })).toBeNull();
    expect(screen.queryByText(/goes on by itself/)).toBeNull();
    await user.click(await link("Try again"));
    await title(/^Run the tests/);
  });

  it("can be stopped", async () => {
    const { user } = renderAt("/app/aquila/job", { linesPerLook: 0 });
    await user.click(await button("Start"));
    await title("It has started.");
    await user.click(await button("Stop"));
    await title("Stopped.");
    expect(screen.getByText("You stopped it. Your project was not touched.")).toBeInTheDocument();
  });

  it("says what went wrong and what to do", async () => {
    const { user } = renderAt("/app/aquila/job", { job: "fails" });
    await user.click(await button("Start"));
    await title("That did not work out.");
    expect(screen.getByText(/found no fix.*Try another coding agent/)).toBeInTheDocument();
    await user.click(await link("Try again"));
    await title(/^Run the tests/);
  });

  it("has nothing to keep when nothing was wrong", async () => {
    const { user } = renderAt("/app/aquila/job", { job: "nothing" });
    await user.click(await button("Start"));
    await title("All 214 tests pass.");
    expect(screen.queryByRole("button", { name: "Keep the fixes" })).toBeNull();
  });

  it("cannot start while something is missing, and says what", async () => {
    const { user } = renderAt("/app/aquila/job", { noProject: true });
    expect(await screen.findByText("We found no project with tests in your home folder.")).toBeInTheDocument();
    expect(await button("Start")).toBeDisabled();
    await user.click(await button("Show me before saving"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^Save it/ }));
    expect(await button("Start")).toBeDisabled();
    expect(screen.getByText("We found no project with tests in your home folder.")).toBeInTheDocument();
  });

  it("requires a deliberate choice of a metered helper, and shows the cost before starting and repeating", async () => {
    const { user, library } = renderAt("/app/aquila/job", { metered: true });
    expect(await button("Start")).toBeDisabled();
    await user.click(await button("A coding agent"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^Claude Code.*pay for each token/ }));
    expect(await screen.findByText(/You pay for each token used/)).toBeVisible();
    await user.click(await button("Start"));
    await title("3 broke. 3 fixed.");
    expect(library.jobs.asked[0]?.who).toBe("one");
    await user.click(await button("Keep the fixes"));
    await title("Same again every night?");
    expect(screen.getByText("Cost per run").parentElement).toHaveTextContent("You pay for each token used.");
    expect(library.jobs.repeats).toHaveLength(0);
  });

  it("leads to signing in when no coding agent can work", async () => {
    const { user, library } = renderAt("/app/aquila/job", { signedOut: true, job: "nothing" });
    expect(await link(/^Claude Code\s*You are signed out of it\./)).toHaveAttribute("href", "https://maker.example/sign-in");
    expect(await link(/^Codex\s*It needs a key from OpenAI\./)).toHaveAttribute("href", "/keys/openai/api_key?back=%2Fapp%2Faquila%2Fjob");
    // Nothing mends this one, so there is nothing to press.
    expect(screen.getByText("A model on this computer").closest("a, button")).toBeNull();
    expect(screen.getByText("It needs 8 GB more memory.")).toBeInTheDocument();
    expect(await button("Start")).toBeDisabled();
    // The free way on, which the API names.
    await user.click(await button("fix what fails"));
    await user.click(await screen.findByRole("menuitemradio", { name: /^Tell me what fails/ }));
    expect(await button("Start")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Show me before saving" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Claude Code" })).toBeNull();
    expect(screen.getByText(/No coding agent or extra charge/)).toBeVisible();
    await user.click(await button("Start"));
    await title("All 214 tests pass.");
    expect(library.jobs.asked[0]).toEqual({ project: "/home/me/acme-shop", what: "tell" });
    await user.click(await link("Same again every night"));
    await title("Same again every night?");
    expect(screen.getByText(/No coding agent or extra charge/)).toBeVisible();
    expect(screen.queryByText(/does the work/)).toBeNull();
  });

  it("makes a signed-out agent a way to its sign-in", async () => {
    const { user, container } = renderAt("/app/aquila/job");
    await user.click(await button("Claude Code"));
    expect(await screen.findByRole("menuitem", { name: /^Codex/ })).toHaveAttribute("href", "/keys/openai/api_key?back=%2Fapp%2Faquila%2Fjob");
    await expectNoA11yViolations(container);
  });

  it("waits for a yes that has to be given on another page", async () => {
    const { user, library } = renderAt("/app/aquila/job", { yesElsewhere: true });
    await user.click(await button("Start"));
    await user.click(await button("Keep the fixes"));
    expect(await link("http://localhost:9/runs/7")).toHaveAttribute("href", "http://localhost:9/runs/7");
    library.jobs.answeredThere();
    expect(await screen.findByRole("heading", { name: "Kept." }, { timeout: 4000 })).toBeInTheDocument();
  });

  it("stands on the page of its app while it repeats, and can be stopped there", async () => {
    const { user, library } = renderAt("/app/aquila", { nightly: true });
    expect(await screen.findByText(/^Every night at 02:00\. Last time, .*It worked\.$/)).toBeInTheDocument();
    await user.click(await button(/^Stop repeating/));
    await waitFor(() => { expect(library.jobs.repeats).toEqual([]); });
    expect(await link(/^Give Aquila a job/)).toBeInTheDocument();
  });

  it("is not offered by an app without one", async () => {
    renderAt("/app/pan");
    await title("Pan");
    await waitFor(() => { expect(screen.queryByText("Looking.")).toBeNull(); });
    expect(screen.queryByRole("link", { name: /a job/ })).toBeNull();
  });
});
