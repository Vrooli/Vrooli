import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import {
  renderWithProviders,
  expectNoA11yViolations,
} from "@vrooli/api-base/testing";
import { useLocation } from "react-router-dom";
import { listCloudDeployments } from "../lib/api";
import { landingApp } from "./websiteStatus";
import { Street } from "./Street";
import { request, type Shop } from "./shops";

vi.mock("../lib/api", () => ({ listCloudDeployments: vi.fn() }));
vi.mock("./shops", async (original) => ({
  ...(await original<typeof import("./shops")>()),
  request: vi.fn(),
}));
const download: Shop = {
  id: "website",
  private_installer: true,
  name: "Your website",
  building: "awning",
  state: "none",
  parts: [],
  actions: [],
  reviewer: "You",
  papers: [],
  accepts: ["linux"],
  fee: "",
  checked_on: "",
  stop: "",
  back: "",
  review_time: "",
  small_start: "",
};
const play: Shop = {
  ...download,
  id: "play",
  store_setup: { account: "play", business: [] },
  name: "Google Play",
  parts: [
    {
      what: "Google Play account · missing",
      who: "you",
      minutes: 3,
      waits_for: "",
      proof: "",
      office_id: "paper:play",
    },
  ],
};
const probe = { live: true, domain: "example.org", mode: "Waitlist" };
function RouteProbe() {
  const { search } = useLocation();
  return <span data-testid="route">{search}</span>;
}
type Overrides = Partial<React.ComponentProps<typeof Street>>;
function mount({
  state = "none",
  route = "/",
  phone = false,
  store = play,
  overrides = {} as Overrides,
} = {}) {
  const website = vi.fn(),
    prepare = vi.fn(),
    visit = vi.fn(),
    office = vi.fn();
  const view = renderWithProviders(
    <>
      <RouteProbe />
      <Street
        rows={[
          {
            name: "Editor",
            app: "edit",
            shops: [{ ...download, state }, store],
          },
        ]}
        catalog={[download, store]}
        selected=""
        phone={phone}
        website={website}
        prepare={prepare}
        choose={vi.fn()}
        add={vi.fn()}
        money={vi.fn()}
        office={office}
        visit={visit}
        {...overrides}
      />
    </>,
    { route },
  );
  return { ...view, website, prepare, visit, office };
}
beforeEach(() => {
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [],
  });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.mocked(request).mockImplementation(async (path) =>
    path.startsWith("website?")
      ? probe
      : path === "office"
        ? { seller: { kind: "me" }, papers: [] }
        : [],
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

it("keeps a live waitlist distinct from an unverified installer in both views", async () => {
  const { website, prepare, visit, container } = mount();
  await screen.findByText("example.org is live");
  expect(screen.getByText("Waitlist open")).toBeVisible();
  expect(await screen.findByText("Connect deployment history")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "example.org Live" }));
  expect(website).toHaveBeenCalledOnce();
  expect(visit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Prepare" }));
  expect(prepare).toHaveBeenCalledWith("edit");
  fireEvent.click(screen.getByLabelText("Queue"));
  expect(screen.getByText("Downloads · No verified installer")).toBeVisible();
  expect(screen.getByText("Google Play account · missing")).toBeVisible();
  fireEvent.click(screen.getByText("View site"));
  expect(website).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByText("All destinations"));
  fireEvent.click(within(screen.getByRole("table")).getByText("Add"));
  expect(visit).toHaveBeenCalledWith("website", "edit");
  await expectNoA11yViolations(container);
});
it("does not treat an open download channel as a successful public probe", async () => {
  vi.mocked(request).mockImplementation(async (path) => {
    if (path.startsWith("website?")) throw new Error("timeout");
    return path === "office" ? { seller: { kind: "me" }, papers: [] } : [];
  });
  const { website } = mount({ state: "open", phone: true });
  await screen.findByRole("heading", { name: "Check website" });
  expect(screen.getByText("Couldn’t confirm availability")).toBeVisible();
  expect(document.querySelector(".fac.open")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Website Check" }));
  expect(website).toHaveBeenCalledOnce();
});
it("keeps the landing filter focused in the queue and on the street", async () => {
  mount({ route: "/?landing=1&queue=1" });
  await screen.findByText("example.org is live");
  expect(screen.queryByText("Prepare")).toBeNull();
  expect(screen.queryByText("Set up")).toBeNull();
  fireEvent.click(screen.getByLabelText("Street view"));
  expect(screen.getAllByTestId("shop-door")).toHaveLength(1);
  expect(screen.queryByText("Shop tasks")).toBeNull();
});

it("routes a missing store account to setup for that specific app from both views", async () => {
  mount();
  fireEvent.click(
    await screen.findByRole("button", { name: "Google Play Setup" }),
  );
  expect(screen.getByTestId("route")).toHaveTextContent(
    "page=stores&app=edit&shop=play",
  );
  fireEvent.click(screen.getByLabelText("Queue"));
  fireEvent.click(screen.getByText("Set up"));
  expect(screen.getByTestId("route")).toHaveTextContent(
    "page=stores&app=edit&shop=play",
  );
});

it("uses inventory to find a linked live server even without a build identity", async () => {
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [
      {
        scenario_id: landingApp,
        domain: probe.domain,
        environment: "production",
        deployment_id: "prod",
        target_id: "server",
        status: "running",
      },
    ],
  });
  mount();
  expect(await screen.findByText("Review customer checks")).toBeVisible();
  expect(screen.queryByText("Connect deployment history")).toBeNull();
});
it("does not tell operators to connect a new server if the inventory is unavailable", async () => {
  vi.mocked(listCloudDeployments).mockRejectedValue(new Error("timeout"));
  mount();
  expect(await screen.findByText("Check server access")).toBeVisible();
  expect(screen.getByText("example.org is live")).toBeVisible();
});

it("keeps the Mac App Store review separate from the app’s direct download", async () => {
  const mac: Shop = {
    ...download,
    id: "mac",
    profile: "mac-release",
    name: "Mac",
    state: "open",
    mac_app_store: {
      dashboard: "App Store Connect",
      url: "https://appstoreconnect.apple.com/apps",
      latest: {
        version: "1.2",
        digest: "d".repeat(64),
        recorded_at: "2026-01-02T14:00:00Z",
        reference: "review-1",
        stage: "approved",
        revision: 2,
      },
    },
  };
  const { visit } = mount({ store: mac });
  fireEvent.click(await screen.findByRole("button", { name: "Review" }));
  expect(screen.getByTestId("route")).toHaveTextContent(
    "page=stores&app=edit&shop=mac&profile=mac-release",
  );
  expect(visit).not.toHaveBeenCalled();
});

it.each([
  ["Testing", "", "Live · Test payments"],
  ["Live catalog", "c".repeat(64), "Live · Build identified"],
])(
  "reports %s separately from site availability",
  async (mode, build, label) => {
    vi.mocked(request).mockImplementation(async (path) =>
      path.startsWith("website?")
        ? { ...probe, mode, build }
        : path === "office"
          ? { seller: { kind: "me" }, papers: [] }
          : [],
    );
    mount({ route: "/?queue=1" });
    expect(await screen.findByText(label)).toBeVisible();
  },
);

it("previews an unsaved candidate, keeps queue mode, and never opens a deployment on selection", async () => {
  const plugin = { ...download, id: "dir", name: "AI directories" };
  const { prepare, visit } = mount({
    route: "/?queue=1",
    overrides: {
      rows: [],
      suggestedApp: { id: "writer", name: "Writer", description: "Editor" },
      catalog: [download, play, plugin],
    },
  });
  await screen.findByText("example.org is live");
  fireEvent.click(screen.getByRole("button", { name: "Writer" }));
  expect(screen.getByText("Writer downloads")).toBeVisible();
  expect(screen.getByTestId("route")).toHaveTextContent(
    "candidate=writer&queue=1",
  );
  expect(prepare).not.toHaveBeenCalled();
  expect(visit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("All destinations"));
  const row = screen.getByText("Downloads").parentElement?.parentElement;
  if (!row) throw Error("Missing download destination");
  fireEvent.click(within(row).getByText("View"));
  expect(prepare).toHaveBeenCalledWith("writer");
  fireEvent.click(screen.getByText("Prepare"));
  expect(prepare).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button", { name: "Landing page" }));
  expect(screen.getByTestId("route")).toHaveTextContent("landing=1&queue=1");
  expect(screen.queryByText("Prepare")).toBeNull();
  fireEvent.click(screen.getByLabelText("Street view"));
  expect(screen.getAllByTestId("shop-door")).toHaveLength(1);
});
it.each([
  ["play", "Google Play", "page=stores&app=writer&shop=play"],
  ["dir", "AI directories", "page=deploy&target=plugin"],
])(
  "routes a new candidate’s %s door to its setup",
  async (id, name, target) => {
    mount({
      overrides: {
        rows: [],
        suggestedApp: { id: "writer", name: "Writer", description: "" },
        catalog: [{ ...play, id, name }],
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: name + " Add" }));
    expect(screen.getByTestId("route")).toHaveTextContent(target);
  },
);

it("keeps the app selector usable with broken icons and filters both queue views", async () => {
  const rows = Array.from({ length: 6 }, (_, i) => ({
    app: "edit" + String(i),
    name: "Editor " + String(i),
    shops: [download, play],
  }));
  const { prepare, visit } = mount({ overrides: { rows } });
  const icon = screen
    .getByRole("button", { name: "Editor 1" })
    .querySelector("img");
  if (!icon) throw Error("Missing app icon");
  fireEvent.error(icon);
  expect(icon).not.toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Google Play Setup" }));
  expect(visit).toHaveBeenCalledWith("play", "");
  fireEvent.click(screen.getByText("View all 6 apps"));
  fireEvent.click(screen.getByText("All destinations"));
  const search = screen.getByLabelText("Search apps");
  fireEvent.change(search, { target: { value: "unavailable" } });
  expect(screen.getByText("No apps match this search.")).toBeVisible();
  expect(screen.queryByText("Prepare")).toBeNull();
  fireEvent.change(search, { target: { value: "EDIT4" } });
  expect(screen.getAllByRole("rowheader")).toHaveLength(1);
  fireEvent.click(screen.getByText("Prepare"));
  expect(prepare).toHaveBeenCalledWith("edit4");
});

it("opens a specific Office paper when it is not an account", async () => {
  mount({
    route: "/?queue=1",
    overrides: { selected: "edit" },
    store: { ...play, store_setup: undefined },
  });
  fireEvent.click(await screen.findByText("Set up"));
  expect(screen.getByTestId("route")).toHaveTextContent(
    "page=turn&app=edit&paper=play",
  );
});

it("preserves the full shop checklist from the estimated opening calendar", async () => {
  const { visit } = mount({
    overrides: { selected: "edit" },
    store: {
      ...play,
      opening: {
        date: "2027-10-12",
        days: 2,
        steps: [],
        play: {
          today: "2027-10-10",
          since: "2027-09-28",
          checked: "2027-10-09",
          people: 12,
          access: false,
          minimum: 12,
          duration: 14,
          day: 12,
          reason: "Confirm continuous testing",
          required: true,
          pending: true,
        },
      },
    },
  });
  fireEvent.click(
    await screen.findByRole("button", { name: /Google Play · 2027-10-12/ }),
  );
  expect(visit).toHaveBeenCalledWith("play", "edit");
  expect(screen.getByText("Confirm continuous testing")).toBeVisible();
  fireEvent.click(screen.getByText("Review"));
  expect(visit).toHaveBeenCalledTimes(2);
  expect(visit).toHaveBeenLastCalledWith("play", "edit");
});

function taskResponses({
  seller = "me",
  papers = [],
  messages = [],
  trial,
  fail = false,
}: {
  seller?: string;
  papers?: object[];
  messages?: object[];
  trial?: object;
  fail?: boolean;
}) {
  vi.mocked(request).mockImplementation(async (path) => {
    if (path.startsWith("website?")) return probe;
    if (fail) throw Error("Disconnected");
    if (path === "office") return { seller: { kind: seller }, papers };
    if (path.includes("/trial?")) return trial;
    return messages;
  });
}

it("distinguishes missing seller identity from paper renewal and overdue documents", async () => {
  taskResponses({
    seller: "",
    papers: [
      { name: "Membership", state: "soon", days: 2, shops: ["play"] },
      { name: "Certificate", state: "expired", shops: ["missing"] },
    ],
  });
  const { office } = mount();
  fireEvent.click(await screen.findByText("Choose"));
  expect(office).toHaveBeenCalledWith(true);
  const tasks = within(screen.getByRole("region", { name: "Shop tasks" }));
  expect(tasks.getByText("Membership ends in 2 days")).toBeVisible();
  expect(tasks.getByText("Google Play")).toBeVisible();
  expect(tasks.getByText("Certificate expired")).toBeVisible();
  fireEvent.click(tasks.getAllByText("Renew")[0] ?? document.body);
  expect(office).toHaveBeenCalledWith(false);
});

it("routes each failed read to its own recovery path", async () => {
  taskResponses({ fail: true });
  const people = vi.fn();
  const { office, visit } = mount({
    store: { ...play, trial_profile: "p" },
    overrides: { people, selected: "edit" },
  });
  fireEvent.click(await screen.findByText("Office"));
  fireEvent.click(await screen.findByText("Read"));
  fireEvent.click(await screen.findByText("Check"));
  expect(office).toHaveBeenCalledWith(false);
  expect(people).toHaveBeenCalledWith("edit");
  expect(visit).toHaveBeenCalledWith("play", "edit");
});
it.each(["launch_failed", "owner"])(
  "opens the stopped trial profile for %s",
  async (cause) => {
    taskResponses({
      trial: {
        state: "stopped",
        version: "2.1",
        failed: 1,
        admitted: 3,
        stop_cause: cause,
      },
    });
    const versions = vi.fn();
    mount({
      store: { ...play, trial_profile: "alpha" },
      overrides: { versions },
    });
    fireEvent.click(await screen.findByText("See why"));
    expect(
      screen.getByText(
        cause === "owner"
          ? "Editor 2.1 is stopped"
          : "Editor 2.1 stopped itself",
      ),
    ).toBeVisible();
    expect(versions).toHaveBeenCalledWith("edit", "alpha");
  },
);
it.each([
  {
    count: 2,
    refunds: 1,
    due: "2026-12-15T09:10:00Z",
    label: /Refund reply due/,
  },
  { count: 1, refusals: 1, label: /A shop refused/ },
  { count: 1, label: /Check the draft/ },
])(
  "routes only the selected app’s pending messages ($label)",
  async ({ label, ...message }) => {
    taskResponses({
      messages: [
        { app: "other", count: 3 },
        { app: "edit", ...message },
      ],
    });
    const people = vi.fn();
    mount({ overrides: { people, selected: "edit" } });
    fireEvent.click(await screen.findByText("Read messages"));
    expect(screen.getByText(label)).toBeVisible();
    expect(screen.queryByText(/3 messages/)).toBeNull();
    expect(people).toHaveBeenCalledWith("edit");
  },
);
