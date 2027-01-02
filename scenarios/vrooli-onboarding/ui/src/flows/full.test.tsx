import { forgetKept } from "../hooks/useKept";
import { cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const submit = (name: string | RegExp) => screen.findByRole("button", { name });

describe("the optional full local setup", () => {
  it("offers three clear ways from the first screen and from house rules without replacing the small setup", async () => {
    const first = renderAt("/welcome");
    expect(await title("Put this computer to work.")).toBeInTheDocument();
    expect(await link("Look around")).toBeInTheDocument();
    await first.user.click(await link("Other ways to run Vrooli"));
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    expect(await link(/^Apps on demand/)).toHaveTextContent("Recommended");
    expect(await link(/^Windows connection/)).toHaveTextContent("small helper for this Windows account's approved inventory");
    expect(await link(/^Windows connection/)).toHaveTextContent("does not add automatic remote access");
    expect(await link(/^Full local Vrooli/)).toHaveTextContent("optional developer setup");
    expect(await link(/^Full local Vrooli/)).toHaveTextContent("much more space");
    expect(await link(/^Full local Vrooli/)).not.toHaveTextContent("Installs the complete Vrooli");
    expect(screen.queryByRole("navigation")).toBeNull();
    await expectNoA11yViolations(first.container);

    await first.user.click(await link(/^Full local Vrooli/));
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    expect(screen.queryByRole("navigation")).toBeNull();
    await first.user.click(await link(/Ways to run Vrooli/));
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    cleanup();

    const rules = renderAt("/rules");
    await rules.user.click(await link("Ways to run Vrooli"));
    expect(await title("Choose how Vrooli runs.")).toBeInTheDocument();
    expect(screen.getByRole("navigation")).toBeInTheDocument();
    await rules.user.click(await link(/^Windows connection/));
    expect(await title("Windows connection.")).toBeInTheDocument();
    await expectNoA11yViolations(rules.container);
  });

  it("refuses a computer that cannot take the full copy without offering to install", async () => {
    const { container } = renderAt("/rules/full", { fullSetup: "unsupported" });
    expect(await title("Not for this computer.")).toBeInTheDocument();
    expect(await screen.findByText(/This computer is not in the supported release list\./)).toBeInTheDocument();
    expect(screen.getByText("This computer is Linux (ARM64).")).toBeInTheDocument();
    expect(screen.queryByText(/linux arm64/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Enter a release tag" })).toBeNull();
    expect(screen.queryByRole("button", { name: /install this copy/i })).toBeNull();
    await expectNoA11yViolations(container);
  });

  it("requires a recommended release or an exact release tag before review", async () => {
    const { user, library, container } = renderAt("/rules/full");
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    expect(screen.getByText("This computer is Windows (64-bit).")).toBeInTheDocument();
    expect(screen.getAllByText(/Vrooli isn’t installed in full for this account/)).toHaveLength(1);
    expect(screen.queryByText(/No full local Vrooli installation is recorded/)).toBeNull();
    expect(screen.getByText(/No recommended release is available here/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    await user.click(await submit("Enter a release tag"));
    const field = await screen.findByLabelText("Release tag");
    await user.type(field, "latest");
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    await user.clear(field);
    await user.type(field, "v1.3.0");
    expect(await submit("Review install")).toBeEnabled();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews).toEqual([{ sourceId: "signed", version: "v1.3.0", revision: "", publisher: "", profile: "production", noResources: false, runSetup: true }]);
    await expectNoA11yViolations(container);
  });

  it("measures known and unknown needs and confirms only the values that were reviewed", async () => {
    const { user, library, container } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupTwoSources: true });
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    expect(await screen.findByText("Recommended release")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "For everyday use" })).toBeChecked();
    expect(screen.getByText("Run Vrooli apps. Setup checks its tools against this release.")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Vrooli release files" })).toBeChecked();
    await user.click(screen.getByText("More choices"));
    expect(screen.getByLabelText("Check Vrooli after install")).toBeChecked();
    expect(screen.getByLabelText("Leave out extra prebuilt files")).not.toBeChecked();

    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect((await screen.findAllByText("v1.2.3")).length).toBeGreaterThan(0);
    const costs = screen.getByRole("list", { name: "Measured costs" });
    expect(within(costs).getByText("Download size")).toBeInTheDocument();
    expect(within(costs).getByText("Space used after install")).toBeInTheDocument();
    expect(within(costs).getByText("Space needed on C:")).toBeInTheDocument();
    expect(within(costs).getByText(/Includes 50 MB kept free/)).toBeInTheDocument();
    expect(within(costs).getByText(/128 GB free now/)).toBeInTheDocument();
    const details = screen.getByText("Release and cost details").closest("details");
    if (!details) throw new Error("Missing the cost details");
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText("Decision code")).toBeInTheDocument();
    expect(within(details).getByText("f".repeat(64))).toBeInTheDocument();
    expect(screen.getByText("What it needs")).toBeInTheDocument();
    const needs = screen.getByText("What it needs").closest("details");
    if (!needs) throw new Error("Missing the needs list");
    expect(within(needs).getByText("Git")).toBeInTheDocument();
    expect(within(needs).getByText("Go")).toBeInTheDocument();
    expect(within(needs).getByText("Node")).toBeInTheDocument();
    expect(within(needs).getByText("Pnpm")).toBeInTheDocument();
    expect(within(needs).getAllByText("Needed for the everyday setup.")).toHaveLength(4);
    expect(within(needs).getAllByText("Found")).toHaveLength(4);
    const proof = within(needs).getByText("Raw check details").closest("details");
    if (!proof) throw new Error("Missing the dependency proof");
    expect(proof).not.toHaveAttribute("open");
    expect(within(proof).getAllByText("profile production bootstrap tools")).toHaveLength(4);
    expect(within(proof).getByText("C:\\Program Files\\Git\\cmd\\git.exe")).toBeInTheDocument();
    expect(screen.queryByText(/\/usr\/bin\/git/)).toBeNull();
    expect(screen.queryByText(/\/home\/person/)).toBeNull();
    expect(screen.getByText("What is not known yet")).toBeInTheDocument();
    expect(screen.getByText("temporary release download and staging")).toBeInTheDocument();
    expect(screen.getByText(/streams verified release assets to the system temporary directory/)).toBeInTheDocument();
    expect(screen.getByText("What this does not include")).toBeInTheDocument();
    expect(screen.getByText(/Creating or registering a background service or scheduled task/)).toBeInTheDocument();
    expect(screen.getByText("PATH is not changed by this operation.")).toBeInTheDocument();
    expect(screen.getByText(/Registering the Windows operator boot task/)).toBeInTheDocument();
    expect(screen.getAllByText("Requires separate approval")).toHaveLength(6);
    expect(screen.getByText("Nothing is installed until you confirm this exact release.")).toBeInTheDocument();
    expect(screen.getByText("Removing it later")).toBeInTheDocument();
    expect(screen.getByText(/Removal is reviewed separately/)).toBeInTheDocument();
    expect(screen.getByText("You’ll approve removal separately.")).toBeInTheDocument();
    expect(screen.getByText("Your work and app data stay.")).toBeInTheDocument();
    expect(screen.getByText(/Vrooli checks its installation records/)).toBeInTheDocument();
    await expectNoA11yViolations(container);

    // Changing a choice drops the old plan. The next review uses the new values.
    await user.click(screen.getByRole("radio", { name: "Files on this computer" }));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(library.fullSetup.confirms).toEqual([]);
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)?.sourceId).toBe("media");

    await user.click(screen.getByRole("radio", { name: "For development" }));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)?.profile).toBe("development");

    await user.click(screen.getByRole("radio", { name: "For everyday use" }));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)?.profile).toBe("production");

    if (screen.queryByLabelText("Leave out extra prebuilt files") === null) await user.click(screen.getByText("More choices"));
    await user.click(screen.getByLabelText("Leave out extra prebuilt files"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    const reviewed = library.fullSetup.reviews.at(-1);
    expect(reviewed).toMatchObject({ sourceId: "media", version: "v1.2.3", profile: "production", noResources: true, runSetup: true });

    await user.click(await submit("Yes, install this copy"));
    expect(await screen.findByText(/Installed the reviewed files; the required tools match this release\./)).toBeInTheDocument();
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.state).toBe("ready");
    expect(library.fullSetup.confirms).toEqual([{ ...reviewed, reviewSha256: "f".repeat(64) }]);
    expect(screen.queryByText(/Setup ran and finished with code/)).toBeNull();
    expect(screen.queryByText(/The setup check stopped with code/)).toBeNull();
    expect(screen.getAllByText("For everyday use").length).toBeGreaterThan(0);
    const explore = await link("Explore your apps");
    expect(explore).toHaveAttribute("href", "/apps");
    const removal = await screen.findAllByRole("link", { name: "Remove this full Vrooli installation" });
    expect(removal).toHaveLength(1);
    const onlyRemoval = removal[0];
    if (!onlyRemoval) throw new Error("Missing the one removal link");
    expect(onlyRemoval).toHaveAttribute("href", "/rules/leaving");
    expect(explore.compareDocumentPosition(onlyRemoval) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getAllByText(/The desktop app stays/).length).toBeGreaterThan(0);
    await expectNoA11yViolations(container);
  });

  it("reports installed files without claiming the setup is ready when a known tool is missing", async () => {
    const { user, library, container } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupMissingDeps: true });
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getAllByText("Missing").length).toBeGreaterThan(0);
    expect(screen.getByText("Git")).toBeInTheDocument();
    expect(screen.getAllByText("Needed for the everyday setup. Not found on this computer.").length).toBeGreaterThan(0);
    expect(screen.getAllByText(/not found on PATH/).length).toBeGreaterThan(0);
    await user.click(await submit("Yes, install this copy"));
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect((await screen.findAllByText(/some required tools are missing or do not match this release/i)).length).toBeGreaterThan(0);
    expect((await screen.findAllByText(/Tools to install or update: Git/i)).length).toBeGreaterThan(0);
    expect(screen.getAllByText("Needed for the everyday setup. Not found on this computer.").length).toBeGreaterThan(0);
    expect(screen.getAllByText(/profile production bootstrap tools/).length).toBeGreaterThan(0);
    const paths = screen.getByText("Installation paths").closest("details");
    if (!paths) throw new Error("Missing the installation paths");
    expect(paths).not.toHaveAttribute("open");
    expect(within(paths).getByText("C:\\Users\\person\\.vrooli\\bin\\vrooli.exe")).toBeInTheDocument();
    expect(screen.queryByText(/\/home\/person/)).toBeNull();
    expect(screen.getByText("What was checked")).toBeInTheDocument();
    expect(screen.getByText("Vrooli CLI")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Run the setup check" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review check" })).toBeNull();
    await expectNoA11yViolations(container);
    await user.click(await submit("Check again"));
    await waitFor(() => { expect(library.fullSetup.verifies).toBe(1); });
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
  });

  it("shows a blocker and refuses to confirm while something is in the way", async () => {
    const { user, library, container } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupBlockedPlan: true });
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect((await screen.findAllByText(/chosen source folder already exists/)).length).toBeGreaterThan(0);
    expect(await submit("Yes, install this copy")).toBeDisabled();
    expect(library.fullSetup.confirms).toEqual([]);
    await expectNoA11yViolations(container);
  });

  it("keeps an existing installation separate and does not offer to replace it", async () => {
    const { container } = renderAt("/rules/full", { fullSetup: "conflict", fullSetupSuggestedVersion: "v1.2.3" });
    expect(await title("Kept separate.")).toBeInTheDocument();
    expect((await screen.findAllByText(/different or legacy installation/i)).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Yes, install this copy" })).toBeNull();
    await expectNoA11yViolations(container);
  });

  it("keeps the small Windows connection separate and never offers to replace it", async () => {
    const { container } = renderAt("/rules/full", { fullSetup: "managed-minimal", fullSetupSuggestedVersion: "v1.2.3" });
    expect(await title("Kept separate.")).toBeInTheDocument();
    expect((await screen.findAllByText(/minimal managed runtime/i)).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Yes, install this copy" })).toBeNull();
    await expectNoA11yViolations(container);
  });

  it("retries a failed review with the same values and clears a plan when the answer changes", async () => {
    const { user, library } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupFailReviewOnce: "The release service did not answer." });
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The release service did not answer.");
    await user.click(await submit("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews).toHaveLength(1);
  });

  it("makes a fresh review after a confirm is refused as changed", async () => {
    const { user, library } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupFailConfirmOnce: "The setup changed while you were reading." });
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(await submit("Yes, install this copy"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The setup changed while you were reading.");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(library.fullSetup.confirms).toEqual([]);
    await user.click(await submit("Try again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews).toHaveLength(2);
    await user.click(await submit("Yes, install this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.confirms).toHaveLength(1);
  });

  it("clears a reviewed plan when setup options or the release tag change", async () => {
    const { user, library } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3" });
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(screen.getByText("More choices"));
    await user.click(screen.getByLabelText("Check Vrooli after install"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)).toMatchObject({ runSetup: false });
    await user.click(await submit("Use a different release tag"));
    const field = await screen.findByLabelText("Release tag");
    expect(field).toHaveValue("v1.2.3");
    await user.clear(field);
    await user.type(field, "v1.2.3-rc.1");
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    await user.clear(field);
    await user.type(field, "v1.4.0");
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    const reviewed = library.fullSetup.reviews.at(-1);
    expect(reviewed).toMatchObject({ version: "v1.4.0", runSetup: false, profile: "production" });
    await user.click(await submit("Yes, install this copy"));
    expect(await title("Vrooli files installed.")).toBeInTheDocument();
    expect(screen.getByText("Run setup to check the tools this copy needs.")).toBeInTheDocument();
    expect(screen.getAllByText("Setup was not run, so the tools were not checked.")).toHaveLength(1);
    expect(screen.queryByText(/The setup step was not run/)).toBeNull();
    expect(library.fullSetup.state).toBe("installed");
    expect(library.fullSetup.confirms).toEqual([{ ...reviewed, reviewSha256: "f".repeat(64) }]);
    expect(screen.queryByText(/Setup ran and finished/)).toBeNull();
    expect(screen.queryByText(/Installed and checked/)).toBeNull();
    expect(await submit("Review check")).toBeEnabled();
    expect(await link("Remove this full Vrooli installation")).toHaveAttribute("href", "/rules/leaving");
  });

  it("offers to finish an interrupted copy and to repair damaged files", async () => {
    const recovered = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupRecovering: true });
    await recovered.user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Completes the interrupted install")).toBeInTheDocument();
    expect(screen.getByText("Completes the interrupted install from the same reviewed plan. Your work stays where it is.")).toBeInTheDocument();
    await recovered.user.click(await submit("Yes, finish this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(recovered.library.fullSetup.confirms).toHaveLength(1);
    cleanup();
    const damaged = renderAt("/rules/full", { fullSetup: "damaged", fullSetupSuggestedVersion: "v1.2.3" });
    expect(await title("Needs repair.")).toBeInTheDocument();
    expect((await screen.findAllByText(/missing or inaccessible file/)).length).toBeGreaterThan(0);
    expect(screen.getByText("Vrooli CLI")).toBeInTheDocument();
    await damaged.user.click(await submit("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Completes or repairs the earlier copy")).toBeInTheDocument();
    await damaged.user.click(await submit("Yes, repair this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
  });

  it("shows an incomplete removal record without hiding the warning", async () => {
    const { container } = renderAt("/rules/full", { fullSetup: "ready", fullSetupSuggestedVersion: "v1.2.3", fullSetupRemovalIncomplete: true });
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(await screen.findByText(/Some installed paths are missing from the ownership record/)).toBeInTheDocument();
    expect(screen.getByText("Removing it later may need its own steps for: C:\\Users\\person\\.vrooli\\source.")).toBeInTheDocument();
    expect(screen.queryByText(/\/home\/person/)).toBeNull();
    expect(await link("Remove this full Vrooli installation")).toHaveAttribute("href", "/rules/leaving");
    await expectNoA11yViolations(container);
  });

  it("changes setup type and release source with the arrow keys and turns choices off for a look-only visitor", async () => {
    const { user, library, container } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupTwoSources: true });
    const development = await screen.findByRole("radio", { name: "For development" });
    development.focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "For everyday use" })).toBeChecked();
    expect(screen.getByText("Run Vrooli apps. Setup checks its tools against this release.")).toBeInTheDocument();
    const signed = screen.getByRole("radio", { name: "Vrooli release files" });
    signed.focus();
    await user.keyboard("{ArrowRight}");
    expect(screen.getByRole("radio", { name: "Files on this computer" })).toBeChecked();
    expect(await screen.findByText("Uses signed release files already on this computer.")).toBeInTheDocument();
    await expectNoA11yViolations(container);
    cleanup();
    const looked = renderAt("/rules/full", { lookOnly: true, fullSetupSuggestedVersion: "v1.2.3" });
    expect(await submit("Review install")).toBeDisabled();
    expect(looked.library.fullSetup.reviews).toEqual([]);
    expect(library.fullSetup.reviews).toEqual([]);
  });
});
