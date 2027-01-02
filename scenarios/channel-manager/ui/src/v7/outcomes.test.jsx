import { renderWithProviders } from "../test-utils";
import React from "react";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Outcomes, HeroTotals } from "./outcomes";
import { request } from "./request";
import { resultReport, resultValue } from "./resultReport";
vi.mock("./request", () => ({ request: vi.fn() }));
const posts = [
  {
    id: 107,
    a: 0,
    name: "First look",
    copy: "Take a look",
    st: "Published",
    link: "https://example.org/",
    d: "2026-12-24",
  },
  {
    id: 111,
    a: 1,
    name: "Short version",
    copy: "More",
    st: "Published",
    d: "2026-12-28",
  },
];
const accounts = [
  { p: "X", h: "@launch" },
  { p: "Website", h: "example.org" },
];
const report = {
  through: "2027-01-01T12:45:00Z",
  days: [
    {
      postId: 107,
      day: "2026-12-26",
      kind: "views",
      count: 270,
      latestRef: "r1",
    },
    {
      postId: 107,
      day: "2026-12-26",
      kind: "visit",
      count: 5,
      latestRef: "v1",
    },
    {
      postId: 107,
      day: "2027-01-01",
      kind: "order",
      count: 1,
      latestRef: "paid.1",
      visit: "v1",
    },
    {
      postId: 111,
      day: "2026-12-30",
      kind: "visit",
      count: 12,
      latestRef: "v2",
    },
  ],
};
function dashboard(extra = {}) {
  const edit = vi.fn();
  renderWithProviders(
    <Outcomes
      s={{ goal: "Make a sale" }}
      posts={posts}
      accounts={accounts}
      acc={(p) => accounts[p.a]}
      get={(id) => posts.find((p) => p.id === id)}
      edit={edit}
      {...extra}
    />,
  );
  return edit;
}
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close = function () {
    this.removeAttribute("open");
  };
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
it("keeps contributions from earlier visits and never divides by zero", () => {
  const short = resultReport(report, posts, 3, "Make a sale");
  expect(short.totals).toEqual([0, 12, 0, 1]);
  expect(short.lead.p.id).toBe(107);
  expect(short.dates).toEqual(["2026-12-30", "2026-12-31", "2027-01-01"]);
  expect(resultValue(short.lead.n, 3, true)).toBeNull();
  expect(resultValue([100, 5, 3, 1], 3, true)).toBe(20);
});
it("updates period, chart, evidence and follow-up from the same records", async () => {
  request.mockResolvedValue(report);
  const edit = dashboard();
  expect(
    await screen.findByRole("button", { name: "Visits 17" }),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByText("3 days"));
  expect(screen.getByRole("button", { name: "Visits 12" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("switch"));
  const chart = screen.getByRole("slider");
  fireEvent.keyDown(chart, { key: "Home" });
  expect(chart).toHaveAttribute("aria-valuetext", "Dec 30 · 12");
  fireEvent.click(screen.getByText("Rates"));
  expect(screen.getAllByText("—").length).toBeGreaterThan(0);
  fireEvent.click(screen.getByText("Attribution"));
  expect(screen.getByText(/paid.1 · Visit v1/)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText("Close"));
  fireEvent.click(screen.getByText("Draft a follow-up"));
  expect(edit).toHaveBeenCalledWith(
    expect.objectContaining({
      a: 0,
      copy: "Take a look",
      link: "https://example.org/",
      st: "Draft",
    }),
  );
});
it("recovers from a failed load and resubmits the same receipt after a failed write", async () => {
  request
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce({ ...report, days: [] })
    .mockRejectedValueOnce(new Error("Try later"))
    .mockResolvedValueOnce({ created: true })
    .mockResolvedValueOnce(report);
  dashboard();
  fireEvent.click(await screen.findByText("Retry"));
  fireEvent.click(await screen.findByText("Record event"));
  const form = within(screen.getByRole("dialog"));
  fireEvent.change(form.getByLabelText("New views in this interval"), {
    target: { value: "270" },
  });
  fireEvent.change(form.getByLabelText("Source receipt ID"), {
    target: { value: "r1" },
  });
  fireEvent.click(form.getByRole("button", { name: "Record event" }));
  expect(await form.findByText("Try later")).toBeInTheDocument();
  fireEvent.click(form.getByRole("button", { name: "Record event" }));
  expect(
    await screen.findByRole("button", { name: "Views 270" }),
  ).toBeInTheDocument();
  expect(JSON.parse(request.mock.calls[2][1].body)).toMatchObject({
    kind: "views",
    count: 270,
    postId: 107,
    ref: "r1",
  });
  expect(request.mock.calls[3][1].body).toEqual(request.mock.calls[2][1].body);
});

it("limits the Today funnel to the active campaign and opens the selected metric", async () => {
  request.mockResolvedValue(report);
  const visit = vi.fn();
  renderWithProviders(
    <HeroTotals
      s={{ goal: "Make a sale" }}
      posts={posts.slice(0, 1)}
      visit={visit}
    />,
  );
  fireEvent.click(await screen.findByRole("button", { name: "5 Visits" }));
  expect(visit).toHaveBeenCalledWith("Results", 1);
});

it("reads connected evidence on demand and separates signed orders from the manual ledger", async () => {
  const detail = vi.fn();
  const site = {
    through: report.through,
    campaign: "Spring",
    days: [
      { postId: 107, day: "2026-12-26", visits: 6, orders: 1 },
      { postId: 111, day: "2027-01-01", visits: 5, orders: 2 },
    ],
  };
  request
    .mockResolvedValueOnce(report)
    .mockResolvedValueOnce(site)
    .mockResolvedValueOnce({ offers: ["Monthly access", "Annual access"] })
    .mockResolvedValueOnce(site);
  dashboard({
    s: { name: "Spring", accounts },
    detail,
    prefs: { apps: { "Site analytics": true, "Offer Desk": true } },
  });
  fireEvent.click(await screen.findByText("Check sales"));
  const panel = within(screen.getByRole("dialog"));
  expect(await panel.findByText("3 paid orders")).toBeInTheDocument();
  expect(panel.getByText(/Saved separately · 1 order/)).toBeInTheDocument();
  fireEvent.click(panel.getByText("3 days"));
  expect(panel.getByText("2 paid orders")).toBeInTheDocument();
  fireEvent.click(panel.getByText("Offer Desk"));
  fireEvent.change(await panel.findByLabelText("Find an offer"), {
    target: { value: "Annual" },
  });
  expect(panel.queryByText("Monthly access")).toBeNull();
  expect(panel.getByText("Annual access")).toBeInTheDocument();
  fireEvent.change(panel.getByLabelText("Find an offer"), {
    target: { value: "missing" },
  });
  expect(panel.getByText("No matching active offers.")).toBeInTheDocument();
  fireEvent.click(panel.getByText("Site analytics"));
  fireEvent.click(await panel.findByText("Short version"));
  expect(detail).toHaveBeenCalledWith(posts[1]);
  expect(request.mock.calls.map((c) => c[0])).toEqual([
    "/results",
    "/results?source=site",
    "/results?source=offers",
    "/results?source=site",
  ]);
  expect(screen.getByRole("button", { name: "Orders 1" })).toBeInTheDocument();
});

it("rejects stale campaign responses and keeps manual receipts available during outages", async () => {
  request
    .mockResolvedValueOnce(report)
    .mockResolvedValueOnce({ campaign: "Elsewhere" })
    .mockRejectedValueOnce(new Error("Reader unavailable"))
    .mockResolvedValueOnce({
      through: report.through,
      campaign: "Spring",
      days: [],
    });
  dashboard({
    s: { name: "Spring", accounts },
    prefs: { apps: { "Site analytics": true } },
  });
  fireEvent.click(await screen.findByText("Check sales"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "saved campaign has changed",
  );
  fireEvent.click(screen.getByText("Try again"));
  expect(await screen.findByText("Reader unavailable")).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText("Refresh connected report"));
  expect(await screen.findByText(/No matching activity/)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText("Close"));
  expect(screen.getByText("Record event")).toBeInTheDocument();
});

it("requires explicit connection before reading the catalog", async () => {
  request.mockResolvedValue(report);
  const open = vi.fn();
  dashboard({ open });
  fireEvent.click(await screen.findByText("Check sales"));
  expect(screen.getByText("Connect Site analytics")).toBeInTheDocument();
  fireEvent.click(screen.getByText("Offer Desk"));
  fireEvent.click(screen.getByText("Connect Offer Desk"));
  expect(open).toHaveBeenCalledWith("integrate", "Offer Desk");
  expect(request).toHaveBeenCalledTimes(1);
});

it("opens diagnosis, sorts rate columns and explains missing evidence", async () => {
  const open = vi.fn(),
    detail = vi.fn(),
    showProfile = vi.fn();
  request.mockResolvedValue({
    through: report.through,
    days: [
      { ...report.days[0], count: 2000 },
      { ...report.days[0], postId: 111 },
    ],
  });
  dashboard({
    open,
    detail,
    showProfile,
    s: { goal: "Grow a waitlist", broken: true },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Sign-ups 0" }));
  fireEvent.click(screen.getByText("Sign-ups with a source"));
  expect(
    screen.getByText("No matching receipts in this period."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText("Close"));
  fireEvent.click(screen.getByText("Rates"));
  fireEvent.click(screen.getByText("Visit rate"));
  fireEvent.click(screen.getByText("Visit rate"));
  fireEvent.click(screen.getByText("Check campaign link"));
  expect(open).toHaveBeenCalledWith("change");
  const entry = screen.getByRole("button", {
    name: /Short version/,
    expanded: false,
  });
  fireEvent.click(entry);
  expect(screen.getByText("Check the destination")).toBeInTheDocument();
  fireEvent.click(screen.getByText("View profile"));
  expect(showProfile).toHaveBeenCalledWith(1);
  fireEvent.click(screen.getByText("View post"));
  expect(detail).toHaveBeenCalledWith(posts[1]);
  fireEvent.click(entry);
  expect(entry).toHaveAttribute("aria-expanded", "false");
  fireEvent.click(screen.getByRole("button", { name: "Views 2,270" }));
  const chart = screen.getByRole("slider");
  chart.getBoundingClientRect = () => ({ left: 0, width: 600 });
  chart.setPointerCapture = vi.fn();
  fireEvent.pointerDown(chart, { clientX: 600, pointerId: 1 });
  fireEvent.pointerMove(chart, {
    pointerType: "mouse",
    clientX: 100,
    buttons: 1,
  });
  fireEvent.pointerLeave(chart, { pointerType: "mouse" });
  fireEvent.keyDown(chart, { key: "End" });
  expect(chart).toHaveAttribute("aria-valuetext", "Jan 1 · 0");
});

it.each([
  ["Grow a waitlist", "Confirm sample sign-up"],
  ["Make a sale", "Confirm sample payment"],
  ["Get people to try it", "Open sample project"],
])("keeps practice for %s local", async (goal, action) => {
  request.mockResolvedValue({ ...report, days: [] });
  const open = vi.fn();
  dashboard({ accounts: [], posts: [], s: { goal }, open });
  fireEvent.click(await screen.findByText("Test with sample data"));
  fireEvent.click(screen.getByText(action));
  fireEvent.click(screen.getByText("Reset sample"));
  fireEvent.click(screen.getByText("Add account"));
  expect(open).toHaveBeenCalledWith("add");
  expect(request).toHaveBeenCalledTimes(1);
});
it("links existing observations to posts independently of campaign counts", async () => {
  request.mockResolvedValue({ ...report, days: [] });
  const detail = vi.fn(),
    showProfile = vi.fn(),
    visit = vi.fn();
  const edit = dashboard({
    detail,
    showProfile,
    visit,
    posts: [{ ...posts[0], likes: 3, external: true }],
    s: { checks: [{ id: 107, ref: "record-1", key: "Likes", value: 3 }] },
  });
  fireEvent.click(await screen.findByText(/Likes · 3 · record-1/));
  expect(detail).toHaveBeenCalled();
  fireEvent.click(screen.getByText("View X profile"));
  expect(showProfile).toHaveBeenCalledWith(0);
  fireEvent.click(screen.getByText("Plan a post"));
  expect(edit).toHaveBeenCalled();
  fireEvent.click(screen.getByText("Open Planner"));
  expect(visit).toHaveBeenCalledWith("Planner");
});

it("records the tagged visit ID then references it on an order without reposting the URL", async () => {
  request
    .mockResolvedValueOnce(report)
    .mockResolvedValueOnce({ created: true })
    .mockResolvedValueOnce(report)
    .mockResolvedValueOnce({ created: false })
    .mockResolvedValueOnce(report);
  dashboard();
  fireEvent.click(await screen.findByText("Record event"));
  let panel = within(screen.getByRole("dialog"));
  fireEvent.change(panel.getByLabelText("What did you confirm?"), {
    target: { value: "visit" },
  });
  fireEvent.change(panel.getByLabelText(/Tagged landing URL/), {
    target: { value: "https://example.org/?utm_content=107" },
  });
  fireEvent.change(panel.getByLabelText("Visit ID"), {
    target: { value: "visit-1" },
  });
  fireEvent.click(panel.getByRole("button", { name: "Record event" }));
  await screen.findByText("Recorded event.");
  fireEvent.click(screen.getByText("Record event"));
  panel = within(screen.getByRole("dialog"));
  fireEvent.change(panel.getByLabelText("What did you confirm?"), {
    target: { value: "order" },
  });
  fireEvent.change(panel.getByLabelText("Original tagged visit ID"), {
    target: { value: "visit-1" },
  });
  fireEvent.change(panel.getByLabelText("Source receipt ID"), {
    target: { value: "order-1" },
  });
  fireEvent.click(panel.getByRole("button", { name: "Record event" }));
  expect(
    await screen.findByText("This event was already counted."),
  ).toBeInTheDocument();
  expect(JSON.parse(request.mock.calls[3][1].body)).toMatchObject({
    kind: "order",
    visit: "visit-1",
    ref: "order-1",
  });
  expect(request.mock.calls[3][1].body).not.toContain("taggedUrl");
});

it("uses the original publication and checks retained sales apart from operator receipts", async () => {
  const key = "pl_G8MumkG3LARfD_rvhou7yA";
  const paid = {
    currency: "usd",
    gross: 5000,
    orders: 1,
    fees: 175,
    settlement: {
      through: report.through,
      initial: { refunded: 1000 },
      renewals: {},
      netSales: 4000,
      initialNet: 3675,
      renewalGross: 3000,
      processorNet: 6555,
    },
  };
  const cohort = {
    sessions: 10,
    buyers: 1,
    starters: 3,
    samples: 4,
    orders: 1,
    amounts: [paid],
    elapsed: true,
  };
  const comparison = {
    bindings: [
      {
        title: "Original cut",
        releaseId: "release-1",
        destinationDigest: "hash",
      },
    ],
    query: {
      links: [
        { campaign: "original", source: "youtube", published: report.through },
      ],
    },
    report: {
      from: report.through,
      through: report.through,
      observed: report.through,
      releases: [
        {
          key,
          cohort,
          week: cohort,
          month: { ...cohort, sessions: 12 },
          revisions: ["v1"],
          lateBuyers: 0,
        },
      ],
      bundle: [{ ...paid, orders: 2, gross: 7000, settlement: { ...paid.settlement, processorNet: 8465 } }],
      unlinked: [{ currency: "usd", orders: 1, gross: 2000 }],
      coverage: [{ stage: "product", state: "unknown" }],
      touchConflicts: 0,
      paymentConflicts: 0,
    },
    prior: {
      observed: report.through,
      through: report.through,
      bundle: [{
        ...paid, orders: 2, gross: 7000,
        settlement: { ...paid.settlement, processorNet: 8965, initial: { refunded: 500 } },
      }],
    },
    previous: "abc",
  };
  const nextChecks = {
    [key]: {
      cohort: {
        code: "reversal",
        because: "One charge was reversed.",
        check: "Check the published terms and the refund receipt.",
        alternative: "If they agree, replay delivery.",
      },
      month: {
        code: "verify_payments",
        because: "Payment coverage is incomplete.",
        check: "Trace the missing month.",
        alternative: "Check the processor receipt.",
      },
    },
  };
  request
    .mockResolvedValueOnce(report)
    .mockResolvedValueOnce({ campaign: "Renamed", comparison, nextChecks })
    .mockResolvedValueOnce({ historical: true, comparison, nextChecks })
    .mockRejectedValueOnce(new Error("Reader unavailable"));
  dashboard({
    posts:[],
    s: { name: "Current", accounts },
    prefs: { apps: { "Site analytics": true } },
  });
  fireEvent.click(await screen.findByText("Check sales"));
  const panel = within(screen.getByRole("dialog"));
  expect(await panel.findByText("Original cut")).toBeInTheDocument();
  expect(
    panel.getByText("Start rate 30% · Purchase rate 10%"),
  ).toBeInTheDocument();
  expect(panel.getByText(/Offer match unknown/)).toBeInTheDocument();
  expect(panel.getByText(/After fees per eligible visit/)).toHaveTextContent(
    "USD 3.68",
  );
  expect(panel.getByText(/1 of 2 orders linked/)).toHaveTextContent(
    "71.4% of gross",
  );
  expect(panel.getByText("Initial refunds up USD 5.00")).toBeInTheDocument();
  expect(panel.getByText("Processor net down USD 5.00")).toBeInTheDocument();
  expect(panel.queryByText(/Initial gross up/)).toBeNull();
  expect(panel.getByText(/Check the published terms/)).toBeInTheDocument();
  expect(panel.getByText("1 of 10 visits led to a sale")).toBeInTheDocument();
  expect(panel.getByText(/If they agree, replay delivery/)).toBeInTheDocument();
  expect(panel.getByText(/Placement pl_/)).toHaveTextContent(key);
  fireEvent.click(panel.getByText("30 days"));
  expect(panel.getByText("1 of 12 visits led to a sale")).toBeInTheDocument();
  expect(panel.getByText(/Trace the missing month/)).toBeInTheDocument();
  expect(panel.queryByText(/Check the published terms/)).not.toBeInTheDocument();
  fireEvent.click(panel.getByText("Previous comparison"));
  expect(await panel.findByText(/Historical evidence/)).toBeInTheDocument();
  expect(panel.getByText(/At the time of this snapshot/)).toBeInTheDocument();
  expect(request).toHaveBeenLastCalledWith(
    "/results?source=site&snapshot=abc",
    {},
  );
  fireEvent.click(panel.getByText("Check current sales"));
  expect(await panel.findByRole("alert")).toHaveTextContent(
    "Reader unavailable",
  );
  expect(panel.queryByText("Original cut")).toBeNull();
  expect(request).toHaveBeenLastCalledWith("/results?source=site", {
    method: "POST",
  });
});
