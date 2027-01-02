import { Code } from "@connectrpc/connect";
import { openedPage } from "../test-utils/openedPage";
import { act, button, cleanup, expectNoA11yViolations, renderAt, screen, waitFor } from "../test-utils";

const MINI = { id: "mini", name: "Mac mini", apps: 3 };
const GUIDANCE = "Uses the published app on Mac mini. Sign in there. Changes stay there. Offline support varies.";
const eligible = (fake: object = {}) => ({ ...MINI, fake: { canOpenSharedDataset: true, ...fake } });

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("shared workspace on another computer", () => {
  it("offers it on a running installed app and opens its published HTTPS page in a new tab", async () => {
    const page = openedPage();
    const { user, library, there, container } = renderAt("/app/aquila?target=mini", { others: [eligible()] });
    expect(await screen.findByText(GUIDANCE)).toBeInTheDocument();
    expect(await button("Open shared workspace")).toHaveAccessibleDescription(GUIDANCE);
    await expectNoA11yViolations(container);

    await user.click(await button("Open shared workspace"));
    await waitFor(() => { expect(page.location.replace).toHaveBeenCalledWith("https://aquila.shared.example.test/"); });
    expect(page.opener).toBeNull();
    expect(there.mini?.openRequests).toEqual([{ appId: "aquila", sharedDataset: true }]);
    expect(library.openRequests).toEqual([]);
    expect(library.granted).toEqual([]);
    expect(there.mini?.granted).toEqual([]);
  });

  it("uses the system browser from the desktop shell and never launches the local installed app", async () => {
    const openInstalledApp = vi.fn(async () => undefined);
    vi.stubGlobal("desktop", { openInstalledApp });
    const opened = vi.fn(() => null);
    vi.stubGlobal("open", opened);
    const { user, there } = renderAt("/app/aquila?target=mini", { others: [eligible()] });

    await user.click(await button("Open shared workspace"));
    await waitFor(() => { expect(opened).toHaveBeenCalledWith("https://aquila.shared.example.test/", "_blank", "noopener,noreferrer"); });
    expect(openInstalledApp).not.toHaveBeenCalled();
    expect(there.mini?.openRequests).toEqual([{ appId: "aquila", sharedDataset: true }]);
  });

  it.each([
    ["a missing grant", "No verified grant covers this shared workspace.", Code.PermissionDenied],
    ["an unsupported app", "This app does not support a shared workspace.", Code.FailedPrecondition],
    ["a disconnected computer", "The connected computer is not available.", Code.Unavailable],
    ["an unpublished app", "This app is not published yet.", Code.FailedPrecondition],
  ])("shows %s without falling back to local data", async (_, refusal, code) => {
    const page = openedPage();
    const { user, library, there } = renderAt("/app/aquila?target=mini", {
      others: [eligible({ shared: { refusal, code } })],
    });

    await user.click(await button("Open shared workspace"));
    expect(await screen.findByText(`The shared workspace for Aquila did not open. ${refusal}`)).toBeInTheDocument();
    expect(page.close).toHaveBeenCalled();
    expect(library.openRequests).toEqual([]);
    expect(there.mini?.granted).toEqual([]);
  });

  it("refuses after access is revoked between the hint and the open, without falling back locally", async () => {
    const page = openedPage();
    const refusal = "No verified grant covers this shared workspace.";
    const { user, library, there } = renderAt("/app/aquila?target=mini", {
      others: [eligible({ shared: { refusal, code: Code.PermissionDenied } })],
    });
    expect(await screen.findByText(GUIDANCE)).toBeInTheDocument();
    there.mini!.options.canOpenSharedDataset = false;

    await user.click(await button("Open shared workspace"));
    expect(await screen.findByText(`The shared workspace for Aquila did not open. ${refusal}`)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("button", { name: "Open shared workspace" })).toBeNull());
    expect(screen.queryByText(GUIDANCE)).toBeNull();
    expect(await button("Open")).toBeEnabled();
    expect(page.close).toHaveBeenCalled();
    expect(library.openRequests).toEqual([]);
    expect(there.mini?.openRequests).toEqual([{ appId: "aquila", sharedDataset: true }]);
    expect(there.mini?.granted).toEqual([]);
  });

  it.each([
    ["a desktop window", { desktopWindow: true }],
    ["a plain HTTP address", { url: "http://aquila.shared.example.test/" }],
    ["an address with credentials", { url: "https://user:secret@aquila.shared.example.test/" }],
  ])("refuses %s instead of falling back to local operation", async (_, shared) => {
    const page = openedPage();
    const { user, library, there } = renderAt("/app/aquila?target=mini", { others: [eligible({ shared })] });

    await user.click(await button("Open shared workspace"));
    expect(await screen.findByText(/The shared workspace for Aquila did not open\./)).toBeInTheDocument();
    expect(page.close).toHaveBeenCalled();
    expect(library.openRequests).toEqual([]);
    expect(there.mini?.openRequests).toEqual([{ appId: "aquila", sharedDataset: true }]);
    expect(there.mini?.granted).toEqual([]);
  });

  it("never offers it on this computer and keeps ordinary Open unchanged", async () => {
    const page = openedPage();
    const { user, library } = renderAt("/app/aquila", { canOpenSharedDataset: true });
    expect(await button("Open")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    expect(screen.queryByText(/Uses the published app on/)).toBeNull();

    await user.click(await button("Open"));
    await waitFor(() => { expect(page.location.replace).toHaveBeenCalledWith("http://localhost:9/aquila"); });
    expect(library.openRequests).toEqual([{ appId: "aquila", sharedDataset: false }]);
  });

  it("never offers it without an explicit live hint and drops a stale offer when verification changes", async () => {
    renderAt("/app/aquila?target=mini", { others: [MINI] });
    expect(await button("Open")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    expect(screen.queryByText(GUIDANCE)).toBeNull();
    cleanup();

    renderAt("/app/aquila?target=mini", { others: [eligible({ canOpenSharedDataset: false })] });
    expect(await button("Open")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    expect(screen.queryByText(GUIDANCE)).toBeNull();
    cleanup();

    const { client, there } = renderAt("/app/aquila?target=mini", { others: [eligible()] });
    expect(await screen.findByText(GUIDANCE)).toBeInTheDocument();
    there.mini!.options.canOpenSharedDataset = false;
    await act(() => client.invalidateQueries({ queryKey: ["library", "mini", "app", "aquila"] }));
    await waitFor(() => { expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull(); });
    expect(screen.queryByText(GUIDANCE)).toBeNull();
  });

  it("requires permission to act on that computer even when the hint is true", async () => {
    renderAt("/app/aquila?target=mini", { canOpenSharedDataset: true, lookOnly: true, others: [MINI] });
    expect(await button("Open")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    expect(screen.queryByText(GUIDANCE)).toBeNull();
  });

  it("is absent when the app is not running, not installed there, or that computer sleeps", async () => {
    renderAt("/app/pan?target=mini", { others: [eligible()] });
    expect(await screen.findByRole("heading", { name: "Pan" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    cleanup();

    renderAt("/app/chimesail?target=mini", { others: [eligible()] });
    expect(await screen.findByRole("button", { name: "Add Chimesail" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    cleanup();

    renderAt("/app/aquila?target=mini", { others: [eligible({ asleep: 2 })] });
    expect(await screen.findByText(/Mac mini sleeps/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Open shared workspace/ })).toBeNull();
    expect(screen.queryByText(GUIDANCE)).toBeNull();
  });
});
