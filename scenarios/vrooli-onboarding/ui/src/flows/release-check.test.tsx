import { Code, ConnectError } from "@connectrpc/connect";
import { act, button, cleanup, expectNoA11yViolations, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(cleanup);

describe("checking for a release", () => {
  it("offers one explicit check for the chosen managed source and carries the exact release into review", async () => {
    const { user, library, container } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", releaseCheckVersion: "v2.0.0" });
    expect(await title("Windows connection.")).toBeInTheDocument();
    expect(await screen.findByText("Recommended release")).toBeInTheDocument();
    expect(screen.getByText(/Check Vrooli release without installing anything/)).toBeInTheDocument();
    expect(library.release.calls).toEqual([]);
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);

    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Vrooli release.")).toBeInTheDocument();
    expect(screen.getByText("Recommended release")).toBeInTheDocument();
    expect(screen.getByText("The release that came with this app.")).toBeInTheDocument();
    expect(library.release.calls).toEqual([{ target: "local", sourceId: "signed", profile: "minimal", version: "" }]);
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);
    expect(library.managed.state).toBe("none");
    await expectNoA11yViolations(container);

    await user.click(await button("Use v2.0.0"));
    expect(await screen.findByText("Selected release")).toBeInTheDocument();
    expect(screen.getByText("Selected v2.0.0 from Vrooli release for review.")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v2.0.0", repair: false, sourceId: "signed" }]);

    // Switching back to the recorded recommendation drops the old consent.
    await user.click(await button("Use v1.2.3"));
    expect(screen.queryByRole("heading", { name: "What will happen" })).toBeNull();
    expect(library.managed.confirms).toEqual([]);
    expect(await screen.findByText("Recommended release")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews.at(-1)?.version).toBe("v1.2.3");
  });

  it("uses the full setup source and profile and never queries themselves", async () => {
    const { user, library } = renderAt("/rules/full", { fullSetupSuggestedVersion: "v1.2.3", fullSetupTwoSources: true, releaseCheckVersion: "v2.0.0" });
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    expect(screen.getByText("Recommended release")).toBeInTheDocument();
    expect(library.release.calls).toEqual([]);

    await user.click(screen.getByRole("radio", { name: "Files on this computer" }));
    expect(library.release.calls).toEqual([]);
    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Files on this computer.")).toBeInTheDocument();
    expect(library.release.calls).toEqual([{ target: "local", sourceId: "media", profile: "production", version: "" }]);
    expect(screen.getByText("Recommended release")).toBeInTheDocument();
    expect(screen.getByText("The release this computer already knows.")).toBeInTheDocument();
    expect(library.fullSetup.reviews).toEqual([]);
    expect(library.fullSetup.state).toBe("absent");

    await user.click(screen.getByRole("radio", { name: "For development" }));
    await waitFor(() => { expect(screen.queryByText("Found release v2.0.0 from Files on this computer.")).toBeNull(); });
    expect(library.release.calls).toHaveLength(1);
    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Files on this computer.")).toBeInTheDocument();
    expect(library.release.calls.at(-1)).toMatchObject({ sourceId: "media", profile: "development" });

    await user.click(await button("Use v2.0.0"));
    expect(await screen.findByText("Selected release")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews.at(-1)).toMatchObject({ version: "v2.0.0", sourceId: "media", profile: "development" });
  });

  it("expands a first-time managed flow with no recorded recommendation", async () => {
    const { user, library } = renderAt("/rules/platform", { releaseCheckVersion: "v2.0.0" });
    expect(await screen.findByText("No recommended release is available for this app on this computer. A developer can enter an exact release tag.")).toBeInTheDocument();
    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Vrooli release.")).toBeInTheDocument();
    await user.click(await button("Use v2.0.0"));
    expect(await screen.findByText("Selected release")).toBeInTheDocument();
    expect(await button("Review install")).toBeEnabled();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v2.0.0", repair: false, sourceId: "signed" }]);
    expect(library.managed.confirms).toEqual([]);
  });

  it("expands a first-time full setup flow with no recorded recommendation", async () => {
    const { user, library } = renderAt("/rules/full", { releaseCheckVersion: "v2.0.0" });
    expect(await screen.findByText("No recommended release is available here. Enter an exact release tag such as v1.2.3.")).toBeInTheDocument();
    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Vrooli release files.")).toBeInTheDocument();
    await user.click(await button("Use v2.0.0"));
    expect(await screen.findByText("Selected release")).toBeInTheDocument();
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.fullSetup.reviews).toEqual([{ sourceId: "signed", version: "v2.0.0", revision: "", publisher: "", profile: "production", noResources: false, runSetup: true }]);
    expect(library.fullSetup.confirms).toEqual([]);
  });

  it("shows busy and ignores a reply after the source changed", async () => {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", releaseCheckGate: gate });
    await screen.findByText("Recommended release");

    await user.click(await button("Check for a release"));
    const checking = await button("Checking…");
    expect(checking).toBeDisabled();
    expect(await screen.findByText("Checking Vrooli release…")).toBeInTheDocument();
    expect(library.release.calls).toHaveLength(1);
    await user.click(checking);
    expect(library.release.calls).toHaveLength(1);

    await user.click(await screen.findByRole("radio", { name: "Files on this PC" }));
    expect(screen.getByText(/Check Files on this PC without installing anything/)).toBeInTheDocument();
    await act(async () => { release(); });
    expect(screen.queryByText(/Found release/)).toBeNull();
    expect(screen.queryByRole("button", { name: /^Use v/ })).toBeNull();
    expect(library.release.calls).toHaveLength(1);
    expect(await button("Check for a release")).toBeEnabled();

    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Files on this PC.")).toBeInTheDocument();
    expect(library.release.calls).toEqual([
      { target: "local", sourceId: "signed", profile: "minimal", version: "" },
      { target: "local", sourceId: "media", profile: "minimal", version: "" },
    ]);
  });

  it("ignores a reply after the person starts a custom tag", async () => {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", releaseCheckGate: gate });
    await screen.findByText("Recommended release");

    await user.click(await button("Check for a release"));
    await user.click(await button("Use a different release tag"));
    const field = await screen.findByLabelText("Release tag");
    await user.type(field, "4");
    await act(async () => { release(); });
    expect(screen.queryByText(/Found release/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Use v2.0.0" })).toBeNull();
    expect(await button("Review install")).toBeEnabled();
    expect(library.managed.reviews).toEqual([]);
  });

  it("keeps the clean full-setup check obvious without a disabled review action, then promotes the found choice", async () => {
    const { user, library } = renderAt("/rules/full", { releaseCheckVersion: "v2.0.0" });
    expect(await title("Full local Vrooli.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    const check = await button("Check for a release");
    expect(check).toHaveAttribute("data-control-variant", "primary");
    await user.click(check);
    expect(await screen.findByText("Found release v2.0.0 from Vrooli release files.", { exact: true })).toBeInTheDocument();
    const use = await button("Use v2.0.0");
    expect(use).toHaveAttribute("data-control-variant", "primary");
    expect(screen.getByRole("button", { name: "Check for a release" })).toHaveAttribute("data-control-variant", "secondary");
    expect(screen.queryByRole("button", { name: "Review install" })).toBeNull();
    await user.click(use);
    expect(await button("Review install")).toHaveAttribute("data-control-variant", "primary");
    expect(screen.getByRole("button", { name: "Check for a release" })).toHaveAttribute("data-control-variant", "secondary");
    expect(library.fullSetup.reviews).toEqual([]);
  });

  it("keeps a discovered result out of the way when custom exact tag is used", async () => {
    const { user, library } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", releaseCheckVersion: "v2.0.0" });
    await screen.findByText("Recommended release");
    await user.click(await button("Check for a release"));
    expect(await screen.findByText("Found release v2.0.0 from Vrooli release.")).toBeInTheDocument();
    await user.click(await button("Use v2.0.0"));
    await user.click(await button("Use a different release tag"));
    expect(screen.queryByText("Found release v2.0.0 from Vrooli release.")).toBeNull();
    const field = await screen.findByLabelText("Release tag");
    expect(field).toHaveValue("v2.0.0");
    await user.clear(field);
    await user.type(field, "v1.4.0");
    await user.click(await button("Review install"));
    expect(await screen.findByRole("heading", { name: "What will happen" })).toBeInTheDocument();
    expect(library.managed.reviews).toEqual([{ version: "v1.4.0", repair: false, sourceId: "signed" }]);
  });

  it.each([
    ["no_stable_release", "No stable release was found for this source."],
    ["unsupported", "This source cannot be checked for a release on this computer."],
    ["offline", "The release service could not be reached. Check your connection and try again."],
    ["stale", "That release changed. Check for a release again."],
    ["refused", "The release service refused this check."],
  ] as const)("shows %s feedback, clears the result and allows an explicit retry", async (outcome, expected) => {
    const { user, library } = renderAt("/rules/platform", { releaseCheck: outcome });
    await user.click(await button("Check for a release"));
    expect(await screen.findByRole("alert")).toHaveTextContent(expected);
    expect(screen.queryByRole("button", { name: /^Use v/ })).toBeNull();
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);
    await user.click(await button("Check for a release"));
    await waitFor(() => { expect(library.release.calls).toHaveLength(2); });
  });

  it("shows a UI-safe server detail for an unavailable outcome", async () => {
    const { user } = renderAt("/rules/platform", { releaseCheck: "offline", releaseCheckDetail: "The release service is not reachable from here." });
    await user.click(await button("Check for a release"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The release service is not reachable from here.");
  });

  it.each([
    [new ConnectError("network path /tmp/private-secret", Code.PermissionDenied), "You may not check for a release here."],
    [new ConnectError("network path /tmp/private-secret", Code.Unauthenticated), "You may not check for a release here."],
    [new ConnectError("network path /tmp/private-secret", Code.Unavailable), "The release service is not available right now."],
    [new ConnectError("network path /tmp/private-secret", Code.InvalidArgument), "The release check was not valid. Check again."],
    [new ConnectError("network path /tmp/private-secret", Code.FailedPrecondition), "Check for a release on this computer."],
    [new ConnectError("network path /tmp/private-secret", Code.Internal), "The release could not be checked. Nothing was changed."],
  ])("maps a transport refusal to clear feedback without raw text", async (error, expected) => {
    const { user, library } = renderAt("/rules/platform", { releaseCheckError: error });
    await user.click(await button("Check for a release"));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(expected);
    expect(screen.queryByText(/private-secret/)).toBeNull();
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);
  });

  it.each([
    { label: "non-exact", options: { releaseCheckVersion: "latest" } },
    { label: "advice-only", options: { releaseCheckNotAdviceOnly: true } },
    { label: "wrong source", options: { releaseCheckSourceId: "media" } },
  ])("fails closed on an invalid found response ($label)", async ({ options }) => {
    const { user, library } = renderAt("/rules/platform", options);
    await user.click(await button("Check for a release"));
    expect(await screen.findByRole("alert")).toHaveTextContent("The release service returned an invalid release. Nothing was changed.");
    expect(screen.queryByRole("button", { name: /^Use v/ })).toBeNull();
    expect(library.managed.reviews).toEqual([]);
    expect(library.managed.confirms).toEqual([]);
  });

  it("supports keyboard selection of a checked release", async () => {
    const { user } = renderAt("/rules/platform", { managedSuggestedVersion: "v1.2.3", releaseCheckVersion: "v2.0.0" });
    await screen.findByText("Recommended release");
    await user.click(await button("Check for a release"));
    const use = await button("Use v2.0.0");
    use.focus();
    expect(use).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(await screen.findByText("Selected v2.0.0 from Vrooli release for review.")).toBeInTheDocument();
    expect(screen.getByText("Selected release")).toBeInTheDocument();
  });

  it("does not show the local check on an unsupported computer", async () => {
    const { library } = renderAt("/rules/full", { fullSetup: "unsupported" });
    expect(await title("Not for this computer.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check for a release" })).toBeNull();
    expect(library.release.calls).toEqual([]);
  });

  it("keeps the explicit check available to a look-only visitor and reports a permission refusal", async () => {
    const error = new ConnectError("denied", Code.PermissionDenied);
    const { user } = renderAt("/rules/platform", { lookOnly: true, managedSuggestedVersion: "v1.2.3", releaseCheckError: error });
    await user.click(await button("Check for a release"));
    expect(await screen.findByRole("alert")).toHaveTextContent("You may not check for a release here.");
  });
});
