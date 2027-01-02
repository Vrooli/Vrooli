import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const ready = { fullSetup: "ready" as const, fullSetupSuggestedVersion: "v1.2.3", fullSetupRetainedVersion: "v1.2.2" };

describe("finishing a full local setup", () => {
  it("shows one stable success screen before and after status refresh, with one removal link and a real next step", async () => {
    let releaseRefresh: (() => void) | undefined;
    const refreshGate = new Promise<void>((resolve) => { releaseRefresh = resolve; });
    const { user, library, container } = renderAt("/rules/full", {
      fullSetup: "absent", fullSetupSuggestedVersion: "v1.2.3",
      fullSetupRefreshGate: refreshGate,
    });
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(await button("Yes, install this copy"));

    expect(await screen.findByText("Installed the reviewed files; the required tools match this release.")).toBeInTheDocument();
    await waitFor(() => { expect(library.fullSetup.setupReads).toBe(2); });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "What happened" })).toHaveFocus();
    const exploreDuring = await link("Explore your apps");
    expect(exploreDuring).toHaveAttribute("href", "/apps");
    expect(screen.getAllByRole("link", { name: "Remove this full Vrooli installation" })).toHaveLength(1);
    expect(screen.queryByText(/Setup ran and finished with code/)).toBeNull();
    expect(screen.queryByText(/The setup check stopped with code/)).toBeNull();
    expect(exploreDuring.compareDocumentPosition(screen.getByRole("link", { name: "Remove this full Vrooli installation" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await expectNoA11yViolations(container);

    releaseRefresh?.();
    await waitFor(() => { expect(library.fullSetup.refreshCompleted).toBe(1); });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "What happened" })).toHaveFocus();
    expect(await link("Explore your apps")).toHaveAttribute("href", "/apps");
    expect(screen.getAllByRole("link", { name: "Remove this full Vrooli installation" })).toHaveLength(1);
    expect(screen.getAllByText("Installed the reviewed files; the required tools match this release.")).toHaveLength(1);
    await expectNoA11yViolations(container);

    await user.click(await link("Explore your apps"));
    await waitFor(() => { expect(window.location.pathname).toBe("/apps"); });
    expect(await title("Apps on Studio PC.")).toBeInTheDocument();
  });

  it("shows an actionable failure with the specific exit code and no success next step", async () => {
    const { user, library, container } = renderAt("/rules/full", {
      fullSetup: "absent", fullSetupSuggestedVersion: "v1.2.3",
      fullSetupInstallFailed: true, fullSetupInstallExitCode: 7,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(await button("Yes, install this copy"));
    expect(await screen.findByText("The full setup did not finish. Check what is missing, then try again.")).toBeInTheDocument();
    expect(await screen.findByText("The setup check stopped with code 7.")).toBeInTheDocument();
    expect(screen.getByText("The install did not finish. Check what is still needed, then try again.")).toBeInTheDocument();
    expect(await button("Try again")).toBeEnabled();
    expect(screen.queryByRole("link", { name: "Explore your apps" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Remove this full Vrooli installation" })).toBeNull();
    await expectNoA11yViolations(container);
    await user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews).toHaveLength(2);
    expect(library.fullSetup.confirms).toHaveLength(1);
  });

  it("collapses available transition dependencies and puts blockers first", async () => {
    const { user, container } = renderAt("/rules/full", ready);
    await user.click(await button("Review rollback"));
    const planHeading = await screen.findByRole("heading", { name: "What will happen" });
    const plan = planHeading.closest("section");
    if (!plan) throw new Error("Missing plan section");
    const scope = within(plan);
    const needs = scope.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing needs disclosure");
    expect(needs).not.toHaveAttribute("open");
    expect(scope.getByText("What it needs")).toBeInTheDocument();
    await user.click(scope.getByText("What it needs"));
    expect(needs).toHaveAttribute("open");
    expect(within(needs).getAllByText("Found")).toHaveLength(4);
    await expectNoA11yViolations(container);
    cleanup();

    const blocked = renderAt("/rules/full", ready);
    const field = await screen.findByLabelText("New release tag");
    await blocked.user.type(field, "v1.2.2");
    await blocked.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    const blocker = screen.getByText("Choose a newer release than the one installed now.");
    const now = screen.getByText("Now");
    expect(blocker.compareDocumentPosition(now) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(blocker.closest('[role="alert"]')).not.toBeNull();
    expect(await button("Yes, upgrade this copy")).toBeDisabled();
    const blockedPlan = screen.getByRole("heading", { name: "What will happen" }).closest("section");
    if (!blockedPlan) throw new Error("Missing blocked plan section");
    const blockedNeeds = within(blockedPlan).getByText("What it needs").closest("details");
    if (!blockedNeeds) throw new Error("Missing blocked needs disclosure");
    expect(blockedNeeds).not.toHaveAttribute("open");
    await expectNoA11yViolations(blocked.container);
  });
});
