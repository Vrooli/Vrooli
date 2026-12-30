import { cleanup, expectNoA11yViolations, FakeLibrary, link, renderAt, screen, title, waitFor } from "../test-utils";

afterEach(cleanup);

const MB = 1024n * 1024n;

describe("returning with retained local work", () => {
  it("offers removed apps on the front door and opens their existing review without changing anything", async () => {
    const { user, library, container } = renderAt("/", {
      apps: 0,
      left: [
        { id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] },
        { id: "nooch", name: "Nooch", retainedBytes: 5n * MB, copies: [] },
      ],
    });
    await title("Welcome back.");
    expect(window.location.pathname).toBe("/welcome");
    expect(screen.getByText("2 apps were removed, and their saved data is still on this computer. Bring one back when you are ready.")).toBeVisible();
    const loom = await link(/^Loom\s*Removed\. App data kept here \(30 MB\)\.\s*Bring back$/);
    expect(loom).toHaveAttribute("href", "/app/loom");
    expect(await link(/^Nooch\s*Removed\. App data kept here \(5 MB\)\.\s*Bring back$/)).toHaveAttribute("href", "/app/nooch");
    expect(library.granted).toEqual([]);
    expect(library.listings).toBe(1);
    await user.click(loom);
    await title("Loom");
    expect(await screen.findByText("Loom is removed. Its current app data (30 MB) is still on this computer.")).toBeVisible();
    expect(await screen.findByRole("button", { name: "Bring back" })).toBeVisible();
    expect(window.location.pathname).toBe("/app/loom");
    expect(library.granted).toEqual([]);
    await expectNoA11yViolations(container);
  });

  it("offers kept copies too, and still leads to the same review", async () => {
    const { library } = renderAt("/welcome", {
      apps: 0,
      left: [{ id: "loom", name: "Loom", copies: [{ id: "a", bytes: 30n * MB }] }],
    });
    await title("Welcome back.");
    expect(screen.getByText("One app was removed, and its saved data is still on this computer. Bring it back when you are ready.")).toBeVisible();
    expect(await link(/^Loom\s*Removed\. Kept: 1 copy, 30 MB\s*Bring back$/)).toHaveAttribute("href", "/app/loom");
    expect(library.granted).toEqual([]);
    expect(library.listings).toBe(1);
  });

  it("shows the choice on the packaged desktop too, with the usual way to look around kept as secondary", async () => {
    const library = new FakeLibrary({
      apps: 0,
      left: [{ id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] }],
    });
    vi.spyOn(library, "site").mockReturnValue({ desktop: true, included: true, fresh: true });
    const { user } = renderAt("/welcome", library);
    await title("Welcome back.");
    expect(await link(/^Loom\s*Removed\. App data kept here \(30 MB\)\.\s*Bring back$/)).toBeVisible();
    expect(await link("See what’s available")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Move in|Bring back/ })).toBeNull();
    expect(library.granted).toEqual([]);
    await user.click(await link(/^Loom/));
    await title(/^(Loom|Bring Loom back\?)$/);
  });

  it("leaves a true fresh installation on the usual front door", async () => {
    const { library, container } = renderAt("/", { apps: 0 });
    await title("Put this computer to work.");
    expect(screen.queryByText("Welcome back.")).toBeNull();
    expect(screen.queryByRole("link", { name: /Bring back/ })).toBeNull();
    expect(library.granted).toEqual([]);
    expect(library.listings).toBe(1);
    await expectNoA11yViolations(container);
  });

  it("does not read the inventory again when overview or setup already says what this computer is", async () => {
    const existing = renderAt("/", { apps: 2 });
    await waitFor(() => { expect(screen.queryByText("Put this computer to work.")).toBeNull(); });
    expect(window.location.pathname).toBe("/");
    expect(existing.library.listings).toBe(0);
    expect(existing.library.granted).toEqual([]);
    cleanup();

    const interrupted = renderAt("/welcome", {
      apps: 0,
      interrupted: true,
      left: [{ id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] }],
    });
    await title("Put this computer to work.");
    expect(screen.queryByText("Welcome back.")).toBeNull();
    expect(interrupted.library.listings).toBe(0);
    cleanup();

    const down = renderAt("/welcome", {
      apps: 0,
      left: [{ id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] }],
      lookOnly: true,
    });
    await title("Put this computer to work.");
    expect(screen.queryByText("Welcome back.")).toBeNull();
    expect(screen.queryByRole("link", { name: /Bring back/ })).toBeNull();
    expect(down.library.listings).toBe(0);
    expect(down.library.granted).toEqual([]);
  });

  it("keeps another computer's retained work out of this front door", async () => {
    const { library, there } = renderAt("/welcome?target=mini", {
      apps: 0,
      left: [{ id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] }],
      others: [{ id: "mini", name: "Mac mini", apps: 0, fake: { left: [{ id: "loom", name: "Loom", retainedBytes: 30n * MB, copies: [] }] } }],
    });
    await title("Put this computer to work.");
    expect(screen.queryByText("Welcome back.")).toBeNull();
    expect(screen.queryByRole("link", { name: /Bring back/ })).toBeNull();
    expect(library.listings).toBe(0);
    expect(there.mini?.listings).toBe(0);
  });
});
