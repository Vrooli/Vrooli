import { Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor } from "../test-utils";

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
  it("go from the front door to a house in four presses", async () => {
    const view = renderAt("/", { apps: 0 });
    const { user, library, container } = view;
    await title("Put this computer to work.");
    // Nothing to walk to yet.
    expect(screen.queryByRole("navigation")).toBeNull();
    await user.click(await link("Look around"));
    await title("Plenty of room.");
    expect(screen.getByText("64 GB of memory, 48 GB free now")).toBeInTheDocument();
    expect(screen.getByText("Keeping apps on. We could not see whether Vrooli keeps apps on.")).toBeInTheDocument();
    await user.click(await link("Choose what moves in"));
    await title("What do you want from it?");
    expect(await button("Next")).toBeDisabled();
    await pick(view, /^Type by talking/);
    expect(screen.getByText("A cabin. Close it and nothing runs.")).toBeInTheDocument();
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

  it("does not bother a person with a plan that only got older", async () => {
    const view = renderAt("/welcome/want", { apps: 0 });
    const { user, library } = view;
    await pick(view, /^Type by talking/);
    await user.click(await button("Next"));
    await waitFor(async () => { expect(await button("Move in")).toBeEnabled(); });
    library.forgetPlans();
    await user.click(await button("Move in"));
    await title("Moved in.");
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
    expect(offline).toHaveAttribute("aria-disabled", "true");
    await user.click(offline);
    expect(screen.getByText("Make pictures offline", { selector: ".need b" }).parentElement).toHaveTextContent("The app for this is not on this computer.");
    expect(await button("Next")).toBeDisabled();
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
    expect(asked).toMatch(/Nothing runs when you close it\. My apps are updated/);
    // Nobody can change who gets in here, so it is told in plain words. It is still asked about on the first day.
    expect(asked).toMatch(/Only I can get in\.$/);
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

  it("can be thrown away", async () => {
    const { user } = renderAt("/app/aquila/job");
    await user.click(await button("Start"));
    await user.click(await button("Throw away"));
    await title("Thrown away.");
    expect(await link("http://localhost:9/runs/7")).toBeInTheDocument();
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
    renderAt("/app/aquila/job", { noProject: true });
    expect(await screen.findByText("We found no project with tests in your home folder.")).toBeInTheDocument();
    expect(await button("Start")).toBeDisabled();
  });

  it("leads to signing in when no coding agent can work", async () => {
    const { user } = renderAt("/app/aquila/job", { signedOut: true });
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
