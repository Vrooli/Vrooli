import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor, within } from "../test-utils";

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

describe("optional account tools", () => {
  it("shows one control only when the catalog explicitly marks the tool as an account tool", async () => {
    const without = renderAt("/rules/advanced", { accountTool: "no_flag" });
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const plain = await articleOf("Go");
    expect(within(plain).queryByRole("button", { name: /Review Go/ })).toBeNull();
    expect(without.library.rules.hostCatalog.accountToolPlans).toEqual([]);
    cleanup();

    const shown = renderAt("/rules/advanced", { accountTool: "missing" });
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const card = await articleOf("Go");
    expect(within(card).getByRole("button", { name: "Review Go" })).toBeInTheDocument();
    expect(within(card).getAllByRole("button")).toHaveLength(1);
    expect(screen.getByRole("heading", { level: 2, name: "Video tools (FFmpeg and FFprobe)" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Host hardening" })).toBeInTheDocument();
    await expectNoA11yViolations(shown.container);
  });

  it("reviews exact version, sizes and account scope then confirms separately with a locked apply", async () => {
    const { user, library, container } = renderAt("/rules/advanced", { accountTool: "missing" });
    await user.click(await screen.findByRole("button", { name: "Review Go" }));
    const heading = await title("Review Go.");
    await waitFor(() => { expect(heading).toHaveFocus(); });
    expect(library.rules.hostCatalog.accountToolPlans).toEqual([{ name: "go" }]);
    expect(library.rules.hostCatalog.accountToolApplies).toEqual([]);
    expect(screen.getByText("Nothing changes on this computer until you confirm.")).toBeInTheDocument();
    expect(screen.getByText("1.26.0")).toBeInTheDocument();
    expect(screen.getByText(/65 MB to download\. Needs internet\./)).toBeInTheDocument();
    expect(screen.getByText("Up to 260 MB.")).toBeInTheDocument();
    expect(screen.getByText("Up to 500 MB free, including temporary files.")).toBeInTheDocument();
    expect(screen.getByText("For your user account only. System settings and PATH stay unchanged.")).toBeInTheDocument();
    const details = screen.getByText("Review details").closest("details");
    if (!details) throw new Error("Missing review details");
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText("File check code")).toBeInTheDocument();
    expect(within(details).getByText("c".repeat(64))).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/C:\\|\/home\/|https?:\/\//);
    const consent = screen.getByRole("checkbox", { name: /I understand Go is added for my user account only/ });
    const add = screen.getByRole("button", { name: "Add Go" });
    expect(consent).not.toBeChecked();
    expect(add).toBeDisabled();
    await expectNoA11yViolations(container);

    await user.click(consent);
    expect(add).toBeEnabled();
    await user.dblClick(add);
    expect(await screen.findByText("Go 1.26.0 is installed for your user account and checked.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.accountToolApplies).toEqual([{
      name: "go",
      reviewSha256: "account-install-go-0",
      approve: true,
    }]);
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button", { name: "Add Go" })).toBeNull();
    await user.click(await screen.findByRole("button", { name: "Back to Advanced setup" }));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    const after = await articleOf("Go");
    await waitFor(() => { expect(within(after).getByText("Ready")).toBeInTheDocument(); });
    await expectNoA11yViolations(container);
  });

  it("declines without changing anything and keeps the chooser state", async () => {
    const { user, library } = renderAt("/rules/advanced", { accountTool: "missing" });
    const find = await screen.findByRole("searchbox", { name: "Search tools, shared parts and safeguards" });
    await user.type(find, "go");
    await user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await title("Review Go.")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Not now" }));
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(screen.getByRole("searchbox", { name: "Search tools, shared parts and safeguards" })).toHaveValue("go");
    expect(library.rules.hostCatalog.accountToolApplies).toEqual([]);
  });

  it("keeps look-only computers read-only", async () => {
    renderAt("/rules/advanced", { accountTool: "missing", lookOnly: true });
    expect(await title("Advanced setup.")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Review Go" })).toBeDisabled();
  });

  it("recovers from a stale review without reapplying automatically", async () => {
    const { user, library } = renderAt("/rules/advanced", { accountTool: "stale" });
    await user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await title("Review Go.")).toBeInTheDocument();
    await user.click(screen.getByRole("checkbox", { name: /I understand Go is added/ }));
    await user.click(screen.getByRole("button", { name: "Add Go" }));
    expect(await screen.findByText(/out of date because the computer changed/)).toBeInTheDocument();
    expect(screen.getByText(/Nothing was changed\. Check again before trying\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: /I understand Go is added/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add Go" })).toBeNull();
    expect(library.rules.hostCatalog.accountToolApplies).toEqual([{ name: "go", reviewSha256: "account-install-go-0", approve: true }]);
    await user.click(await screen.findByRole("button", { name: "Review again" }));
    expect(await title("Review Go.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.accountToolPlans).toHaveLength(2);
    expect(library.rules.hostCatalog.accountToolApplies).toHaveLength(1);
    await user.click(screen.getByRole("checkbox", { name: /I understand Go is added/ }));
    await user.click(screen.getByRole("button", { name: "Add Go" }));
    expect(await screen.findByText("Go 1.26.0 is installed for your user account and checked.")).toBeInTheDocument();
    expect(library.rules.hostCatalog.accountToolApplies).toEqual([
      { name: "go", reviewSha256: "account-install-go-0", approve: true },
      { name: "go", reviewSha256: "account-install-go-1", approve: true },
    ]);
  });

  it("explains blocked, unsupported and failed reviews and lets a person check again", async () => {
    const occupied = renderAt("/rules/advanced", { accountTool: "blocked" });
    await occupied.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await screen.findByText(/Go cannot be added on this computer right now\. Something else is already using its place for your account\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.getByRole("button", { name: "Review again" })).toBeInTheDocument();
    await occupied.user.click(screen.getByRole("button", { name: "Check again" }));
    await waitFor(() => { expect(occupied.library.rules.hostCatalog.accountToolPlans).toHaveLength(2); });
    expect(occupied.library.rules.hostCatalog.accountToolApplies).toEqual([]);
    cleanup();

    const unsupported = renderAt("/rules/advanced", { accountTool: "unsupported" });
    await unsupported.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await screen.findByText(/Go cannot be added on this computer right now\. It is not available on this computer\./)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add Go" })).toBeNull();
    cleanup();

    const space = renderAt("/rules/advanced", { accountTool: "space" });
    await space.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await screen.findByText(/There is not enough free space on this computer\./)).toBeInTheDocument();
    cleanup();

    const failed = renderAt("/rules/advanced", { accountTool: "plan_failed" });
    await failed.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await screen.findByText(/The tool could not be reviewed on this computer\./)).toBeInTheDocument();
    expect(screen.getByText(/Nothing was changed\. Check again before trying\./)).toBeInTheDocument();
    await failed.user.click(screen.getByRole("button", { name: "Review again" }));
    await waitFor(() => { expect(failed.library.rules.hostCatalog.accountToolPlans).toHaveLength(2); });
    expect(failed.library.rules.hostCatalog.accountToolApplies).toEqual([]);
  });

  it("shows readback when a tool is already installed and after a failed apply", async () => {
    const ready = renderAt("/rules/advanced", { accountTool: "ready" });
    await ready.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await screen.findByText("Go 1.26.0 is already installed for your user account and checked.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add Go" })).toBeNull();
    expect(ready.library.rules.hostCatalog.accountToolApplies).toEqual([]);
    cleanup();

    const failed = renderAt("/rules/advanced", { accountTool: "apply_failed" });
    await failed.user.click(await screen.findByRole("button", { name: "Review Go" }));
    expect(await title("Review Go.")).toBeInTheDocument();
    await failed.user.click(screen.getByRole("checkbox", { name: /I understand Go is added/ }));
    await failed.user.click(screen.getByRole("button", { name: "Add Go" }));
    expect(await screen.findByText(/The tool could not be added on this computer\./)).toBeInTheDocument();
    expect(screen.getByText(/Nothing was changed\. Check again before trying\./)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).toBeNull();
    await failed.user.click(screen.getByRole("button", { name: "Review again" }));
    await waitFor(() => { expect(failed.library.rules.hostCatalog.accountToolPlans).toHaveLength(2); });
  });

  it("guides full setup missing tools truthfully and keeps Git separate without a false link", async () => {
    renderAt("/rules/full", { fullSetup: "installed", fullSetupMissingDeps: true });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(await screen.findByText("Git is managed by your system and stays separate from Advanced setup.")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Open Advanced setup" })).toBeNull();
    cleanup();

    renderAt("/rules/full", { fullSetup: "installed", fullSetupMissingDeps: true, fullSetupMissingTool: "go", accountTool: "missing" });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(await screen.findByText(/Go can be reviewed for your user account in Advanced setup\./)).toBeInTheDocument();
    expect(await link("Open Advanced setup")).toHaveAttribute("href", "/rules/advanced");
    cleanup();

    const first = renderAt("/welcome/ways/full", { fullSetup: "installed", fullSetupMissingDeps: true, fullSetupMissingTool: "go", accountTool: "missing" });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(await link("Open Advanced setup")).toHaveAttribute("href", "/welcome/ways/advanced");
    await expectNoA11yViolations(first.container);
    cleanup();

    renderAt("/rules/full", { fullSetup: "installed", fullSetupMissingDeps: true, fullSetupMissingTool: "go", accountTool: "no_flag" });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(await screen.findByText(/Tools to install or update/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Open Advanced setup" })).toBeNull();
  });
});
