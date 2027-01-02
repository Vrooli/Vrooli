import { forgetKept } from "../hooks/useKept";
import { FakeLibrary, cleanup, expectNoA11yViolations, link, renderAt, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });

describe("verified full setup states", () => {
  it("finishes setup for a files-only copy with the same release and setup type", async () => {
    const { user, library, container } = renderAt("/rules/full", {
      fullSetup: "installed", fullSetupFilesOnly: true, fullSetupSuggestedVersion: "v1.2.3",
    });
    expect(await title("Vrooli files installed.")).toBeInTheDocument();
    expect(screen.getByText("Run setup to check the tools this copy needs.")).toBeInTheDocument();
    expect(screen.queryByText(/Full setup includes the source code/)).toBeNull();
    expect(screen.queryByText("Installed and checked.")).toBeNull();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByText(/Tools to install or update/)).toBeNull();
    expect(await link("Remove this full Vrooli installation")).toHaveAttribute("href", "/rules/leaving");
    const finishHeading = await screen.findByRole("heading", { name: "Run the setup check" });
    const finish = finishHeading.closest("section");
    if (!finish) throw new Error("Missing finish setup section");
    expect(finish).toBeInTheDocument();
    expect(within(finish).getByText("v1.2.3")).toBeInTheDocument();
    expect(within(finish).getByText("For development")).toBeInTheDocument();
    expect(finish.compareDocumentPosition(screen.getByRole("region", { name: "On this computer now" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await expectNoA11yViolations(container);

    await user.click(await button("Review check"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Completes or repairs the earlier copy")).toBeInTheDocument();
    expect(library.fullSetup.reviews).toEqual([{
      sourceId: "signed", version: "v1.2.3", revision: "", publisher: "",
      profile: "development", noResources: false, runSetup: true,
    }]);
    await user.click(await button("Yes, repair this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.state).toBe("ready");
    expect(await link("Explore your apps")).toHaveAttribute("href", "/apps");
  });

  it("reopens a setup-failed copy honestly and retries the same reviewed setup", async () => {
    const library = new FakeLibrary({ fullSetup: "setup-failed", fullSetupSuggestedVersion: "v1.2.3" });
    const first = renderAt("/rules/full", library);
    expect(await title("Setup check stopped.")).toBeInTheDocument();
    expect(screen.getByText("The files are intact, but the setup check stopped. Review the same setup to check the tools again, or remove this installation.")).toBeInTheDocument();
    expect(screen.getAllByText("Exit code: 2.")).toHaveLength(1);
    expect(screen.queryByText(/installed, verified and owned|optional setup process exited/)).toBeNull();
    expect(screen.queryByRole("heading", { name: "What is in the way" })).toBeNull();
    expect(screen.queryByText("Installed and checked.")).toBeNull();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(await link("Remove this full Vrooli installation")).toHaveAttribute("href", "/rules/leaving");
    expect(await button("Review check again")).toBeEnabled();
    expect(library.fullSetup.reviews).toEqual([]);
    expect(library.fullSetup.confirms).toEqual([]);
    await expectNoA11yViolations(first.container);
    cleanup();

    const again = renderAt("/rules/full", library);
    expect(await title("Setup check stopped.")).toBeInTheDocument();
    expect(library.fullSetup.setupReads).toBe(2);
    await again.user.click(await button("Review check again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Completes the interrupted install")).toBeInTheDocument();
    expect(library.fullSetup.reviews).toEqual([{
      sourceId: "signed", version: "v1.2.3", revision: "", publisher: "",
      profile: "development", noResources: false, runSetup: true,
    }]);
    await again.user.click(await button("Yes, finish this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.state).toBe("ready");
  });

  it("blocks a changed retry of a pending setup failure instead of replacing it", async () => {
    const { user, library } = renderAt("/rules/full", {
      fullSetup: "setup-failed", fullSetupSuggestedVersion: "v1.2.3", fullSetupTwoSources: true,
    });
    expect(await title("Setup check stopped.")).toBeInTheDocument();
    await user.click(await screen.findByRole("radio", { name: "Files on this computer" }));
    await user.click(await button("Review check again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(await screen.findByText("A different full setup is unfinished. Review that same setup again instead of replacing it.")).toBeInTheDocument();
    expect(await button("Yes, finish this copy")).toBeDisabled();
    expect(library.fullSetup.confirms).toEqual([]);
  });

  it("returns a setup failure after committed files with an honest result and exact retry", async () => {
    const { user, library } = renderAt("/rules/full", {
      fullSetup: "absent", fullSetupSuggestedVersion: "v1.2.3",
      fullSetupSetupFailure: true, fullSetupSetupExitCode: 2,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(await button("Yes, install this copy"));
    expect(await title("Setup check stopped.")).toBeInTheDocument();
    expect(screen.getByText("The files are intact, but the setup check stopped. Review the same setup to check the tools again, or remove this installation.")).toBeInTheDocument();
    expect(await screen.findByText("Exit code: 2.")).toBeInTheDocument();
    expect(screen.getAllByText("Exit code: 2.")).toHaveLength(1);
    expect(screen.queryByText(/The reviewed files were installed|The install did not finish/)).toBeNull();
    const retryFinish = await screen.findByRole("heading", { name: "Run the setup check" });
    expect(retryFinish.compareDocumentPosition(screen.getByRole("region", { name: "On this computer now" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(await button("Review check again")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    expect(await link("Remove this full Vrooli installation")).toHaveAttribute("href", "/rules/leaving");
    expect(screen.queryByRole("link", { name: "Explore your apps" })).toBeNull();
    await waitFor(() => { expect(library.fullSetup.setupReads).toBe(2); });
    await user.click(await button("Review check again"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(screen.getByText("Completes the interrupted install")).toBeInTheDocument();
    await user.click(await button("Yes, finish this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.confirms).toHaveLength(2);
  });

  it("explains the old Go blocker and installs files only when setup is unchecked", async () => {
    const { user, library } = renderAt("/rules/full", {
      fullSetup: "absent", fullSetupSuggestedVersion: "v1.2.3", fullSetupToolchainTooOld: true,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(await screen.findByText("Update Go separately, then check again.")).toBeInTheDocument();
    expect(screen.getByText("This release needs Go 1.26.0 or later. The selected version is Go 1.21.13.")).toBeInTheDocument();
    expect(screen.getAllByText(/Go 1\.26\.0\b/)).toHaveLength(1);
    expect(screen.getAllByText(/Go 1\.21\.13\b/)).toHaveLength(1);
    expect(screen.queryByText(/Select a compatible Go installation|turn off/)).toBeNull();
    expect(await button("Yes, install this copy")).toBeDisabled();
    expect(library.fullSetup.confirms).toEqual([]);

    await user.click(screen.getByText("More choices"));
    await user.click(screen.getByLabelText("Check Vrooli after install"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)).toMatchObject({ runSetup: false });
    expect(screen.queryByText("Update Go separately, then check again.")).toBeNull();
    await user.click(await button("Yes, install this copy"));
    expect(await title("Vrooli files installed.")).toBeInTheDocument();
    expect(library.fullSetup.state).toBe("installed");
  });

  it("lets a files-only copy with missing tools finish setup", async () => {
    const { user, library } = renderAt("/rules/full", {
      fullSetup: "installed", fullSetupFilesOnly: true, fullSetupMissingDeps: true, fullSetupSuggestedVersion: "v1.2.3",
    });
    expect(await title("Vrooli files installed.")).toBeInTheDocument();
    expect(screen.getByText("Run setup to check the tools this copy needs.")).toBeInTheDocument();
    expect(screen.getAllByText("Tools to install or update: Git.")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Explore your apps" })).toBeNull();
    const finishHeading = await screen.findByRole("heading", { name: "Run the setup check" });
    expect(finishHeading.compareDocumentPosition(screen.getByRole("region", { name: "On this computer now" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(await button("Review check")).toBeEnabled();
    await user.click(await button("Review check"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)).toMatchObject({
      sourceId: "signed", version: "v1.2.3", profile: "development", noResources: false, runSetup: true,
    });
    await user.click(await button("Yes, repair this copy"));
    expect(await title("Installed and checked.")).toBeInTheDocument();
    expect(library.fullSetup.state).toBe("ready");
    expect(await link("Explore your apps")).toHaveAttribute("href", "/apps");
  });

  it("keeps missing tools after a completed setup separate from finishing setup", async () => {
    const { user, library } = renderAt("/rules/full", {
      fullSetup: "absent", fullSetupSuggestedVersion: "v1.2.3", fullSetupMissingDeps: true,
    });
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    await user.click(await button("Yes, install this copy"));
    expect(await title("Files installed, tools need attention")).toBeInTheDocument();
    expect(screen.getByText("The files are installed, but some required tools are missing or do not match this release. Install or update them separately, then check again.")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Run the setup check" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Review check" })).toBeNull();
    expect(screen.getAllByText("Tools to install or update: Git.")).toHaveLength(1);
    expect(library.fullSetup.state).toBe("installed");
  });
});
