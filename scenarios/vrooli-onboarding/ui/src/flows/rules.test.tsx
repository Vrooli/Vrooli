import { StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, line, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const LOOK_ONLY = "You may only look here. To change something, open Cepheus on the computer itself or through your own address.";
const copied = () => vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue();

describe("the house rules", () => {
  it("are one paragraph, and a marked part changes with undo", async () => {
    const { user, library, container } = renderAt("/rules");
    await user.click(await button("on Sundays at 04:00"));
    await expectNoA11yViolations(container);
    await user.click(await screen.findByRole("menuitemradio", { name: /Every night at 04:00/ }));
    expect(await screen.findByText("Changed.")).toBeInTheDocument();
    expect(await button("every night at 04:00")).toBeInTheDocument();
    await user.click(await button("Undo"));
    await waitFor(() => { expect(library.rules.value("updates")).toBe("sundays"); });
  });

  it("leads to the app that keeps a rule", async () => {
    renderAt("/rules");
    expect(await link(/^Claude Code/)).toHaveAttribute("href", "http://localhost:9/profiles");
    expect(await link(/A copy goes to the office shelf/)).toHaveAttribute("target", "_blank");
  });

  it("finds any setting by a word of it", async () => {
    const { user } = renderAt("/rules");
    const find = await screen.findByRole("searchbox", { name: "Find any setting" });
    await user.type(find, "updates");
    expect((await line("When do updates come?")).getByRole("button")).toBeInTheDocument();
    await user.clear(find);
    await user.type(find, "memory max");
    await user.click(await link(/^Agent session containment/));
    expect(await title("Agent session containment")).toHaveFocus();
    await user.click(await link(/Changes to this computer/));
    await user.click(await link("‹ House rules"));
    await user.clear(await screen.findByRole("searchbox", { name: "Find any setting" }));
    await user.type(screen.getByRole("searchbox", { name: "Find any setting" }), "zzz");
    expect(await screen.findByText("No setting by that name.")).toBeInTheDocument();
  });

  it("cannot be changed where a person may only look", async () => {
    renderAt("/rules", { lookOnly: true });
    expect(await button("on Sundays at 04:00")).toBeDisabled();
    expect(await screen.findByText(LOOK_ONLY)).toBeInTheDocument();
  });
});

describe("changes to this computer", () => {
  it("puts first what is not right, and says that none is taken back by itself", async () => {
    const { user } = renderAt("/rules/computer");
    expect(await screen.findByText("One needs a look")).toBeInTheDocument();
    expect(await link(/^Host hardening.*For Vega\..*Big change/)).toBeInTheDocument();
    expect(screen.getByText("Vrooli cannot take these back by itself.")).toBeInTheDocument();
    await user.click(await button(/^Vrooli made 3/));
    expect(await link(/^TCP tuning/)).toBeInTheDocument();
  });

  it("draws a setting from its own description, keeps to its limits, and can undo", async () => {
    const { user, library } = renderAt("/rules/computer/agent_session_containment");
    const field = await screen.findByRole("textbox", { name: "Memory max percent" });
    await user.clear(field);
    await user.type(field, "400");
    expect(await screen.findByText("From 1 to 100")).toBeInTheDocument();
    await user.clear(field);
    await user.type(field, "70{Enter}");
    expect(await screen.findByText("Saved.")).toBeInTheDocument();
    expect(screen.getByText(/One more setting is a list/)).toBeInTheDocument();
    await user.click(await button("Undo"));
    await waitFor(() => { expect(library.rules.saved.map((one) => one.value)).toEqual([70, 60]); });
  });

  it("asks once more before a big change", async () => {
    const { user, library, container } = renderAt("/rules/computer/host_hardening");
    await user.click(await screen.findByRole("switch", { name: /Keep going/ }));
    expect(await screen.findByText("This changes how the whole computer behaves.")).toBeInTheDocument();
    expect(library.rules.saved).toEqual([]);
    await expectNoA11yViolations(container);
    await user.click(await button("Yes, do it"));
    await waitFor(() => { expect(library.rules.saved).toEqual([{ name: "host_hardening", key: "keep_going", value: true }]); });
  });
});

describe("what changed lately", () => {
  it("is newest first, goes further back when asked, and can undo", async () => {
    const { user, library } = renderAt("/rules", { apps: 100 });
    await user.click(await button("on Sundays at 04:00"));
    await user.click(await screen.findByRole("menuitemradio", { name: /When I say so/ }));
    await screen.findByText("Changed.");
    await user.click(await link("What changed lately"));
    const undo = await button("Undo: Your house rules change");
    expect(screen.getAllByRole("listitem").length).toBeLessThan(40);
    expect(screen.getByText(/One thing did not work/)).toBeInTheDocument();
    await user.click(await button("Show older ones"));
    await waitFor(() => { expect(document.querySelectorAll("main li").length).toBe(40); });
    await user.click(undo);
    await waitFor(() => { expect(library.rules.value("updates")).toBe("sundays"); });
    expect([...library.runs.values()].every((run) => run.steps.every((step) => step.state === StepState.DONE))).toBe(true);
  });
});

describe("if this computer dies", () => {
  it("is never called safe before a practice worked", async () => {
    const { user, library } = renderAt("/rules/recovery");
    expect(await title("Not proven yet.")).toBeInTheDocument();
    expect(await screen.findByText("Made last week")).toBeInTheDocument();
    await user.click(await button("Practise it"));
    expect(await title("Practising.")).toBeInTheDocument();
    expect(library.rules.practising).toBe(true);
  });

  it("keeps the old success as history when a later practice failed", async () => {
    renderAt("/rules/recovery", { copies: "failedAfterSuccess" });
    expect(await title("Check your backups.")).toBeInTheDocument();
    expect(await screen.findByText("The last practice did not work.")).toBeInTheDocument();
    expect(await screen.findByText("Last successful test")).toBeInTheDocument();
    expect(screen.queryByText("A test recovery worked.")).not.toBeInTheDocument();
  });

  it.each([["proven", "A test recovery worked."], ["none", "No backup recorded."], ["unknown", "We cannot say."]] as const)("says how it stands: %s", async (copies, said) => {
    renderAt("/rules/recovery", { copies });
    expect(await title(said)).toBeInTheDocument();
    if (copies !== "proven") expect(screen.queryByRole("button", { name: /Practise/ })).toBeNull();
  });
});

describe("the ways out", () => {
  async function confirmThePlan(user: ReturnType<typeof renderAt>["user"]) {
    await user.click(await button("Plan removal"));
    expect(await title("Review the removal plan")).toBeInTheDocument();
    expect(await button("Confirm and get the lines")).toBeDisabled();
    await user.type(await screen.findByLabelText("Computer name"), "studio-pc");
    await user.click(await button("Confirm and get the lines"));
    expect(await screen.findByText("The plan, ownership record, disk state and options still match.")).toBeInTheDocument();
  }

  it("shows the plan of leaving, rechecks it, and never runs it", async () => {
    const write = copied();
    const { user } = renderAt("/rules/leaving");
    expect(await title("Take Vrooli off Studio PC.")).toBeInTheDocument();
    await user.click(await button(/^Cannot be taken back/));
    expect(await screen.findByText("Helps long downloads to finish.")).toBeInTheDocument();
    await confirmThePlan(user);
    await user.click(await button("Copy the removal line"));
    expect(write).toHaveBeenCalledWith("vrooli uninstall --apply plan-1 --scope all --keep-data --confirm-target studio-pc --break-glass-token-stdin");
    await user.click(await button("Copy the verify line"));
    expect(write).toHaveBeenCalledWith("vrooli uninstall --verify plan-1 --scope all --confirm-target studio-pc");
    expect(await link("Stay")).toHaveAttribute("href", "/rules");
  });

  it("copies the setup without a key in it", async () => {
    const write = copied();
    const { user } = renderAt("/rules/copy");
    expect(await screen.findByText("6 apps and one house rule")).toBeInTheDocument();
    await user.click(await button("Copy"));
    const text = write.mock.calls[0]?.[0] ?? "";
    expect(JSON.parse(text)).toMatchObject({ rules: { updates: "sundays" } });
    expect(text).not.toMatch(/key|secret|password/i);
  });

  it("saves the setup as a file with the name of this computer", async () => {
    const files: Blob[] = [];
    const names: string[] = [];
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: (file: Blob) => { files.push(file); return "blob:made-up"; }, revokeObjectURL: vi.fn() }));
    const press = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { names.push(this.download); });
    const { user } = renderAt("/rules/copy");
    await user.click(await button("Save as a file"));
    expect(names).toEqual(["Studio PC.json"]);
    expect(files).toHaveLength(1);
    expect(files[0]?.type).toBe("application/json");
    press.mockRestore();
  });

  it("gives lines that exist, and words for an agent", async () => {
    const write = copied();
    const { user } = renderAt("/rules/terminal");
    await user.click(await button(/^Copy .* setup show$/));
    expect(write.mock.calls[0]?.[0]).toMatch(/ setup show$/);
    await user.click(await button("Ask your agent"));
    expect(await screen.findByText(/I want .*Aquila/)).toBeInTheDocument();
    expect(screen.getByText(/Show me the list of changes before/)).toBeInTheDocument();
  });

  it("says when the browser does not allow copying", async () => {
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("no"));
    const { user } = renderAt("/rules/leaving");
    await confirmThePlan(user);
    await user.click(await button("Copy the removal line"));
    expect(await screen.findByText(/Mark the text and copy it yourself/)).toBeInTheDocument();
  });
});
