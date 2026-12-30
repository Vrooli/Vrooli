import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, renderAt, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const ready = { fullSetup: "ready" as const, fullSetupSuggestedVersion: "v1.2.3", fullSetupRetainedVersion: "v1.2.2" };

describe("changing a ready full local copy", () => {
  it("offers upgrade and rollback only when the copy is ready, with no checks or changes until asked", async () => {
    const { container, library } = renderAt("/rules/full", ready);
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(await screen.findByLabelText("New release tag")).toBeInTheDocument();
    expect(await button("Review upgrade")).toBeDisabled();
    expect(await button("Review rollback")).toBeEnabled();
    expect(library.fullSetup.upgradeReviews).toEqual([]);
    expect(library.fullSetup.upgradeConfirms).toEqual([]);
    expect(library.fullSetup.rollbackReviews).toBe(0);
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
    expect(library.fullSetup.verifies).toBe(0);
    await expectNoA11yViolations(container);

    cleanup();
    const waiting = renderAt("/rules/full", { fullSetup: "installed", fullSetupSuggestedVersion: "v1.2.3" });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(screen.queryByLabelText("New release tag")).toBeNull();
    expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review upgrade" })).toBeNull();
    await expectNoA11yViolations(waiting.container);

    cleanup();
    const looked = renderAt("/rules/full", { ...ready, lookOnly: true });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    await looked.user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    expect(await button("Review upgrade")).toBeDisabled();
    expect(await button("Review rollback")).toBeDisabled();
    expect(looked.library.fullSetup.upgradeReviews).toEqual([]);
    expect(looked.library.fullSetup.rollbackReviews).toBe(0);
  });

  it("reviews both sides, cost, ownership, safety and consequences of one exact upgrade", async () => {
    const { user, library, container } = renderAt("/rules/full", ready);
    expect(await title("Installed and checked.")).toBeInTheDocument();
    const field = await screen.findByLabelText("New release tag");
    await user.type(field, "latest");
    expect(await button("Review upgrade")).toBeDisabled();
    await user.clear(field);
    await user.type(field, "v1.2.3-rc.1");
    expect(await button("Review upgrade")).toBeDisabled();
    await user.clear(field);
    await user.type(field, "v1.3.0");
    expect(await button("Review upgrade")).toBeEnabled();
    await user.click(await button("Review upgrade"));

    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Now")).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(0);
    expect(screen.getByText("Changes to")).toBeInTheDocument();
    expect(screen.getByText("v1.3.0")).toBeInTheDocument();
    expect(screen.getByText("Whose copy")).toBeInTheDocument();
    expect(screen.getByText("This account's copy")).toBeInTheDocument();
    expect(screen.getByText("Stays in place")).toBeInTheDocument();
    expect(screen.getByText("Your work, keys and other files")).toBeInTheDocument();
    expect(screen.getByText("Kept for going back")).toBeInTheDocument();
    const costs = screen.getByRole("list", { name: "Measured costs" });
    expect(within(costs).getByText("Download size")).toBeInTheDocument();
    expect(within(costs).getByText("Space used after install")).toBeInTheDocument();
    expect(within(costs).getByText("Space needed on C:")).toBeInTheDocument();
    expect(screen.getAllByText("What it needs").length).toBeGreaterThan(0);
    expect(screen.getByText("What is not known yet")).toBeInTheDocument();
    expect(screen.getByText("What this does not include")).toBeInTheDocument();
    expect(screen.getAllByText("Requires separate approval")).toHaveLength(6);
    const details = screen.getByText("Release and cost details").closest("details");
    if (!details) throw new Error("Missing the cost details");
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText("Decision code")).toBeInTheDocument();
    expect(within(details).getByText("c".repeat(64))).toBeInTheDocument();
    expect(screen.getByText("Nothing changes until you confirm this exact release. The copy you have now will be kept so you can go back.")).toBeInTheDocument();
    expect(library.fullSetup.upgradeReviews).toEqual([{
      sourceId: "signed", version: "v1.3.0", revision: "", publisher: "", profile: "development", noResources: false, runSetup: true,
    }]);
    expect(library.fullSetup.upgradeConfirms).toEqual([]);
    await expectNoA11yViolations(container);

    await user.click(await button("Yes, upgrade this copy"));
    expect(await screen.findByText(/Upgraded the reviewed files to the signed release and kept the previous copy for going back/)).toBeInTheDocument();
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.getAllByText("v1.3.0").length).toBeGreaterThan(0);
    expect(library.fullSetup.upgradeConfirms).toEqual([{
      sourceId: "signed", version: "v1.3.0", revision: "", publisher: "", profile: "development", noResources: false, runSetup: true, reviewSha256: "c".repeat(64),
    }]);
    expect(library.fullSetup.rollbackReviews).toBe(0);
    expect(await button("Review rollback")).toBeEnabled();
  });

  it("reviews restoring only the kept copy with a fresh approval and no release or source choice", async () => {
    const { user, library, container } = renderAt("/rules/full", ready);
    await user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Now")).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(0);
    expect(screen.getByText("Restores")).toBeInTheDocument();
    expect(screen.getByText("v1.2.2")).toBeInTheDocument();
    expect(screen.getByText("Whose copy")).toBeInTheDocument();
    expect(screen.getByText("This account's copy")).toBeInTheDocument();
    expect(screen.getByText("Stays in place")).toBeInTheDocument();
    expect(screen.getByText("Your work, keys and other files")).toBeInTheDocument();
    const costs = screen.getByRole("list", { name: "Measured costs" });
    expect(within(costs).getByText("Copy used")).toBeInTheDocument();
    expect(within(costs).getByText("Already kept on this computer")).toBeInTheDocument();
    expect(screen.queryByLabelText("New release tag")).toBeNull();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.getAllByText("Requires separate approval")).toHaveLength(6);
    expect(screen.getByText("Nothing changes until you confirm this exact copy. Only the kept copy is restored; your work and other files stay.")).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(1);
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
    await expectNoA11yViolations(container);

    await user.click(await button("Yes, restore this copy"));
    expect(await screen.findByText(/Restored the kept copy and preserved app data and unrelated files/)).toBeInTheDocument();
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.rollbackConfirms).toEqual([{ reviewSha256: "e".repeat(64) }]);
    expect(library.fullSetup.upgradeReviews).toEqual([]);
  });

  it("keeps the upgraded release as the kept copy for a later fresh rollback", async () => {
    const { user, library } = renderAt("/rules/full", ready);
    await user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    await user.click(await button("Review upgrade"));
    await user.click(await button("Yes, upgrade this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    await user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Restores")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(screen.getByText("Now")).toBeInTheDocument();
    expect(screen.getAllByText("v1.3.0").length).toBeGreaterThan(0);
    expect(library.fullSetup.rollbackReviews).toBe(1);
    await user.click(await button("Yes, restore this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(0);
    expect(library.fullSetup.rollbackConfirms).toHaveLength(1);
  });

  it("resets a reviewed upgrade when the selected release changes and on cancel", async () => {
    const { user, library } = renderAt("/rules/full", ready);
    const field = await screen.findByLabelText("New release tag");
    await user.type(field, "v1.3.0");
    await user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.clear(field);
    await user.type(field, "v1.3.1");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.upgradeReviews.at(-1)?.version).toBe("v1.3.1");
    await user.click(await button("Leave it as it is"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(await button("Review rollback")).toBeInTheDocument();
    expect(library.fullSetup.upgradeConfirms).toEqual([]);
  });

  it("makes a fresh review when the answer changed before confirming, and recovers from a refused review", async () => {
    const changed = renderAt("/rules/full", { ...ready, fullSetupFailUpgradeConfirmOnce: "The reviewed full setup transition, location, release or cost changed. Review the new plan." });
    await changed.user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    await changed.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await changed.user.click(await button("Yes, upgrade this copy"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The reviewed full setup transition, location, release or cost changed. Review the new plan.");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(changed.library.fullSetup.upgradeConfirms).toEqual([]);
    await changed.user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(changed.library.fullSetup.upgradeReviews).toHaveLength(2);
    await changed.user.click(await button("Yes, upgrade this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(changed.library.fullSetup.upgradeConfirms).toHaveLength(1);
    cleanup();

    const refused = renderAt("/rules/full", { ...ready, fullSetupFailUpgradeReviewOnce: "The release service did not answer." });
    await refused.user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    await refused.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The release service did not answer.");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await refused.user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(refused.library.fullSetup.upgradeReviews).toHaveLength(1);
  });

  it("makes a fresh rollback review when its confirm changed and recovers from a refused rollback review", async () => {
    const changed = renderAt("/rules/full", { ...ready, fullSetupFailRollbackConfirmOnce: "The reviewed full setup rollback, retained generation or files changed. Review the new plan." });
    await changed.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await changed.user.click(await button("Yes, restore this copy"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The reviewed full setup rollback, retained generation or files changed. Review the new plan.");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(changed.library.fullSetup.rollbackConfirms).toEqual([]);
    await changed.user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(changed.library.fullSetup.rollbackReviews).toBe(2);
    await changed.user.click(await button("Yes, restore this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(changed.library.fullSetup.rollbackConfirms).toHaveLength(1);
    cleanup();

    const refused = renderAt("/rules/full", { ...ready, fullSetupFailRollbackReviewOnce: "The kept copy could not be checked right now." });
    await refused.user.click(await button("Review rollback"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The kept copy could not be checked right now.");
    await refused.user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(refused.library.fullSetup.rollbackReviews).toBe(1);
  });

  it("shows blockers and refuses to confirm an older release or a missing kept copy", async () => {
    const older = renderAt("/rules/full", ready);
    await older.user.type(await screen.findByLabelText("New release tag"), "v1.2.2");
    await older.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Choose a newer release than the one installed now.")).toBeInTheDocument();
    expect(screen.getByText(/selected release must be a newer semantic version/)).toBeInTheDocument();
    expect(await button("Yes, upgrade this copy")).toBeDisabled();
    expect(older.library.fullSetup.upgradeConfirms).toEqual([]);
    await expectNoA11yViolations(older.container);

    cleanup();
    const kept = renderAt("/rules/full", { ...ready, fullSetupRetainedVersion: "v1.2.3" });
    await kept.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("This copy is already the kept version.")).toBeInTheDocument();
    expect(screen.getByText(/current installation is already the retained signed generation/)).toBeInTheDocument();
    expect(await button("Yes, restore this copy")).toBeDisabled();
    expect(kept.library.fullSetup.rollbackConfirms).toEqual([]);
    await expectNoA11yViolations(kept.container);
  });

  it("warns about a partial upgrade and lets the person recover by reviewing rollback", async () => {
    const { user, library, container } = renderAt("/rules/full", { ...ready, fullSetupUpgradePartial: true });
    await user.type(await screen.findByLabelText("New release tag"), "v1.3.0");
    await user.click(await button("Review upgrade"));
    await user.click(await button("Yes, upgrade this copy"));
    expect(await screen.findByText(/The full setup upgrade did not complete/)).toBeInTheDocument();
    expect((await screen.findAllByText("The change did not finish. Check what is still there, then review it again or go back.")).length).toBeGreaterThan(0);
    expect(await title("Needs repair.")).toBeInTheDocument();
    expect(await button("Try again")).toBeInTheDocument();
    expect(await button("Review rollback")).toBeEnabled();
    await expectNoA11yViolations(container);

    await user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Restores")).toBeInTheDocument();
    expect(screen.getAllByText("v1.2.3").length).toBeGreaterThan(0);
    expect(screen.getByText("Finishes an interrupted change and restores the kept copy. Your work and other files stay.")).toBeInTheDocument();
    await user.click(await button("Yes, finish this rollback"));
    expect(await screen.findByText(/Restored the kept copy and preserved app data and unrelated files/)).toBeInTheDocument();
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.rollbackConfirms).toHaveLength(1);
  });

  it("names a recovering rollback and a partial rollback without claiming success", async () => {
    const recovered = renderAt("/rules/full", { ...ready, fullSetupRollbackRecovering: true });
    await recovered.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Finishes an interrupted change and restores the kept copy. Your work and other files stay.")).toBeInTheDocument();
    await recovered.user.click(await button("Yes, finish this rollback"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(recovered.library.fullSetup.rollbackConfirms).toHaveLength(1);
    cleanup();

    const partial = renderAt("/rules/full", { ...ready, fullSetupRollbackPartial: true });
    await partial.user.click(await button("Review rollback"));
    await partial.user.click(await button("Yes, restore this copy"));
    expect(await screen.findByText(/Rollback stopped while restoring an exact retained file/)).toBeInTheDocument();
    expect((await screen.findAllByText("The change did not finish. Check what is still there, then review it again or go back.")).length).toBeGreaterThan(0);
    expect(await button("Try again")).toBeInTheDocument();
    expect(partial.library.fullSetup.rollbackConfirms).toHaveLength(1);
    await expectNoA11yViolations(partial.container);
  });

  it("starts rollback with the keyboard and leaves everything unchanged when cancelled", async () => {
    const { user, library } = renderAt("/rules/full", ready);
    const review = await button("Review rollback");
    review.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(1);
    const cancel = await button("Leave it as it is");
    cancel.focus();
    await user.keyboard("{Enter}");
    await waitFor(() => { expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull(); });
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
    expect(library.fullSetup.upgradeConfirms).toEqual([]);
  });
});
