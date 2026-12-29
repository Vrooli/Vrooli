import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const articleOf = async (name: string): Promise<HTMLElement> => {
  const heading = await screen.findByRole("heading", { level: 2, name });
  const article = heading.closest("article");
  if (!article) throw new Error(`No card around ${name}`);
  return article;
};

const pathText = (container: HTMLElement): string => container.querySelector(".adv-path")?.textContent ?? "";

describe("Advanced setup", () => {
  it("is reachable from setup and after setup while the small setup stays the default", async () => {
    const first = renderAt("/welcome/ways");
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    expect(await link(/^Apps on demand/)).toHaveTextContent("Recommended");
    const go = await link("Open Advanced setup");
    expect(go).toHaveAttribute("href", "/welcome/ways/advanced");
    await first.user.click(go);
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(screen.getByText(/The small setup stays as it is/)).toBeInTheDocument();
    expect(screen.getByText("After setup, find this under House rules > Advanced setup.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeInTheDocument();
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(first.library.rules.hostCatalog.plans).toEqual([]);
    expect(first.library.rules.hostCatalog.applies).toEqual([]);
    await expectNoA11yViolations(first.container);
    cleanup();

    const rules = renderAt("/rules");
    expect(await title("House rules.")).toBeInTheDocument();
    await rules.user.click(await link("Advanced setup"));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(screen.getByRole("navigation")).toBeInTheDocument();
    expect(screen.getByText("During setup, find this from Ways to run Vrooli > Advanced setup.")).toBeInTheDocument();
    await expectNoA11yViolations(rules.container);
  });

  it("labels the type filter without raw keys or broken category words", async () => {
    const { container } = renderAt("/rules/advanced");
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const typeGroup = await screen.findByRole("group", { name: "Type" });
    for (const name of ["All", "Tools", "Shared parts", "Safeguards"]) {
      expect(within(typeGroup).getByRole("radio", { name })).toBeInTheDocument();
    }
    expect(container.textContent).not.toMatch(/advanced\.[a-zA-Z]/);
    expect(container.textContent).not.toMatch(/object instead of string/i);
  });

  it("never claims the Gyan download is signed and explains the file identity check once", async () => {
    const { user, container } = renderAt("/rules/advanced");
    const card = await articleOf("Video tools (FFmpeg and FFprobe)");
    expect(within(card).getByRole("radio", { name: "Download" })).toBeChecked();
    expect(within(card).getByRole("radio", { name: "ZIP I have" })).toBeInTheDocument();
    expect(card.textContent).not.toMatch(/signed release|verified signature|\bowners?\b/i);
    await user.click(within(card).getByRole("button", { name: "Review video tools" }));
    expect(await title("Review video tools.")).toBeInTheDocument();
    expect(screen.getByText(/Gyan FFmpeg 9\.1\. Vrooli compares the file's unique code and size with the file it expects\. This is not a signature check\./)).toBeInTheDocument();
    expect(screen.getAllByText(/not a signature check/i)).toHaveLength(1);
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByRole("radio", { name: "Download" })).toBeNull();
    expect(screen.queryByRole("radio", { name: "ZIP I have" })).toBeNull();
    expect(document.querySelector(".advanced-card")).toBeNull();
    expect(screen.queryByRole("heading", { level: 2, name: "Host hardening" })).toBeNull();
    expect(container.textContent).not.toMatch(/signed release|\bowners?\b/i);
  });

  it("works by keyboard, filters categories with arrows, and focuses the review when it opens", async () => {
    const { user } = renderAt("/rules/advanced");
    const all = await screen.findByRole("radio", { name: "All" });
    all.focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "Tools" })).toBeChecked();
    expect(screen.queryByRole("heading", { level: 2, name: "Host hardening" })).toBeNull();
    expect(screen.getByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeInTheDocument();
    await user.click(await button("Review video tools"));
    const heading = await title("Review video tools.");
    await waitFor(() => { expect(heading).toHaveFocus(); });
    const consent = screen.getByRole("checkbox", { name: /I understand these tools are added for my user account only/ });
    let reached = false;
    for (let step = 0; step < 4; step++) {
      await user.tab();
      if (document.activeElement === consent) { reached = true; break; }
    }
    expect(reached).toBe(true);
    await user.keyboard(" ");
    expect(screen.getByRole("button", { name: "Install video tools" })).toBeEnabled();
  });

  it("preserves chooser query, type and source choice through Back from review", async () => {
    const { user, container } = renderAt("/rules/advanced");
    const find = await screen.findByRole("searchbox", { name: "Search tools, shared parts and safeguards" });
    await user.type(find, "video");
    await user.click(screen.getByRole("radio", { name: "Tools" }));
    await user.click(screen.getByRole("radio", { name: "ZIP I have" }));
    const path = "C:\\Users\\person\\Downloads\\ffmpeg-approved.zip";
    const field = await screen.findByLabelText("ZIP file path on this computer");
    await user.type(field, path);
    await user.click(await button("Review video tools"));
    expect(await title("Review video tools.")).toBeInTheDocument();
    expect(container.querySelector(".advanced-card")).toBeNull();
    await user.click(screen.getByRole("button", { name: /Back$/ }));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    await waitFor(() => { expect(screen.getByRole("heading", { level: 1 })).toHaveFocus(); });
    expect(screen.getByRole("searchbox", { name: "Search tools, shared parts and safeguards" })).toHaveValue("video");
    expect(screen.getByRole("radio", { name: "Tools" })).toBeChecked();
    expect(screen.getByRole("radio", { name: "ZIP I have" })).toBeChecked();
    expect(screen.getByLabelText("ZIP file path on this computer")).toHaveValue(path);
  });

  it("searches, filters and sorts a large catalog without losing the count or truth", async () => {
    const { user, container } = renderAt("/rules/advanced", { hostCatalog: "large" });
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(await screen.findByText("Showing 51 of 51.")).toBeInTheDocument();
    const find = await screen.findByRole("searchbox", { name: "Search tools, shared parts and safeguards" });
    await user.type(find, "video tools");
    expect(await screen.findByText("Showing 1 of 51.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { level: 2, name: "Local AI" })).toBeNull();

    await user.clear(find);
    await user.click(screen.getByRole("radio", { name: "Safeguards" }));
    expect(screen.getByRole("heading", { level: 2, name: "Host hardening" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeNull();
    await user.selectOptions(screen.getByLabelText("Show"), "attention");
    expect(screen.getByRole("heading", { level: 2, name: "Host hardening" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { level: 2, name: "Clock" })).toBeNull();

    await user.click(screen.getByRole("radio", { name: "All" }));
    await user.selectOptions(screen.getByLabelText("Show"), "all");
    await user.selectOptions(screen.getByLabelText("Sort"), "name");
    const names = screen.getAllByRole("heading", { level: 2 }).filter((heading) => heading.closest("article") && !heading.closest("details")).map((heading) => heading.textContent);
    const sorted = [...names].sort((a, b) => a.localeCompare(b, "en", { sensitivity: "base" }));
    expect(names).toEqual(sorted);
    expect(names[0]).toBe("Agent session containment");

    await user.type(find, "zzzz no such optional thing");
    expect(await screen.findByText("Nothing matches those words and filters.")).toBeInTheDocument();
    await user.click(await button("Clear search and filters"));
    expect(await screen.findByText("Showing 51 of 51.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("reports a partial catalog and refuses to invent a list when the read fails", async () => {
    renderAt("/rules/advanced", { hostCatalogNote: "Resources could not be read." });
    expect(await screen.findByText(/Some of this list could not be read\. Resources could not be read\./)).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeInTheDocument();
    cleanup();
    renderAt("/rules/advanced", { hostCatalogError: "unavailable" });
    expect(await title("No answer.")).toBeInTheDocument();
    expect(await button("Try again")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeNull();
  });

  it("shows only supported operations and reuses the safeguard settings flow with its separate yes", async () => {
    const { user, library, container } = renderAt("/rules/advanced");
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const system = await articleOf("FFmpeg from the system");
    expect(within(system).queryByRole("button")).toBeNull();
    expect(within(system).queryByRole("link")).toBeNull();
    expect(within(system).getByText(/System packages are not installed from Advanced setup/)).toBeInTheDocument();

    const hardening = await articleOf("Host hardening");
    await user.click(within(hardening).getByText("Change settings"));
    const keepGoing = within(hardening).getByRole("switch", { name: /Keep going/ });
    await user.click(keepGoing);
    expect(within(hardening).getByText("This changes how the whole computer behaves.")).toBeInTheDocument();
    expect(library.rules.saved).toEqual([]);
    await user.click(within(hardening).getByRole("button", { name: "Yes, do it" }));
    await waitFor(() => { expect(library.rules.saved).toEqual([{ name: "host_hardening", key: "keep_going", value: true }]); });
    await expectNoA11yViolations(container);
  });

  it("reviews and installs the optional video tools in a focused step with one cost, trust and safety notice", async () => {
    const { user, library, container } = renderAt("/rules/advanced");
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(screen.queryByText("Review code")).toBeNull();
    await user.click(await button("Review video tools"));
    const heading = await title("Review video tools.");
    await waitFor(() => { expect(heading).toHaveFocus(); });
    expect(screen.getByText("Nothing is added until you confirm.")).toBeInTheDocument();
    expect(screen.getByText(/Gyan FFmpeg 9\.1\. Vrooli compares/)).toBeInTheDocument();
    expect(screen.getAllByText(/MB to download/)).toHaveLength(1);
    expect(screen.getAllByText(/not a signature check/i)).toHaveLength(1);
    expect(screen.getAllByText(/PATH is not changed/)).toHaveLength(1);
    expect(screen.getAllByText(/Moderate change/)).toHaveLength(1);
    expect(screen.getByText(/Your account only/)).toBeInTheDocument();
    expect(screen.getByText(/No system settings are changed/)).toBeInTheDocument();
    expect(screen.getByText(/Needs internet to download/)).toBeInTheDocument();
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByLabelText("Show")).toBeNull();
    expect(document.querySelector(".advanced-card")).toBeNull();
    const path = "C:\\Users\\you\\.vrooli\\opt\\ffmpeg-portable\\9.1-windows-x64";
    expect(pathText(container)).toBe(path);
    expect(container.querySelectorAll(".adv-path wbr").length).toBeGreaterThanOrEqual(4);
    const details = screen.getByText("Review details").closest("details");
    if (!details) throw new Error("Missing review details");
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText("Review code")).toBeInTheDocument();
    expect(within(details).getByText("b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd")).toBeInTheDocument();
    expect(within(details).getByText("ffmpeg.exe, ffprobe.exe")).toBeInTheDocument();
    const install = screen.getByRole("button", { name: "Install video tools" });
    expect(install).toBeDisabled();
    expect(library.rules.hostCatalog.applies).toEqual([]);
    await expectNoA11yViolations(container);

    await user.click(screen.getByRole("checkbox", { name: /I understand these tools are added for my user account only/ }));
    expect(install).toBeEnabled();
    await user.click(install);
    expect(await screen.findByText("FFmpeg and FFprobe are installed for your user account and checked.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.applies).toEqual([{
      source: 1,
      archivePath: "",
      reviewSha256: expect.stringMatching(/^media-install-pinned-/),
      approve: true,
    }]);
    expect(screen.queryByRole("checkbox")).toBeNull();
    await user.click(await button("Back to Advanced setup"));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const after = await articleOf("Video tools (FFmpeg and FFprobe)");
    expect(within(after).getByText("Ready")).toBeInTheDocument();
    expect(within(after).getByRole("button", { name: "Remove optional FFmpeg" })).toBeInTheDocument();
  });

  it("keeps a local archive path private and sends the exact reviewed path", async () => {
    const { user, library, container } = renderAt("/rules/advanced");
    await user.click(await screen.findByRole("radio", { name: "ZIP I have" }));
    const review = await button("Review video tools");
    expect(review).toBeDisabled();
    const path = "C:\\Users\\person\\Downloads\\ffmpeg-approved.zip";
    const field = await screen.findByLabelText("ZIP file path on this computer");
    await user.type(field, path);
    expect(review).toBeEnabled();
    await user.click(review);
    expect(await title("Review video tools.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.plans).toEqual([{ source: 2, archivePath: path }]);
    expect(screen.queryByDisplayValue(path)).toBeNull();
    expect(container.textContent).not.toContain(path);
    expect(screen.getByText(/FFmpeg 9\.1 ZIP I have\. Vrooli compares the file's unique code and size on this computer/)).toBeInTheDocument();
    expect(screen.getByText(/not a signature check/i)).toBeInTheDocument();
    await user.click(screen.getByRole("checkbox", { name: /I understand/ }));
    await user.click(screen.getByRole("button", { name: "Install video tools" }));
    expect(await screen.findByText("FFmpeg and FFprobe are installed for your user account and checked.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.applies).toEqual([{
      source: 2,
      archivePath: path,
      reviewSha256: expect.stringMatching(/^media-install-local-/),
      approve: true,
    }]);
    expect(screen.queryByDisplayValue(path)).toBeNull();
    expect(container.textContent).not.toContain(path);
    await user.click(await button("Back to Advanced setup"));
    expect(screen.queryByDisplayValue(path)).toBeNull();
    expect(container.textContent).not.toContain(path);
  });

  it("keeps look-only computers read-only", async () => {
    const { user } = renderAt("/rules/advanced", { lookOnly: true, portableMedia: "ready" });
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(await screen.findByText(/You may only look here/)).toBeInTheDocument();
    expect(await button("Review video tools")).toBeDisabled();
    expect(await button("Remove optional FFmpeg")).toBeDisabled();
    const hardening = await articleOf("Host hardening");
    await user.click(within(hardening).getByText("Change settings"));
    expect(within(hardening).getByRole("switch", { name: /Keep going/ })).toBeDisabled();
  });

  it("recovers honestly when the reviewed install changes before approval", async () => {
    const { user, library } = renderAt("/rules/advanced", { portableMedia: "changed_on_apply" });
    await user.click(await button("Review video tools"));
    expect(await title("Review video tools.")).toBeInTheDocument();
    await user.click(screen.getByRole("checkbox", { name: /I understand/ }));
    await user.click(screen.getByRole("button", { name: "Install video tools" }));
    expect(await screen.findByText(/out of date because the computer changed/)).toBeInTheDocument();
    expect(screen.getByText(/Nothing was installed\. Review the tools again before trying\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(library.rules.hostCatalog.applies).toHaveLength(1);
    const firstDigest = library.rules.hostCatalog.applies[0]?.reviewSha256 ?? "";
    expect(library.rules.hostCatalog.applies[0]?.approve).toBe(true);
    await user.click(await button("Review again"));
    expect(await title("Review video tools.")).toBeInTheDocument();
    await user.click(await screen.findByRole("checkbox", { name: /I understand/ }));
    await user.click(screen.getByRole("button", { name: "Install video tools" }));
    expect(await screen.findByText("FFmpeg and FFprobe are installed for your user account and checked.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.applies).toHaveLength(2);
    expect(library.rules.hostCatalog.applies[1]?.reviewSha256).not.toBe(firstDigest);
  });

  it("does not offer to install when the plan is blocked or the tools are already ready", async () => {
    const blocked = renderAt("/rules/advanced", { portableMedia: "plan_blocked" });
    await blocked.user.click(await button("Review video tools"));
    expect(await title("Review video tools.")).toBeInTheDocument();
    expect(await screen.findByText(/These video tools are not available on this computer/)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: /I understand/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Install video tools" })).toBeNull();
    expect(await button("Review again")).toBeInTheDocument();
    cleanup();

    const ready = renderAt("/rules/advanced", { portableMedia: "ready" });
    await ready.user.click(await button("Review video tools"));
    expect(await title("Review video tools.")).toBeInTheDocument();
    expect(await screen.findByText("These tools are already set up. There is nothing to add.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install video tools" })).toBeNull();
    expect(ready.library.rules.hostCatalog.applies).toEqual([]);
  });

  it("removes only the verified optional copy in its own focused review with explicit approval", async () => {
    const { user, library, container } = renderAt("/rules/advanced", { portableMedia: "ready" });
    const card = await articleOf("Video tools (FFmpeg and FFprobe)");
    await user.click(within(card).getByRole("button", { name: "Remove optional FFmpeg" }));
    const heading = await title("Remove video tools.");
    await waitFor(() => { expect(heading).toHaveFocus(); });
    expect(screen.getByText("Nothing is removed until you confirm.")).toBeInTheDocument();
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByRole("radio", { name: "Download" })).toBeNull();
    expect(document.querySelector(".advanced-card")).toBeNull();
    expect(screen.getByText("Only ffmpeg.exe and ffprobe.exe, plus the Vrooli receipt.")).toBeInTheDocument();
    const path = "C:\\Users\\you\\.vrooli\\opt\\ffmpeg-portable\\9.1-windows-x64";
    expect(pathText(container)).toBe(path);
    expect(screen.getByText(/Moderate change\. Your account only\. Everything else stays, including your apps, saved data, extra or changed files, PATH, settings and the operating system\./)).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/delete/i);
    const details = screen.getByText("Review details").closest("details");
    if (!details) throw new Error("Missing removal details");
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText("Removal code")).toBeInTheDocument();
    const digest = library.rules.hostCatalog.removalPlans[0]?.reviewSha256 ?? "";
    expect(digest).toMatch(/^media-remove-/);
    expect(within(details).getByText(digest)).toBeInTheDocument();
    expect(library.rules.hostCatalog.removalPlans).toHaveLength(1);
    expect(library.rules.hostCatalog.plans).toEqual([]);
    expect(library.rules.hostCatalog.removalApplies).toEqual([]);
    const remove = screen.getByRole("button", { name: "Remove optional FFmpeg" });
    expect(remove).toBeDisabled();
    await expectNoA11yViolations(container);

    await user.click(screen.getByRole("checkbox", { name: /I understand only this verified optional copy is removed/ }));
    expect(remove).toBeEnabled();
    await user.click(remove);
    expect(await screen.findByText("The optional FFmpeg and FFprobe copy was removed. They are no longer installed, and your apps and other files stay as they are.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.removalApplies).toEqual([{ reviewSha256: digest, approve: true }]);
    expect(library.rules.hostCatalog.applies).toEqual([]);
    expect(screen.queryByRole("checkbox")).toBeNull();
    await user.click(await button("Back to Advanced setup"));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const after = await articleOf("Video tools (FFmpeg and FFprobe)");
    await waitFor(() => { expect(within(after).getByText("Not set up yet")).toBeInTheDocument(); });
    expect(within(after).queryByRole("button", { name: /Remove optional FFmpeg/ })).toBeNull();
  });

  it("keeps removal fresh: a stale digest removes nothing and needs a new review", async () => {
    const { user, library } = renderAt("/rules/advanced", { portableMedia: "ready", portableRemoval: "stale_on_apply" });
    const card = await articleOf("Video tools (FFmpeg and FFprobe)");
    await user.click(within(card).getByRole("button", { name: "Remove optional FFmpeg" }));
    expect(await title("Remove video tools.")).toBeInTheDocument();
    await user.click(screen.getByRole("checkbox", { name: /I understand only this verified optional copy is removed/ }));
    await user.click(screen.getByRole("button", { name: "Remove optional FFmpeg" }));
    expect(await screen.findByText(/out of date because the computer changed/)).toBeInTheDocument();
    expect(screen.getByText(/Nothing was removed\. Review the removal again before trying\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).toBeNull();
    const firstDigest = library.rules.hostCatalog.removalApplies[0]?.reviewSha256 ?? "";
    expect(firstDigest).toMatch(/^media-remove-/);
    expect(library.rules.hostCatalog.removalApplies).toEqual([{ reviewSha256: firstDigest, approve: true }]);
    await user.click(await button("Review again"));
    expect(await title("Remove video tools.")).toBeInTheDocument();
    const secondDigest = library.rules.hostCatalog.removalPlans[1]?.reviewSha256 ?? "";
    expect(secondDigest).not.toBe(firstDigest);
    expect(library.rules.hostCatalog.removalApplies).toHaveLength(1);
    await user.click(await screen.findByRole("checkbox", { name: /I understand only this verified optional copy is removed/ }));
    await user.click(screen.getByRole("button", { name: "Remove optional FFmpeg" }));
    expect(await screen.findByText(/The optional FFmpeg and FFprobe copy was removed/)).toBeInTheDocument();
    expect(library.rules.hostCatalog.removalApplies).toEqual([
      { reviewSha256: firstDigest, approve: true },
      { reviewSha256: secondDigest, approve: true },
    ]);
  });

  it("keeps the review choice on cancellation without applying anything", async () => {
    const { user, library } = renderAt("/rules/advanced", { portableMedia: "ready" });
    await user.selectOptions(await screen.findByLabelText("Sort"), "name");
    const card = await articleOf("Video tools (FFmpeg and FFprobe)");
    await user.click(within(card).getByRole("button", { name: "Remove optional FFmpeg" }));
    expect(await title("Remove video tools.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.removalPlans).toHaveLength(1);
    await user.click(await button("Keep video tools"));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(screen.getByLabelText("Sort")).toHaveValue("name");
    expect(library.rules.hostCatalog.removalApplies).toEqual([]);
    const again = await articleOf("Video tools (FFmpeg and FFprobe)");
    expect(within(again).getByText("Ready")).toBeInTheDocument();
    expect(within(again).getByRole("button", { name: "Remove optional FFmpeg" })).toBeEnabled();
  });

  it("never offers removal for drifted or protected copies and shows no delete wording", async () => {
    const drifted = renderAt("/rules/advanced", { portableMedia: "drifted" });
    const card = await articleOf("Video tools (FFmpeg and FFprobe)");
    expect(within(card).getByText("Needs a look")).toBeInTheDocument();
    expect(within(card).getByText(/do not match the approved files/)).toBeInTheDocument();
    expect(within(card).getByText(/Review and install the approved video tools again/)).toBeInTheDocument();
    expect(within(card).queryByRole("button", { name: /Remove optional FFmpeg/ })).toBeNull();
    expect(drifted.library.rules.hostCatalog.removalPlans).toEqual([]);
    cleanup();

    const protectedRun = renderAt("/rules/advanced", { portableMedia: "ready", portableRemoval: "protected" });
    const protectedCard = await articleOf("Video tools (FFmpeg and FFprobe)");
    await protectedRun.user.click(within(protectedCard).getByRole("button", { name: "Remove optional FFmpeg" }));
    expect(await title("Remove video tools.")).toBeInTheDocument();
    expect(await screen.findByText(/extra or changed files, so Vrooli will not remove it\. Nothing was removed\./)).toBeInTheDocument();
    expect(screen.getByText(/Review the removal again before trying\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: /I understand only this verified optional copy is removed/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Remove optional FFmpeg" })).toBeNull();
    expect(await button("Review again")).toBeInTheDocument();
    expect(protectedRun.library.rules.hostCatalog.removalApplies).toEqual([]);
    expect(protectedRun.library.rules.hostCatalog.removalPlans).toEqual([]);
    expect(protectedRun.library.rules.hostCatalog.plans).toEqual([]);
    expect(document.body.textContent).not.toMatch(/delete/i);
    await protectedRun.user.click(await button(/^‹ Back$/));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const after = await articleOf("Video tools (FFmpeg and FFprobe)");
    expect(within(after).getByText("Ready")).toBeInTheDocument();
    expect(within(after).getByRole("button", { name: "Remove optional FFmpeg" })).toBeEnabled();
  });

  it("hides removal when the copy is unsupported or not applicable", async () => {
    for (const portableMedia of ["unsupported", "not_applicable"] as const) {
      renderAt("/rules/advanced", { portableMedia });
      const card = await articleOf("Video tools (FFmpeg and FFprobe)");
      expect(within(card).queryByRole("button", { name: /Remove optional FFmpeg/ })).toBeNull();
      expect(card.textContent).not.toMatch(/Files removed:/);
      cleanup();
    }
  });
});
