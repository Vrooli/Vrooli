import { forgetKept } from "../hooks/useKept";
import { button, cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

describe("the optional Windows connection", () => {
  it("is reached from house rules and installs only an exact reviewed release", async () => {
    const { user, library, container } = renderAt("/rules/platform");
    expect(await title("Windows connection.")).toBeInTheDocument();
    expect((await screen.findAllByText(/does not add automatic remote access/i)).length).toBe(1);
    expect((await screen.findAllByText(/approved inventory/i)).length).toBeGreaterThan(0);
    expect((await screen.findAllByText(/Apps that work offline keep working without it/)).length).toBe(1);
    expect(screen.queryByText(/fixes the minimal setup/i)).toBeNull();
    expect(screen.queryByText(/Not linking another computer/i)).toBeNull();
    expect(await screen.findByText(/No recommended release is available for this app/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Release tag")).toBeNull();
    await expectNoA11yViolations(container);
    await user.click(await button("Enter a release tag"));
    await user.type(await screen.findByLabelText("Release tag"), "v1.2.3");
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(await screen.findByText("Small runtime")).toBeInTheDocument();
    expect(screen.getByText("Download size")).toBeInTheDocument();
    expect(screen.getByText("Space used after install")).toBeInTheDocument();
    expect(await screen.findByText("20 MB")).toBeInTheDocument();
    expect(await screen.findByText(/needed, including/)).toBeInTheDocument();
    expect(await screen.findByText("Nothing is installed until you confirm this exact release.")).toBeInTheDocument();
    expect(library.managed.confirms).toEqual([]);
    await user.click(await button("Yes, install this release"));
    expect(await screen.findByText("Done. The release is checked for this account.")).toBeInTheDocument();
    expect(library.managed.state).toBe("installed");
    expect(library.managed.confirms).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed", reviewSha256: "d".repeat(64) }]);
  });

  it("offers repair and going back with reasons for unavailable choices", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "damaged" });
    expect(await title("Needs repair")).toBeInTheDocument();
    expect(await screen.findByText("Repair the selected release before changing versions.")).toBeInTheDocument();
    await user.click(await button("Review repair"));
    expect(await screen.findByText("Restores only the selected release")).toBeInTheDocument();
    expect(await screen.findByText("Only the selected release is restored. Your choice of version stays the same.")).toBeInTheDocument();
    await user.click(await button("Yes, repair this release"));
    await waitFor(() => { expect(library.managed.confirms).toHaveLength(1); });
    expect(library.managed.confirms[0]?.repair).toBe(true);
    expect(library.managed.confirms[0]?.version).toBe("v1.2.3");
  });

  it("goes back only to the kept checked release and shows both identities", async () => {
    const { user, library, container } = renderAt("/rules/platform", { managed: "installed" });
    expect(await title("Installed and checked")).toBeInTheDocument();
    await user.click(await button("Review going back"));
    expect(await screen.findByRole("heading", { name: "Go back to the kept release." })).toBeInTheDocument();
    expect((await screen.findAllByText(/v1.2.3/)).length).toBeGreaterThan(0);
    expect((await screen.findAllByText(/v1.1.0/)).length).toBeGreaterThan(0);
    await expectNoA11yViolations(container);
    await user.click(await button("Yes, go back to this release"));
    expect(await screen.findByText("Done. The earlier release is checked for this account.")).toBeInTheDocument();
    expect(library.managed.rollbackConfirms).toHaveLength(1);
    expect(library.managed.currentVersion).toBe("v1.1.0");
  });


  it("removes the verified managed runtime only after separate explicit approval and keeps app data", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "installed" });
    await user.click(await button("Review removing the runtime"));
    expect(await screen.findByRole("heading", { name: "Remove the managed connection." })).toBeInTheDocument();
    expect((await screen.findAllByText(/Your work and keys/)).length).toBeGreaterThan(0);
    expect(await button("Remove this managed runtime")).toBeDisabled();
    expect(library.managed.removalConfirms).toEqual([]);
    await user.click(await screen.findByLabelText("I understand this permanently removes the verified managed runtime entries listed above"));
    await user.click(await button("Remove this managed runtime"));
    expect((await screen.findAllByText("Removed the verified managed runtime and kept your apps' data.")).length).toBeGreaterThan(0);
    expect(library.managed.removalConfirms).toEqual([{ reviewSha256: "d".repeat(64), approveIrreversible: true }]);
    expect(library.managed.state).toBe("none");
  });

  it("shows a partial managed runtime removal and retries the same frozen review only after approval", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "installed", managedRemoval: "partial" });
    await user.click(await button("Review removing the runtime"));
    await user.click(await screen.findByLabelText("I understand this permanently removes the verified managed runtime entries listed above"));
    await user.click(await button("Remove this managed runtime"));
    expect(await screen.findByText(/Removal stopped partway/)).toBeInTheDocument();
    expect((await screen.findAllByText(/Retained earlier runtime/)).length).toBeGreaterThan(0);
    expect(await button("Try the same removal again")).toBeDisabled();
    expect(library.managed.removalConfirms).toHaveLength(1);
    await user.click(await screen.findByLabelText("I approve trying the same frozen removal again"));
    await user.click(await button("Try the same removal again"));
    await waitFor(() => { expect(library.managed.removalConfirms).toHaveLength(2); });
  });
  it("keeps an existing full installation separate and never offers to replace it", async () => {
    renderAt("/rules/platform", { managed: "external" });
    expect(await title("Kept separate")).toBeInTheDocument();
    expect((await screen.findAllByText(/already has a different installation/i)).length).toBeGreaterThan(0);
    expect(screen.queryByLabelText("Release tag")).toBeNull();
    expect(screen.queryByRole("button", { name: /Review/ })).toBeNull();
  });

  it("offers the release recorded for this app without asking for a tag", async () => {
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3" });
    expect(await screen.findByText("Recommended release")).toBeInTheDocument();
    expect(screen.queryByLabelText("Release tag")).toBeNull();
    expect(await screen.findByText("The release that came with this app.")).toBeInTheDocument();
    const review = await button("Review install");
    expect(review).toBeEnabled();
    await user.click(review);
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed" }]);
  });

  it("keeps a developer's alternate exact tag behind the advanced action", async () => {
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3" });
    await user.click(await button("Use a different release tag"));
    const field = await screen.findByLabelText("Release tag");
    expect(field).toHaveValue("v1.2.3");
    await user.clear(field);
    await user.type(field, "v1.2.4");
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.2.4", repair: false, sourceId: "signed" }]);
    expect(screen.getByRole("button", { name: "Use v1.2.3" })).toBeInTheDocument();
  });

  it("recommends an update when the app's release differs from the installed runtime", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "installed", managedSuggestedVersion: "v1.2.4" });
    expect(await screen.findByText("Recommended update")).toBeInTheDocument();
    expect(screen.queryByLabelText("Release tag")).toBeNull();
    await user.click(await button("Review update"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.2.4", repair: false, sourceId: "signed" }]);
  });

  it("does not offer a duplicate update when the installed runtime is already the app's release", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "installed", managedSuggestedVersion: "v1.2.3" });
    expect(await screen.findByText(/You already have the recommended release/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review update" })).toBeNull();
    await user.click(await button("Use a different release tag"));
    const field = await screen.findByLabelText("Release tag");
    expect(field).toHaveValue("");
    await user.type(field, "v1.3.0");
    await user.click(await button("Review update"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.3.0", repair: false, sourceId: "signed" }]);
  });

  it("offers a retry for a failed review of the selected state", async () => {
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", managedFailReviewOnce: "The release service did not answer." });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The release service did not answer.");
    await user.click(await button("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.2.3", repair: false, sourceId: "signed" }]);
  });

  it("offers the signed release locations as segmented choices without clipping", async () => {
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3" });
    const signed = await screen.findByRole("radio", { name: "Vrooli release" });
    const media = screen.getByRole("radio", { name: "Files on this PC" });
    expect(signed).toBeChecked();
    await user.click(media);
    expect(media).toBeChecked();
    expect(await screen.findByText("Uses signed release files already on this computer.")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews[0]?.sourceId).toBe("media");
  });

  it("explains that offline apps do not need it and turns choices off where a person may only look", async () => {
    const { user, library } = renderAt("/rules/platform", { managed: "installed", lookOnly: true });
    expect(await title("Installed and checked")).toBeInTheDocument();
    await user.click(await button("Enter a release tag"));
    const field = await screen.findByLabelText("Release tag");
    await user.type(field, "v1.3.0");
    expect(await button("Review update")).toBeDisabled();
    expect(await screen.findByText(/You may only look here/)).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([]);
    await user.click(await link("‹ House rules"));
    expect(await screen.findByRole("link", { name: "Windows connection" })).toBeInTheDocument();
  });
});
