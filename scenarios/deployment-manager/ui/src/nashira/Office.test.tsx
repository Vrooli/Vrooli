import {
  cleanup,
  screen,
  fireEvent,
  waitFor,
  within,
} from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, it, expect, vi } from "vitest";
import { Office } from "./Office";
import { dueAlerts, type OfficeData } from "./officeState";
import { request, readShops } from "./shops";

vi.mock("./pendingMessages", () => ({
  usePendingMessages: () => ({ data: [], dataUpdatedAt: 0, isError: false }),
}));
vi.mock("./shops", () => ({ request: vi.fn(), readShops: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
function fresh(): OfficeData {
  return {
    revision: 3,
    seller: {
      kind: "company",
      name: "Hidden fixture",
      email: "",
      address: "",
      phone: "",
    },
    papers: [
      {
        id: "site",
        name: "Web address",
        state: "soon",
        days: 12,
        ends: "2027-01-06",
        shops: ["website", "linux"],
      },
    ],
    rules: { price: "ask" },
    alerts: { paper: "week" },
    later: [],
    diary: [],
  };
}
function show(turn?: "turn", apps: string[] = []) {
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  renderWithProviders(
    <Office
      start={turn}
      apps={apps}
      dark={false}
      toggle={vi.fn()}
      listing={vi.fn()}
    />,
  );
}
it("shows one renewal for two shops and saves Later with the current revision", async () => {
  const data = fresh();
  vi.mocked(request)
    .mockResolvedValueOnce(data)
    .mockResolvedValueOnce({ ...data, later: ["paper:site"], revision: 4 });
  show("turn");
  expect(
    await screen.findByRole("heading", { name: "Web address" }),
  ).toBeTruthy();
  fireEvent.click(screen.getByText("Later"));
  expect(
    await screen.findByRole("heading", { name: "For later" }),
  ).toBeTruthy();
  expect(request).toHaveBeenCalledWith(
    "office",
    { kind: "later", id: "paper:site", value: "later", revision: 3 },
    "PUT",
  );
});
it("keeps the last confirmed rule after a refused write", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(fresh())
    .mockRejectedValueOnce(new Error("Office changed elsewhere"));
  show();
  fireEvent.click(await screen.findByText("Agents"));
  const rule = within(screen.getByRole("group", { name: "Change a price" }));
  fireEvent.click(rule.getByText("Go ahead"));
  await waitFor(() =>
    expect(screen.getByRole("alert").textContent).toContain(
      "Office changed elsewhere",
    ),
  );
  expect(rule.getByText("Ask me").getAttribute("aria-pressed")).toBe("true");
});
it("holds weekly reminders until Monday morning", () => {
  expect(dueAlerts(fresh(), new Date(2026, 11, 28, 7))).toEqual([]);
  expect(dueAlerts(fresh(), new Date(2026, 11, 28, 8))).toEqual([
    "Web address · Ends in 12 days",
  ]);
  expect(dueAlerts(fresh(), new Date(2026, 11, 29, 8))).toEqual([]);
});
it("uses one draft across shops and preserves unrelated listing fields", async () => {
  const draft = {
    revision: 2,
    app: "hidden",
    name: "Hidden",
    privacy: "https://example.invalid/privacy",
    price: { monthly_cents: 500, trial_days: 7, audience: "" },
  };
  const shops = [
    { id: "website", parts: [{ what: "Add help", who: "You" }] },
    { id: "linux", parts: [{ what: "Add help", who: "You" }] },
  ];
  const office = { ...fresh(), papers: [] };
  const saved = {
    ...draft,
    price: { ...draft.price, monthly_cents: 600, audience: "new" },
  };
  vi.mocked(request).mockImplementation(async (path, _, method) => {
    if (path === "office") return office;
    if (method === "PUT") return saved;
    return { shops, listing: draft };
  });
  show("turn", ["hidden", "hidden"]);
  expect(
    await screen.findByRole("heading", { name: "What should Hidden cost?" }),
  ).toBeTruthy();
  expect(screen.getByText("2 left")).toBeTruthy();
  fireEvent.click(screen.getByLabelText("More"));
  fireEvent.click(screen.getByText("That’s the price"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("shops/listing", saved, "PUT"),
  );
});
it("keeps seller edits local until saved and includes personal account date", async () => {
  vi.mocked(request).mockResolvedValue(fresh());
  show();
  fireEvent.click(await screen.findByText("Seller"));
  fireEvent.click(screen.getByText("Edit seller"));
  fireEvent.click(screen.getByText("Just me"));
  fireEvent.change(screen.getByLabelText("Seller name"), {
    target: { value: "Test seller" },
  });
  fireEvent.change(screen.getByLabelText(/Personal Play/), {
    target: { value: "2026-01-01" },
  });
  expect(request).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("Save seller"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "office",
      {
        kind: "seller",
        seller: {
          ...fresh().seller,
          name: "Test seller",
          kind: "me",
          play_joined: "2026-01-01",
        },
        revision: 3,
      },
      "PUT",
    ),
  );
});
it("drops old expiry dates for pending papers and permits cancellation", async () => {
  vi.mocked(request).mockResolvedValue(fresh());
  show();
  fireEvent.click(await screen.findByText("Web address"));
  fireEvent.click(screen.getByLabelText("Close"));
  expect(screen.queryByLabelText("Status")).toBeNull();
  fireEvent.click(screen.getByText("Web address"));
  fireEvent.change(screen.getByLabelText(/Ends on/), {
    target: { value: "2027-04-04" },
  });
  fireEvent.change(screen.getByLabelText("Status"), {
    target: { value: "waiting" },
  });
  expect(screen.queryByLabelText(/Ends on/)).toBeNull();
  fireEvent.click(screen.getByText("Save paper"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "office",
      {
        kind: "paper",
        id: "site",
        record: { status: "waiting", ends: "" },
        revision: 3,
      },
      "PUT",
    ),
  );
});
it("can leave and resume a turn without changing papers, then edit reminder frequency", async () => {
  vi.mocked(request).mockResolvedValue(fresh());
  show();
  fireEvent.click(await screen.findByText("Your part"));
  fireEvent.click(screen.getByLabelText("Back to Office"));
  fireEvent.click(screen.getByText("Your part"));
  fireEvent.click(screen.getByLabelText("Stop for now"));
  fireEvent.click(screen.getByText("Alerts"));
  const select = screen.getByLabelText("When: A paper runs out in a month");
  const preview = screen.getByRole("button", {
    name: "A paper runs out in a month",
  });
  fireEvent.click(preview);
  expect(preview).toHaveAttribute("aria-pressed", "true");
  fireEvent.change(select, { target: { value: "day" } });
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "office",
      expect.objectContaining({ kind: "alert", value: "day", revision: 3 }),
      "PUT",
    ),
  );
});
it("retries a failed workspace read then shows diary events as a group", async () => {
  const at = "2026-12-01T10:00:00Z";
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValue({
      ...fresh(),
      diary: [
        { at, event: "First check", actor: "Operator" },
        { at, event: "Second check", actor: "Agent" },
      ],
    });
  show();
  fireEvent.click(await screen.findByText("Try again"));
  fireEvent.click(await screen.findByText("Diary"));
  expect(screen.getByText("First check")).toBeVisible();
  expect(screen.getByText("Agent")).toBeVisible();
  expect(screen.getAllByRole("heading", { level: 2 })).toHaveLength(1);
});
it("does not count an unreachable app as having finished its part", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ ...fresh(), papers: [] })
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValue({
      shops: [{ id: "website", parts: [{ who: "You", what: "Add help" }] }],
    });
  show("turn", ["hidden"]);
  await screen.findByText("Couldn’t check every app");
  expect(screen.queryByText("That’s all of it")).toBeNull();
  fireEvent.click(screen.getByText("Try again"));
  await screen.findByText("hidden · Add help");
  expect(screen.getByText("Edit listing")).toBeVisible();
});
it("opens the blocking paper from the selected calendar", async () => {
  const office = fresh();
  office.papers = office.papers.map((p) => ({
    ...p,
    state: "missing",
    days: 0,
    ends: "",
  }));
  vi.mocked(request)
    .mockResolvedValueOnce(office)
    .mockResolvedValue({
      shops: [
        {
          id: "website",
          name: "Web",
          parts: [
            {
              office_id: "paper:site",
              who: "you",
              what: "Web address · missing",
            },
          ],
          state: "working",
          opening: { date: "2027-01-01", days: 1, steps: [] },
        },
      ],
    });
  show(undefined, ["hidden"]);
  fireEvent.change(await screen.findByLabelText("Estimate opening days"), {
    target: { value: "hidden" },
  });
  fireEvent.click(await screen.findByText("Today"));
  expect(screen.getByRole("dialog", { name: "Web address" })).toBeVisible();
});

it("limits preparation to the saved profile while retaining active shop work", async () => {
  const office = { ...fresh(), papers: [] };
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  const shop = (id: string, state: string) => ({
    id,
    state,
    parts: [{ what: "Write for " + id, who: "you" }],
  });
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === "office") return office;
    return {
      shops: [
        shop("website", "none"),
        shop("ios", "none"),
        shop("linux", "working"),
      ],
    };
  });
  renderWithProviders(
    <Office
      start="turn"
      apps={["notes"]}
      plans={{ notes: { profile: "p1", planned: ["website"] } }}
      dark={false}
      toggle={vi.fn()}
      listing={vi.fn()}
    />,
  );
  const task = await screen.findByRole("heading", {
    name: /Write for website/,
  });
  expect(task).toHaveTextContent("Write for linux");
  expect(task).not.toHaveTextContent("Write for ios");
  expect(request).toHaveBeenCalledWith("shops?app=notes&profile=p1");
});

it("requires a fresh decision before clearing tests for a different seller account", async () => {
  const data = fresh();
  data.seller.kind = "me";
  data.play = { notes: { people: 12 } };
  vi.mocked(request).mockResolvedValue(data);
  show();
  fireEvent.click(await screen.findByText("Seller"));
  fireEvent.click(screen.getByText("Edit seller"));
  fireEvent.click(screen.getByRole("button", { name: "A company" }));
  const save = screen.getByRole("button", { name: "Save seller" });
  expect(save).toBeDisabled();
  fireEvent.click(
    screen.getByLabelText(/Reset saved Google Play test progress for 1 app/),
  );
  expect(save).toBeEnabled();
  fireEvent.click(screen.getByText("Just me"));
  fireEvent.change(screen.getByLabelText(/Personal Play/), {
    target: { value: "2025-02-01" },
  });
  expect(save).toBeDisabled();
  expect(request).toHaveBeenCalledTimes(1);
});

it("saves a shared answer once against the displayed listing revision", async () => {
  const office = { ...fresh(), papers: [] };
  const draft = {
    app: "notes",
    name: "Notes",
    revision: 8,
    price: { monthly_cents: 200, audience: "new" },
    facts: { sharing: { source: "operator", value: "Nobody" } },
  };
  const shops = ["App Store", "Chrome"].map((name) => ({
    name,
    id: name,
    parts: [
      {
        question_id: "collect",
        what: "What does " + name + " collect?",
        who: "you",
        minutes: 2,
      },
    ],
  }));
  let answered = false;
  vi.mocked(request).mockImplementation(async (path, body, method) => {
    if (path === "office") return office;
    if (method === "PUT") {
      answered = true;
      return body;
    }
    return { shops: answered ? [] : shops, listing: draft };
  });
  show("turn", ["notes"]);
  const field = await screen.findByLabelText("Your answer");
  expect(screen.getByText("1 left")).toBeVisible();
  expect(screen.getByText("Notes · App Store · Chrome")).toBeVisible();
  expect(screen.getByText("Save answer")).toBeDisabled();
  fireEvent.change(field, { target: { value: " Notes only " } });
  fireEvent.click(screen.getByText("Save answer"));
  await screen.findByText("That’s all of it");
  expect(request).toHaveBeenCalledWith(
    "shops/listing",
    {
      ...draft,
      facts: {
        ...draft.facts,
        collect: { source: "operator", value: "Notes only" },
      },
    },
    "PUT",
  );
});

it("opens the destination for a shop task instead of editing listing text", async () => {
  const office = { ...fresh(), papers: [] };
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  vi.mocked(request).mockImplementation(async (path) =>
    path === "office"
      ? office
      : {
          shops: [
            {
              id: "chrome",
              name: "Chrome",
              state: "open",
              parts: [
                {
                  who: "you",
                  shop_action: "verify-install",
                  what: "Check installation",
                  proof: "Open the published version",
                },
              ],
            },
          ],
        },
  );
  const visit = vi.fn();
  renderWithProviders(
    <Office
      start="turn"
      apps={["notes"]}
      dark={false}
      toggle={vi.fn()}
      listing={vi.fn()}
      visit={visit}
    />,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Open Chrome" }));
  expect(visit).toHaveBeenCalledWith("notes", "chrome");
  expect(screen.queryByText("Edit listing")).toBeNull();
});

it("opens the recorded profile from local diary days and retains alerts outside the diary", async () => {
  const now = new Date();
  const prior = new Date(now);
  prior.setDate(prior.getDate() - 1);
  const entry = {
    actor: "Your website",
    source: "shop",
    app: "editor",
    shop: "website",
    profile: "dev",
    version: "2",
    event: "Trial stopped",
    at: prior.toISOString(),
  } as const;
  const names = new Map([["editor", "Writer"]]);
  const visit = vi.fn();
  const data = {
    ...fresh(),
    papers: [],
    alerts: { shop: "any" },
    diary: [
      {
        at: now.toISOString(),
        actor: "operator-id",
        mine: true,
        event: "Saved",
      },
      entry,
    ],
    reminders: [
      { ...entry, category: "shop", version: "3", at: now.toISOString() },
    ],
  };
  expect(dueAlerts(data, now, names)).toEqual([
    "Your website · Writer 3 · Trial stopped",
  ]);
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  vi.mocked(request).mockResolvedValue(data);
  renderWithProviders(
    <Office
      apps={["editor"]}
      names={names}
      visit={visit}
      dark={false}
      toggle={vi.fn()}
      listing={vi.fn()}
    />,
  );
  fireEvent.click(await screen.findByText("Diary"));
  expect(screen.getByText("Yesterday")).toBeVisible();
  expect(screen.getByText("Today")).toBeVisible();
  expect(screen.getByText("You")).toBeVisible();
  expect(screen.queryByText("operator-id")).toBeNull();
  fireEvent.click(screen.getByText("Writer 2 · Trial stopped"));
  expect(visit).toHaveBeenCalledWith("editor", "website", "dev");
});

it("keeps unresolved inbox reminders until answered and respects each schedule", () => {
  const data = fresh();
  data.alerts = { refund: "day", refusal: "any" };
  const pending = [{ app: "x", count: 2, refunds: 1, refusals: 1 }];
  const names = new Map([["x", "Nooch"]]);
  expect(dueAlerts(data, new Date(2026, 11, 29, 7), names, pending)).toEqual([
    "Nooch · 1 store refusal",
  ]);
  expect(dueAlerts(data, new Date(2026, 11, 29, 8), names, pending)).toEqual([
    "Nooch · 1 refund request",
    "Nooch · 1 store refusal",
  ]);
  expect(dueAlerts(data, new Date(2026, 11, 29, 8), names, [])).toEqual([]);
});

it("keeps unconfirmed papers missing and points to the provider", async () => {
  const v = fresh();
  const [paper] = v.papers;
  if (!paper) throw new Error("Missing test paper");
  Object.assign(paper, {
    id: "biz",
    name: "Business number",
    state: "missing",
    ends: "",
    estimate_days: 30,
  });
  vi.mocked(request).mockResolvedValue(v);
  show();
  fireEvent.click(await screen.findByText("Business number"));
  expect(screen.getByLabelText("Status")).toHaveValue("missing");
  expect(screen.getByRole("link", { name: /Find or request/ })).toHaveAttribute(
    "href",
    "https://www.dnb.com/duns/get-a-duns.html",
  );
  expect(screen.getByText(/Allow about 30 days/)).toBeVisible();
});
