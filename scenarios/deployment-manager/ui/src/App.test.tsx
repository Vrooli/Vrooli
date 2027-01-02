import { preparationWork } from "./nashira/preparation";
import { Street } from "./nashira/Street";
import {
  within,
  waitFor,
  cleanup,
  fireEvent,
  screen,
  act,
} from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, beforeEach, it, expect, vi } from "vitest";
import App from "./App";
import { Code, ConnectError } from "@connectrpc/connect";
import { listProfiles, openPreset, saveOpeningPlan } from "./api/profiles";
import { Hold } from "./nashira/Hold";
import {
  request,
  readShops,
  WorkspaceAccessError,
  type Shop,
} from "./nashira/shops";

const site = vi.hoisted(() => vi.fn());
vi.mock("./nashira/websiteStatus", async (original) => ({
  ...(await original<typeof import("./nashira/websiteStatus")>()),
  useWebsite: site,
}));
vi.mock("./api/profiles", () => ({
  listProfiles: vi.fn(),
  openPreset: vi.fn(),
  saveOpeningPlan: vi.fn(),
}));
vi.mock("./nashira/shops", async (original) => ({
  ...(await original<typeof import("./nashira/shops")>()),
  readShops: vi.fn(),
  request: vi.fn(),
}));
const website: Shop = {
  id: "website",
  name: "Your website",
  building: "awning",
  state: "none",
  actions: ["check"],
  parts: [],
  reviewer: "You",
  papers: [],
  accepts: ["linux"],
  fee: "Provider fees",
  checked_on: "2026-12-25",
  stop: "Pause",
  back: "Restore",
  review_time: "Immediate",
  small_start: "Everyone",
};
const aquila = {
  id: "one",
  name: "Aquila",
  scenario: "web-console",
  version: 1,
  tiers: [2],
};
function mount() {
  renderWithProviders(<App />, { withoutRouter: true });
}
beforeEach(() => {
  site.mockReturnValue({
    data: { domain: "example.test", live: true, mode: "Waitlist off" },
  });
  vi.mocked(request)
    .mockReset()
    .mockImplementation(async (path) =>
      path === "shops/activity" || path === "builds"
        ? []
        : { seller: { kind: "me" }, papers: [] },
    );
  history.replaceState({}, "", "/");
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.mocked(listProfiles).mockResolvedValue([aquila]);
  vi.mocked(readShops).mockImplementation(async (app) => ({
    shops: [{ ...website, state: app ? "open" : "none" }],
    apps: [{ id: "web-console", name: "Aquila", description: "Console" }],
  }));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("renders actual availability with a single registered shop and visits it from both views", async () => {
  mount();
  await screen.findByText("example.test is live");
  expect(document.querySelector(".fac.open")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Queue" }));
  expect(screen.getByText("Live · Release unknown")).toBeVisible();
  fireEvent.click(screen.getByText("All destinations"));
  fireEvent.click(screen.getByRole("button", { name: "Open" }));
  expect(
    await screen.findByRole(
      "heading",
      { name: "Your website" },
      { timeout: 4000 },
    ),
  ).toBeVisible();
  expect(screen.getByText("Provider fees")).toBeVisible();
  expect(screen.queryByText("Your part")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "The street" }));
  fireEvent.click(
    await screen.findByRole("button", { name: /Downloads Open/ }),
  );
  expect(screen.getByText("Check requirements")).toBeVisible();
});
it("keeps failed reads distinct from an empty street and lets the operator retry", async () => {
  vi.mocked(listProfiles)
    .mockRejectedValueOnce(new Error("Directory offline"))
    .mockResolvedValue([]);
  mount();
  await screen.findByText("Directory offline");
  expect(screen.queryByText("Add your first app")).toBeNull();
  fireEvent.click(screen.getByText("Try again"));
  expect(await screen.findByText("Prepare Web Console")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Web Console" }));
  expect(screen.getByText("No saved release")).toBeVisible();
  expect(screen.queryByText("View site")).toBeNull();
  expect(openPreset).not.toHaveBeenCalled();
});
it("adds the discovered scenario by identity without publishing it", async () => {
  vi.mocked(listProfiles).mockResolvedValueOnce([]);
  vi.mocked(openPreset).mockResolvedValue(aquila);
  mount();
  fireEvent.click(
    (await screen.findAllByText("Add an app"))[0] ?? document.body,
  );
  fireEvent.click(await screen.findByText("All apps and deployments"));
  fireEvent.click(await screen.findByText("Aquila"));
  fireEvent.click(await screen.findByText("Choose shops"));
  expect(openPreset).not.toHaveBeenCalled();
  const save = await screen.findByRole("button", { name: "Save opening plan" });
  const site = screen.getByRole("button", { name: "Your website" });
  fireEvent.click(site);
  expect(save).toBeDisabled();
  fireEvent.click(site);
  fireEvent.click(save);
  await screen.findByText("Aquila is open in 1 shop");
  expect(openPreset).toHaveBeenCalledWith("web-console", "Aquila", "desktop", [
    "website",
  ]);
});
it("keeps a conflicting plan visible and requires a reload before another save", async () => {
  history.replaceState({}, "", "/?page=plan&app=web-console");
  vi.mocked(saveOpeningPlan).mockRejectedValueOnce(
    new ConnectError("Profile changed", Code.Aborted),
  );
  mount();
  const save = await screen.findByRole("button", { name: "Save opening plan" });
  fireEvent.click(save);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Someone changed this profile",
  );
  expect(saveOpeningPlan).toHaveBeenCalledWith("one", 1, ["website"]);
  expect(save).toBeDisabled();
  expect(screen.getByRole("button", { name: "Your website" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  expect(
    screen.getByRole("button", { name: "Reload saved plan" }),
  ).toBeEnabled();
  expect(openPreset).not.toHaveBeenCalled();
});
it("never interprets an ambiguous result as public availability", async () => {
  vi.mocked(readShops).mockResolvedValue({
    shops: [{ ...website, state: "not_sure" }],
  });
  history.replaceState({}, "", "/?app=web-console");
  mount();
  await screen.findByText("Aquila downloads");
  expect(
    screen.getByRole("button", { name: /Downloads Not sure/ }),
  ).toBeVisible();
  expect(document.querySelector(".fac.open")).toBeNull();
});
it("requires an uninterrupted hold and cancels on loss of focus", () => {
  vi.useFakeTimers();
  const confirm = vi.fn();
  renderWithProviders(<Hold label="open" disabled={false} confirm={confirm} />);
  const button = screen.getByRole("button", { name: "Hold to open" });
  fireEvent.click(button);
  fireEvent.keyDown(button, { key: "Enter" });
  act(() => vi.advanceTimersByTime(999));
  fireEvent.blur(button);
  act(() => vi.advanceTimersByTime(1500));
  expect(confirm).not.toHaveBeenCalled();
  fireEvent.keyDown(button, { key: " " });
  act(() => vi.advanceTimersByTime(1000));
  expect(confirm).toHaveBeenCalledTimes(1);
});

it("requires an explicit destination when two profiles belong to one app", async () => {
  history.replaceState({}, "", "/?app=web-console&shop=website");
  vi.mocked(listProfiles).mockResolvedValue([
    aquila,
    { ...aquila, id: "two", name: "Second destination" },
  ]);
  mount();
  fireEvent.click(
    await screen.findByRole("button", { name: /Second destination/ }),
  );
  await screen.findByRole("heading", { name: "Your website" });
  expect(location.search).toContain("profile=two");
  expect(readShops).toHaveBeenCalledWith("web-console", "two");
});

it("leaves the legacy releases link when Street is selected", async () => {
  history.replaceState({}, "", "/releases?page=street");
  mount();
  await screen.findByText("example.test is live");
});

it("keeps a selected app independent of unrelated shop connections", async () => {
  history.replaceState({}, "", "/?app=web-console");
  vi.mocked(listProfiles).mockResolvedValue([
    aquila,
    { ...aquila, id: "bad", scenario: "unavailable" },
  ]);
  mount();
  await screen.findByText("Aquila (web-console) is open in 1 shop");
  expect(readShops).not.toHaveBeenCalledWith("unavailable", "bad");
});

it("keeps the anonymous street private and honors the configured sign-in address", async () => {
  vi.mocked(listProfiles).mockRejectedValueOnce(new Error("private"));
  vi.mocked(readShops).mockRejectedValueOnce(
    new WorkspaceAccessError(true, "https://login.example.invalid/access"),
  );
  mount();
  expect(await screen.findByRole("link", { name: "Sign in" })).toHaveAttribute(
    "href",
    "https://login.example.invalid/access",
  );
  expect(screen.queryByText("Add your first app")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Check access" }));
  await screen.findByText("example.test is live");
});

it("cancels an active pointer hold on leaving the control", () => {
  vi.useFakeTimers();
  const confirm = vi.fn();
  renderWithProviders(<Hold label="open" disabled={false} confirm={confirm} />);
  const button = screen.getByRole("button", { name: "Hold to open" });
  const capture = vi.fn();
  button.setPointerCapture = capture;
  const down = Object.assign(
    new MouseEvent("pointerdown", { bubbles: true, button: 0 }),
    { pointerId: 7, isPrimary: true },
  );
  fireEvent(button, down);
  expect(capture).toHaveBeenCalledWith(7);
  expect(fireEvent.contextMenu(button)).toBe(false);
  fireEvent(
    button,
    new MouseEvent("pointermove", { bubbles: true, clientX: 100 }),
  );
  act(() => vi.advanceTimersByTime(1000));
  expect(confirm).not.toHaveBeenCalled();
});
it("routes questions, work and filtered grid selections to the affected app", async () => {
  const issue: Shop = {
    ...website,
    state: "stuck",
    parts: [
      { what: "Renew", who: "You", minutes: 3, waits_for: "", proof: "" },
    ],
    changes: [
      {
        shop: "website",
        from: "2026-01-01",
        due: "2027-01-01",
        source: "policy",
        questions: { id: "Name?" },
      },
    ],
  };
  const rows = Array.from({ length: 6 }, (_, i) => ({
    app: "app" + String(i),
    name: "Name " + String(i),
    planned: ["linux"],
    shops: [
      issue,
      { ...issue, id: "ios", name: "Unplanned shop", state: "none" },
    ],
  }));
  const office = vi.fn(),
    choose = vi.fn(),
    answers = vi.fn(),
    visit = vi.fn();
  renderWithProviders(
    <Street
      website={vi.fn()}
      prepare={vi.fn()}
      money={vi.fn()}
      phone={false}
      rows={rows}
      selected=""
      catalog={[website]}
      office={office}
      choose={choose}
      answers={answers}
      visit={visit}
      add={vi.fn()}
    />,
  );
  fireEvent.click(await screen.findByText(/\d+ more/));
  fireEvent.click(screen.getAllByText("Read it")[0] ?? document.body);
  expect(answers).toHaveBeenCalledWith("app5");
  expect(screen.queryByText(/Unplanned shop/)).toBeNull();
  expect(screen.getAllByText("Read it")).toHaveLength(6);
  fireEvent.click(await screen.findByText("Start"));
  expect(office).toHaveBeenCalledWith(true);
  fireEvent.click(screen.getAllByText("Look")[0] ?? document.body);
  expect(visit).toHaveBeenCalledWith("website", "app0");
  fireEvent.click(screen.getByLabelText("Queue"));
  fireEvent.click(screen.getByText("All destinations"));
  fireEvent.change(screen.getByLabelText("Search apps"), {
    target: { value: "NAME 4" },
  });
  expect(screen.getAllByRole("rowheader")).toHaveLength(1);
  fireEvent.click(within(screen.getByRole("rowheader")).getByRole("button"));
  expect(choose).toHaveBeenCalledWith("app4");
  fireEvent.click(screen.getByLabelText("Street view"));
  fireEvent.click(screen.getByRole("button", { name: "Name 3" }));
  expect(choose).toHaveBeenCalledWith("app3");
  fireEvent.click(screen.getByText("All apps"));
  expect(choose).toHaveBeenCalledWith("");
});
it("requests a scoped requirements check without opening a shop", async () => {
  history.replaceState({}, "", "/?app=web-console&shop=website");
  mount();
  fireEvent.click(await screen.findByText("Check requirements"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "shops/website/check",
      expect.objectContaining({
        profile: "one",
        app: "web-console",
        platform: "linux",
      }),
    ),
  );
  expect(request).not.toHaveBeenCalledWith(
    "shops/website/open",
    expect.anything(),
  );
  fireEvent.click(screen.getByLabelText("Nashira, the street"));
  await screen.findByText("example.test is live");
});
it("recovers a deleted app deep link by returning to all apps", async () => {
  history.replaceState({}, "", "/?app=gone");
  mount();
  await screen.findByText("App unavailable");
  fireEvent.click(screen.getByText("All apps"));
  await screen.findByText("example.test is live");
});
it("keeps Office reachable across a narrow resize and persists the chosen theme", async () => {
  vi.mocked(request).mockImplementation(async (path) =>
    path !== "office"
      ? []
      : {
          revision: 1,
          seller: { kind: "me" },
          papers: [],
          rules: {},
          alerts: {},
          diary: [],
          later: [],
        },
  );
  mount();
  await screen.findByText("example.test is live");
  vi.stubGlobal("innerWidth", 390);
  fireEvent(window, new Event("resize"));
  fireEvent.click(screen.getByRole("button", { name: "Office" }));
  fireEvent.click(await screen.findByRole("button", { name: "Dark street" }));
  expect(localStorage.getItem("nashira.theme")).toBe("dark");
  fireEvent.click(screen.getByRole("button", { name: "Light street" }));
  expect(localStorage.getItem("nashira.theme")).toBe("light");
  fireEvent.click(screen.getByRole("button", { name: "Street" }));
  await screen.findByText("example.test is live");
  localStorage.removeItem("nashira.theme");
});

it("shows seller responsibilities and the limits of stopping a phone rollout", async () => {
  vi.mocked(readShops).mockResolvedValue({
    shops: [
      {
        ...website,
        id: "ios",
        name: "App Store",
        accepts: ["ios"],
        state: "open",
        human_jobs: ["Create the app page", "Confirm the privacy answers"],
        stop: "People keep the version they installed.",
      },
    ],
  });
  mount();
  fireEvent.click(
    await screen.findByRole("button", { name: /App Store Open/ }),
  );
  expect(await screen.findByText("Your part")).toBeVisible();
  expect(
    screen.getByText("Create the app page. Confirm the privacy answers"),
  ).toBeVisible();
  expect(
    screen.getByText("People keep the version they installed."),
  ).toBeVisible();
});

it("keeps app identity across sales, inbox and a pending message even with duplicate names", async () => {
  history.replaceState({}, "", "/?page=money");
  vi.mocked(listProfiles).mockResolvedValue([
    aquila,
    { ...aquila, id: "two", scenario: "terminal" },
  ]);
  vi.mocked(request).mockImplementation(async (path) =>
    path.startsWith("business/money") ? { sales: [], unassigned: 0 } : [],
  );
  mount();
  const chip = await screen.findByRole("button", {
    name: "Aquila (web-console)",
  });
  fireEvent.change(screen.getByLabelText("Sales month in UTC"), {
    target: { value: "2025-02" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Test" }));
  fireEvent.click(chip);
  await waitFor(() => expect(location.search).toContain("app=web-console"));
  expect(screen.getByLabelText("Sales month in UTC")).toHaveValue("2025-02");
  expect(screen.getByRole("button", { name: "Test" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  fireEvent.click(screen.getByRole("button", { name: "People" }));
  fireEvent.click(await screen.findByRole("button", { name: "Add a message" }));
  const app = screen.getByRole("combobox", { name: "App" });
  expect(app).toHaveValue("web-console");
  fireEvent.click(screen.getByRole("button", { name: "Aquila (terminal)" }));
  await waitFor(() => expect(location.search).toContain("app=terminal"));
  expect(app).toBeInTheDocument();
  expect(app).toHaveValue("web-console");
  fireEvent.change(app, { target: { value: "" } });
  expect(screen.getByLabelText("App key")).toBeRequired();
});

it("counts a shared paper once but keeps separate apps’ listing work", () => {
  const part = {
    who: "you",
    what: "Web address",
    minutes: 3,
    waits_for: "",
    proof: "",
    office_id: "paper:site",
  };
  const shop = {
    ...website,
    parts: [part, { ...part, office_id: "", what: "Add help", minutes: 2 }],
  };
  const shops = [shop, { ...shop, id: "linux", name: "Linux" }];
  const work = preparationWork([
    { app: "a", shops },
    { app: "b", shops },
  ]);
  expect(work.count).toBe(3);
  expect(work.minutes).toBe(7);
  expect(work.papers).toHaveLength(1);
  expect(work.papers[0]?.shops).toEqual(new Set(["Your website", "Linux"]));
});

it.each([
  ["listed", "Listed"],
  ["partly_open", "Partly open"],
])(
  "keeps %s visible without claiming unrestricted access",
  async (state, label) => {
    vi.mocked(readShops).mockImplementation(async (app) => ({
      shops: [{ ...website, state: app ? state : "none" }],
      apps: [{ id: "web-console", name: "Aquila", description: "Console" }],
    }));
    history.replaceState({}, "", "/?app=web-console");
    mount();
    await screen.findByRole("button", { name: "Downloads " + label });
    expect(screen.getByTestId("street-heading")).toHaveTextContent(
      "Aquila downloads",
    );
    fireEvent.click(screen.getByRole("button", { name: "Queue" }));
    fireEvent.click(screen.getByText("All destinations"));
    fireEvent.click(screen.getByRole("button", { name: label }));
    await screen.findByRole("heading", { name: "Your website" });
    expect(document.querySelector(".plate")).toBeNull();
  },
);

it("keeps duplicate app names distinct when choosing a shop by scenario", async () => {
  vi.mocked(request).mockImplementation(async (path) =>
    path.startsWith("shops/portfolio?")
      ? Object.fromEntries(
          new URLSearchParams(path.split("?")[1])
            .getAll("profile")
            .map((id) => [
              id,
              {
                app: "editor-" + id.slice(1),
                name: "Editor",
                shops: [{ id: "website", state: "open" }],
              },
            ]),
        )
      : path === "shops/activity" || path === "builds"
        ? []
        : { seller: { kind: "me" }, papers: [] },
  );
  vi.mocked(listProfiles).mockResolvedValue(
    Array.from({ length: 6 }, (_, i) => ({
      ...aquila,
      id: `p${i}`,
      name: "Editor",
      scenario: `editor-${i}`,
    })),
  );
  history.replaceState({}, "", "/?page=street&shop=website");
  mount();
  const search = await screen.findByRole("searchbox", { name: "Search apps" });
  fireEvent.change(search, { target: { value: "missing" } });
  expect(screen.getByText("No apps match this search.")).toBeVisible();
  fireEvent.change(search, { target: { value: " EDITOR-4 " } });
  expect(screen.queryByText("Editor (editor-3)")).toBeNull();
  fireEvent.click(screen.getByText("Editor (editor-4)"));
  expect(new URLSearchParams(location.search).get("app")).toBe("editor-4");
  expect(
    await screen.findByRole("heading", { name: "Your website" }),
  ).toBeVisible();
});

it.each(["untried", "attempted", "unknown"] as const)(
  "shows an open destination with %s walk history",
  async (historyState) => {
    history.replaceState({}, "", "/?app=web-console");
    vi.mocked(readShops).mockImplementation(async (app) => ({
      shops: [
        {
          ...website,
          state: app ? "open" : "none",
          walk_history: historyState,
        },
      ],
    }));
    mount();
    const untried = historyState === "untried";
    await screen.findByText(
      untried ? "No shopper walk for Aquila" : "Aquila is open in 1 shop",
    );
    expect(
      screen.getByRole("button", {
        name: untried ? "Downloads Open · No shopper walk" : "Downloads Open",
      }),
    ).toBeVisible();
    expect(document.querySelector(".fac.open")).toBeTruthy();
  },
);

it("does not open a cloud operation on a desktop profile of the same app", async () => {
  history.replaceState({}, "", "/?page=cloud&app=web-console&profile=one");
  mount();
  expect(
    await screen.findByRole("heading", { name: "Choose another destination" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("heading", { name: "Cloud deployment" }),
  ).toBeNull();
  expect(openPreset).not.toHaveBeenCalled();
});

it("limits the opening plan choice to compatible deployments", async () => {
  history.replaceState({}, "", "/?page=plan&app=web-console");
  vi.mocked(listProfiles).mockResolvedValue([
    aquila,
    { ...aquila, id: "two", name: "Desktop beta" },
    {
      ...aquila,
      id: "web-console/staging",
      name: "Private server",
      tiers: [4],
    },
  ]);
  mount();
  expect(
    await screen.findByRole("button", { name: /Desktop beta/ }),
  ).toBeVisible();
  expect(screen.queryByText(/Private server/)).toBeNull();
  expect(openPreset).not.toHaveBeenCalled();
});

it("keeps an uncertain operation visible and scopes the deep link to its saved release", async () => {
  const operation = {
    kind: "operation",
    id: "op-1",
    app: "web-console",
    profile: "one",
    state: "ambiguous",
    revision: "1.2.0",
    channel: "stable",
    updated: new Date().toISOString(),
    release: "r-1",
  };
  vi.mocked(request).mockImplementation(async (path) =>
    path === "builds"
      ? []
      : path === "shops/activity"
        ? [
            operation,
            { ...operation, id: "op-2", app: "another", revision: "1.2.1" },
          ]
        : { seller: { kind: "me" }, papers: [] },
  );
  mount();
  const link = await screen.findByRole("link", { name: /Outcome unknown/ });
  expect(link.getAttribute("href")).toMatch(
    /^\/releases\/r-1\?app=web-console&profile=one&operation_id=op-1$/,
  );
  expect(screen.queryByText(/1.2.1/)).toBeNull();
});

it("opens a due store review on the second profile of the same app", async () => {
  vi.mocked(listProfiles).mockResolvedValue([
    aquila,
    { ...aquila, id: "beta", name: "Beta" },
  ]);
  vi.mocked(request).mockImplementation(async (path) =>
    path.startsWith("shops/portfolio?")
      ? {
          one: {
            app: "web-console",
            name: "Aquila",
            shops: [{ id: "website", state: "open" }],
          },
          beta: {
            app: "web-console",
            name: "Aquila",
            shops: [
              {
                id: "website",
                state: "none",
                store_review: {
                  latest: {
                    version: "2.0.0",
                    stage: "in_review",
                    follow_up: "2020-01-01",
                  },
                },
              },
            ],
          },
        }
      : path === "shops/activity" || path === "builds"
        ? []
        : { seller: { kind: "me" }, papers: [] },
  );
  mount();
  fireEvent.click(await screen.findByRole("button", { name: "Review" }));
  await screen.findByRole("heading", { name: "Your website" });
  expect(new URLSearchParams(location.search).get("profile")).toBe("beta");
  expect(readShops).toHaveBeenCalledWith("web-console", "beta");
});
