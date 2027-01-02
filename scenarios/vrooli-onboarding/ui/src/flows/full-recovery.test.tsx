import { forgetKept } from "../hooks/useKept";
import { FakeLibrary, cleanup, expectNoA11yViolations, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const ready = { fullSetup: "ready" as const, fullSetupSuggestedVersion: "v1.2.3" };
const interruptedPartial = {
  fullSetup: "partial" as const,
  fullSetupSuggestedVersion: "v1.2.3",
  fullSetupPendingOperation: "upgrade" as const,
  fullSetupRetainedVersion: "v1.2.2",
};

describe("reopening a full local copy after an interruption", () => {
  it("offers the actual rollback recovery from freshly fetched status after closing and reopening", async () => {
    const library = new FakeLibrary(interruptedPartial);
    const first = renderAt("/rules/full", library);
    expect(await title("Part of an earlier install.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Finish the earlier change" })).toBeInTheDocument();
    expect(screen.getByText("An upgrade did not finish. Review going back to the kept copy to restore it. Nothing changes until you confirm.")).toBeInTheDocument();
    expect(await button("Review rollback")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review upgrade" })).toBeNull();
    expect(screen.queryByLabelText("New release tag")).toBeNull();
    expect(library.fullSetup.setupReads).toBe(1);
    expect(library.fullSetup.rollbackReviews).toBe(0);
    await expectNoA11yViolations(first.container);
    cleanup();

    const again = renderAt("/rules/full", library);
    expect(await title("Part of an earlier install.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Finish the earlier change" })).toBeInTheDocument();
    expect(await button("Review rollback")).toBeEnabled();
    expect(library.fullSetup.setupReads).toBe(2);
    expect(library.fullSetup.rollbackReviews).toBe(0);
    await again.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Now")).toBeInTheDocument();
    expect(screen.getByText("v1.2.3")).toBeInTheDocument();
    expect(screen.getByText("Restores")).toBeInTheDocument();
    expect(screen.getByText("v1.2.2")).toBeInTheDocument();
    expect(screen.getByText("Finishes an interrupted change and restores the kept copy. Your work and other files stay.")).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(1);
    await expectNoA11yViolations(again.container);
    await again.user.click(await button("Yes, finish this rollback"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.rollbackConfirms).toHaveLength(1);
    expect(screen.getAllByText("v1.2.2").length).toBeGreaterThan(0);
  });

  it("offers no rollback action to a new customer with no predecessor, but keeps it for a retained copy", async () => {
    const fresh = renderAt("/rules/full", { ...ready, fullSetupRetainedVersion: "" });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
    expect(screen.queryByText("Go back to the kept copy")).toBeNull();
    expect(await screen.findByLabelText("New release tag")).toBeInTheDocument();
    expect(await button("Review upgrade")).toBeDisabled();
    expect(fresh.library.fullSetup.rollbackReviews).toBe(0);
    await expectNoA11yViolations(fresh.container);
    cleanup();

    const kept = renderAt("/rules/full", { ...ready, fullSetupRetainedVersion: "v1.2.2" });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.getByText("Go back to the kept copy")).toBeInTheDocument();
    await kept.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(kept.library.fullSetup.rollbackReviews).toBe(1);
  });

  it("gives a clear way forward when an interrupted copy has no readable kept copy", async () => {
    const { user, library, container } = renderAt("/rules/full", { ...interruptedPartial, fullSetupRetainedVersion: "" });
    expect(await title("Part of an earlier install.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Finish the earlier change" })).toBeInTheDocument();
    expect(screen.getByText("An earlier change did not finish, and the kept copy is not available to restore. Nothing was changed. Check again.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review upgrade" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(library.fullSetup.rollbackReviews).toBe(0);
    await expectNoA11yViolations(container);
    await user.click(await button("Check again"));
    await waitFor(() => { expect(library.fullSetup.verifies).toBe(1); });
    expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
  });

  it("explains corrupt or unavailable recovery status without offering speculative actions", async () => {
    const cases: [string, RegExp][] = [
      ["transition-record-unreadable", /The record of the last change could not be read/],
      ["transition-history-unreadable", /The history of earlier changes could not be read/],
      ["retained-generation-unavailable", /The kept copy could not be found/],
      ["retained-generation-unreadable", /The kept copy could not be read/],
      ["something-else", /The earlier copy could not be checked/],
    ];
    for (const [code, words] of cases) {
      const { container, library } = renderAt("/rules/full", { ...ready, fullSetupRecoveryProblem: code });
      expect(await title("Installed and checked.")).toBeInTheDocument();
      expect(await screen.findByRole("heading", { name: "Earlier change needs checking" })).toBeInTheDocument();
      expect(await screen.findByText(words)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Review upgrade" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
      expect(library.fullSetup.rollbackReviews).toBe(0);
      expect(library.fullSetup.upgradeReviews).toEqual([]);
      await expectNoA11yViolations(container);
      cleanup();
    }

    const pendingProblem = renderAt("/rules/full", { ...interruptedPartial, fullSetupRecoveryProblem: "retained-generation-unavailable" });
    expect(await screen.findByRole("heading", { name: "Earlier change needs checking" })).toBeInTheDocument();
    expect(await screen.findByText(/The kept copy could not be found/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review rollback" })).toBeNull();
    expect(pendingProblem.library.fullSetup.rollbackReviews).toBe(0);
  });

  it("requires a fresh review after checking again or reopening, and after the plan changes", async () => {
    const library = new FakeLibrary({ ...ready, fullSetupRetainedVersion: "v1.2.2" });
    const view = renderAt("/rules/full", library);
    await view.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(1);
    await view.user.click(await button("Check again"));
    await waitFor(() => { expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull(); });
    expect(library.fullSetup.verifies).toBe(1);
    expect(library.fullSetup.rollbackReviews).toBe(1);
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
    await view.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(2);
    const readsBeforeReopen = library.fullSetup.setupReads;
    cleanup();

    const reopened = renderAt("/rules/full", library);
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(library.fullSetup.setupReads).toBeGreaterThan(readsBeforeReopen);
    expect(library.fullSetup.rollbackReviews).toBe(2);
    await reopened.user.click(await button("Review rollback"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.rollbackReviews).toBe(3);
    cleanup();

    const upgrade = renderAt("/rules/full", ready);
    const field = await screen.findByLabelText("New release tag");
    await upgrade.user.type(field, "v1.3.0");
    await upgrade.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await upgrade.user.click(await button("Check again"));
    await waitFor(() => { expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull(); });
    expect(upgrade.library.fullSetup.upgradeReviews).toHaveLength(1);
    await upgrade.user.clear(field);
    await upgrade.user.type(field, "v1.3.1");
    await upgrade.user.click(await button("Review upgrade"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(upgrade.library.fullSetup.upgradeReviews.at(-1)?.version).toBe("v1.3.1");
    expect(upgrade.library.fullSetup.upgradeConfirms).toEqual([]);
  });

  it("keeps recovery review read-only for a visitor who may only look", async () => {
    const { container, library } = renderAt("/rules/full", { ...interruptedPartial, lookOnly: true });
    expect(await title("Part of an earlier install.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Finish the earlier change" })).toBeInTheDocument();
    expect(await button("Review rollback")).toBeDisabled();
    expect(library.fullSetup.rollbackReviews).toBe(0);
    expect(library.fullSetup.rollbackConfirms).toEqual([]);
    expect(library.fullSetup.upgradeReviews).toEqual([]);
    await expectNoA11yViolations(container);
  });

  it("keeps existing upgrade controls hidden while an interrupted recovery is pending", async () => {
    const { container, library } = renderAt("/rules/full", interruptedPartial);
    expect(await title("Part of an earlier install.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Finish the earlier change" })).toBeInTheDocument();
    expect(await button("Review rollback")).toBeEnabled();
    expect(screen.queryByLabelText("New release tag")).toBeNull();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review upgrade" })).toBeNull();
    expect(library.fullSetup.upgradeReviews).toEqual([]);
    expect(library.fullSetup.rollbackReviews).toBe(0);
    await expectNoA11yViolations(container);
  });
});
