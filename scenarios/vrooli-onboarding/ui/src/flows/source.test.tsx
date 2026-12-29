import { cleanup, expectNoA11yViolations, renderAt, screen, waitFor } from "../test-utils";

async function check(user: ReturnType<typeof renderAt>["user"], text: string) {
  await user.type(await screen.findByLabelText("Link or local file"), text);
  const button = screen.getByRole("button", { name: "Check package" });
  await waitFor(() => { expect(button).toBeEnabled(); });
  await user.click(button);
}

const offer = {
  appId: "paint-box",
  name: "Paint Box",
  publisher: "Vrooli",
  version: "1.4.0",
  kind: 2,
  fingerprint: "a".repeat(64),
  downloadBytes: 40n * 1024n * 1024n,
  expandedBytes: 90n * 1024n * 1024n,
  compatible: true,
  proof: true,
};

afterEach(cleanup);

describe("adding from a verified link or local file", () => {
  it("shows the verified identity and cost, and reviews the exact plan before installing", async () => {
    const { user } = renderAt("/apps/source", { sourceOffer: offer });
    await check(user, "C:\\Users\\person\\paint-box");
    expect(await screen.findByText("Paint Box", { selector: "h2" })).toBeInTheDocument();
    expect(screen.getByText("Vrooli")).toBeInTheDocument();
    expect(screen.getByText(offer.fingerprint)).toBeInTheDocument();
    expect(screen.getByText("40 MB")).toBeInTheDocument();
    expect(screen.getByText("90 MB")).toBeInTheDocument();
    expect(screen.queryByText("C:\\Users\\person\\paint-box")).toBeNull();
    const review = screen.getByRole("button", { name: "Review installation" });
    await waitFor(() => { expect(review).toBeEnabled(); });
    await user.click(review);
    expect(await screen.findByText("Paint Box moves in.")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Yes, do it" })).toBeEnabled();
    // The private locator stays in memory only: never in the address or history.
    expect(window.location.href).not.toContain("paint-box");
    expect(window.location.search).toMatch(/[?&]review=plan-/);
    const kept = [window.location.href, JSON.stringify(window.history.state), JSON.stringify(window.localStorage), JSON.stringify(window.sessionStorage)].join("\n");
    expect(kept).not.toContain("paint-box");
    expect(kept).not.toContain("C:\\\\Users");
  });

  it("refuses a source that fails verification without showing what was typed", async () => {
    const { user } = renderAt("/apps/source", { sourceRefusal: "That package could not be verified." });
    await check(user, "https://example.invalid/private-token");
    expect(await screen.findByRole("alert")).toHaveTextContent("That package could not be verified.");
    expect(screen.queryByText(/private-token/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Review installation" })).toBeNull();
  });

  it("blocks an incompatible package", async () => {
    const { user } = renderAt("/apps/source", { sourceOffer: { ...offer, compatible: false } });
    await check(user, "https://example.invalid/paint-box");
    expect(await screen.findByText("This package cannot run on this computer. Nothing was changed.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Review installation" })).toBeDisabled();
  });

  it("uses the same path for an update when the app is installed", async () => {
    const { user } = renderAt("/apps/source", { sourceOffer: { ...offer, installed: true, canUpdate: true } });
    await check(user, "https://example.invalid/paint-box");
    await waitFor(() => { expect(screen.getByRole("button", { name: "Review update" })).toBeEnabled(); });
  });

  it("lets a person allow a lift on a reviewed source update without losing the private source", async () => {
    const { user } = renderAt("/apps/source", { sourceOffer: { ...offer, installed: true, canUpdate: true }, failedBefore: ["paint-box"] });
    await check(user, "https://example.invalid/private-update-source");
    await waitFor(() => { expect(screen.getByRole("button", { name: "Review update" })).toBeEnabled(); });
    await user.click(screen.getByRole("button", { name: "Review update" }));
    expect(await screen.findByText("This version of Paint Box was used here and then failed.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Yes, do it" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Try it again" }));
    await waitFor(() => { expect(screen.queryByRole("button", { name: "Try it again" })).toBeNull(); });
    await waitFor(() => { expect(screen.getByRole("button", { name: "Yes, do it" })).toBeEnabled(); });
    const kept = [window.location.href, JSON.stringify(window.history.state), JSON.stringify(window.localStorage), JSON.stringify(window.sessionStorage)].join("\n");
    expect(kept).not.toContain("private-update-source");
  });

  it("replaces the form with a focused result and restores an empty form for another source", async () => {
    const { user, container } = renderAt("/apps/source", { sourceOffer: offer });
    await check(user, "https://example.invalid/private-source");
    expect(await screen.findByText("Paint Box", { selector: "h2" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Link or local file")).toBeNull();
    expect(screen.queryByRole("button", { name: "Check package" })).toBeNull();
    const result = screen.getByRole("region", { name: "Verified identity" });
    await waitFor(() => { expect(result).toHaveFocus(); });
    expect(screen.getByText("Verified identity: Paint Box")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Not now" })).toHaveAttribute("href", "/apps/more");
    expect(screen.getByText("More about Paint Box")).toBeInTheDocument();
    expect(screen.getByText(offer.fingerprint)).toBeInTheDocument();
    await expectNoA11yViolations(container);
    await user.click(screen.getByRole("button", { name: "Check a different source" }));
    expect(await screen.findByLabelText("Link or local file")).toHaveFocus();
    expect(screen.getByRole("button", { name: "Check package" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Review installation" })).toBeNull();
    expect(screen.queryByText(/private-source/)).toBeNull();
    expect(screen.queryByText("Verified identity: Paint Box")).toBeNull();
  });
});
