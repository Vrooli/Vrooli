import { useState } from "react";
import { cleanup, waitFor, screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { it, expect, vi, afterEach } from "vitest";
import { Money, People, StreetSales } from "./Money";
import { request } from "./shops";
vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
function show(people = false) {
  function Workspace() {
    const [scope, setScope] = useState("hidden");
    const Page = people ? People : Money;
    return <Page scope={scope} setScope={setScope} names={new Map()} />;
  }
  renderWithProviders(<Workspace />);
}
it("separates test payments, currencies and apps", async () => {
  const sale = {
    app: "hidden",
    shop: "website",
    currency: "usd",
    gross: 1099,
    orders: 1,
    matched: 1,
    live: true,
  };
  vi.mocked(request).mockResolvedValue({
    sales: [
      sale,
      { ...sale, app: "other" },
      { ...sale, currency: "eur" },
      { ...sale, live: false, gross: 4500 },
    ],
    unassigned: 2,
    activity: [{ app: "hidden", downloads: 2, updates: 5 }],
    offers: [
      {
        apps: ["hidden", "other"],
        name: "Together",
        amount: 4000,
        currency: "usd",
        interval: "month",
      },
    ],
  });
  show();
  expect(
    await screen.findByRole("heading", { name: "$10.99" }),
  ).toBeInTheDocument();
  expect(screen.getByText("2 authorized")).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Currency"), {
    target: { value: "eur" },
  });
  expect(screen.getByRole("heading", { name: "€10.99" })).toBeVisible();
  fireEvent.change(screen.getByLabelText("Currency"), {
    target: { value: "usd" },
  });
  expect(screen.getByText("$40.00 / month")).toBeInTheDocument();
  fireEvent.click(screen.getByText("All apps"));
  expect(screen.getByRole("heading", { name: "$21.98" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Test" }));
  expect(screen.getByRole("heading", { name: "$45.00" })).toBeInTheDocument();
  fireEvent.click(screen.getByText("Live"));
  fireEvent.click(screen.getByRole("button", { name: "other" }));
  fireEvent.change(screen.getByLabelText("Sales month in UTC"), {
    target: { value: "2020-03" },
  });
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("business/money?month=2020-03"),
  );
});
it("never shows a read failure as zero sales", async () => {
  vi.mocked(request).mockRejectedValue(new Error("unavailable"));
  show();
  expect(await screen.findByRole("alert")).toHaveTextContent("unavailable");
  expect(screen.queryByText(/sales counted/)).toBeNull();
});
it("shows a refund deadline and leaves delivery to the operator", async () => {
  vi.mocked(request).mockResolvedValue([
    {
      id: 1,
      key: "review1",
      app: "hidden",
      kind: "Refund",
      notice: "handed_off",
      shop: "Website",
      due: "2027-01-01T00:00:00Z",
      body: "Refund please",
      draft: "Thanks",
      answered: false,
      revision: 1,
    },
  ]);
  show(true);
  expect(await screen.findByText(/Due/)).toBeInTheDocument();
  expect(screen.getByText(/Phone delivery is unconfirmed/)).toBeInTheDocument();
  expect(screen.getByRole("textbox")).toHaveValue("Thanks");
  expect(screen.queryByRole("button", { name: "Send" })).toBeNull();
});
it("keeps a store refusal attached to the app and offers no automatic resubmission", async () => {
  vi.mocked(request).mockResolvedValue([
    {
      id: 2,
      app: "hidden",
      kind: "Store refusal",
      shop: "App Store",
      body: "Screenshot mismatch",
      revision: 1,
      draft: "Please confirm the screen size.",
      answered: false,
    },
  ]);
  show(true);
  expect(
    await screen.findByRole("link", { name: "Review listing" }),
  ).toHaveAttribute("href", "?page=listing&app=hidden");
  expect(screen.getByRole("link", { name: "Check versions" })).toHaveAttribute(
    "href",
    "?page=versions&app=hidden",
  );
  expect(request).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button", { name: /submit/i })).toBeNull();
});
it("records a refund deadline in UTC before returning to that app", async () => {
  vi.mocked(request).mockResolvedValue([]);
  show(true);
  fireEvent.click(await screen.findByRole("button", { name: "Add a message" }));
  const change = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  change("Category", "Refund");
  change("App key", "second");
  change("Original message ID", "req-1");
  change("Message without private details", "Duplicate");
  change("Reply by, local time", "2027-02-05T11:30");
  fireEvent.click(screen.getByRole("button", { name: "Add to inbox" }));
  await screen.findByText("second");
  expect(request).toHaveBeenCalledWith(
    "business/people",
    expect.objectContaining({
      kind: "Refund",
      due: new Date("2027-02-05T11:30").toISOString(),
      app: "second",
      key: "req-1",
    }),
  );
});
it("distinguishes a saved draft from a manually answered request", async () => {
  const item = {
    app: "hidden",
    key: "req",
    kind: "Request",
    shop: "Web",
    revision: 4,
    body: "Help",
    draft: "",
    answered: false,
  };
  vi.mocked(request).mockResolvedValue([item]);
  show(true);
  fireEvent.change(await screen.findByRole("textbox"), {
    target: { value: "Try again" },
  });
  fireEvent.click(screen.getByText("Copy reply"));
  await screen.findByText(/copy it manually/);
  fireEvent.click(screen.getByLabelText("Reply options"));
  fireEvent.click(screen.getByText("Save draft"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      { ...item, draft: "Try again" },
      "PUT",
    ),
  );
  await waitFor(() => expect(screen.getByText("Mark answered")).toBeEnabled());
  fireEvent.click(screen.getByText("Mark answered"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      { ...item, draft: "Try again", answered: true },
      "PUT",
    ),
  );
});
it("shows confirmed empty totals only after a successful retry", async () => {
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("Timed out"))
    .mockResolvedValue({ activity: [], offers: [], sales: [] });
  show();
  fireEvent.click(await screen.findByText("Try again"));
  await screen.findByText("No live sales counted");
  fireEvent.click(screen.getByText("Test"));
  expect(screen.getByText("No test sales counted")).toBeVisible();
  expect(screen.getByText("No offers list this app.")).toBeVisible();
  expect(screen.getByText("No downloads recorded this month.")).toBeVisible();
});
it("keeps answered threads read-only after inbox recovery", async () => {
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValue([
      {
        key: "q1",
        app: "hidden",
        answered: true,
        body: "Fixed?",
        draft: "Yes",
        kind: "Request",
      },
    ]);
  show(true);
  fireEvent.click(await screen.findByText("Try again"));
  await screen.findByText("Marked answered");
  expect(screen.queryByRole("textbox")).toBeNull();
});

it("uses only selected live sales on the street and never sums different currencies", async () => {
  const base = {
    app: "one",
    shop: "website",
    currency: "usd",
    gross: 1099,
    orders: 1,
    matched: 1,
    live: true,
  };
  vi.mocked(request).mockResolvedValue({
    sales: [
      base,
      { ...base, live: false },
      { ...base, app: "two", currency: "eur" },
    ],
  });
  const open = vi.fn();
  const view = renderWithProviders(<StreetSales app="one" open={open} />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: "$10.99 gross this month",
    }),
  );
  expect(open).toHaveBeenCalledOnce();
  view.rerender(<StreetSales app="" open={open} />);
  expect(screen.getByText("View this month’s sales")).toBeVisible();
  view.rerender(<StreetSales app="three" open={open} />);
  expect(screen.getByText("No live sales this month")).toBeVisible();
});

it("uses a single fee basis across the whole selection and counts verified zero fees", async () => {
  const row = {
    app: "hidden",
    shop: "website",
    currency: "usd",
    gross: 1099,
    orders: 1,
    matched: 1,
    live: true,
  };
  vi.mocked(request).mockResolvedValue({
    sales: [
      { ...row, fees: 31 },
      { ...row, app: "other", fees: 0 },
      { ...row, app: "missing" },
    ],
  });
  show();
  expect(await screen.findByRole("heading", { name: "$10.68" })).toBeVisible();
  expect(
    screen.getByText("$10.99 gross less $0.31 in processing fees"),
  ).toBeVisible();
  fireEvent.click(screen.getByText("other"));
  expect(
    screen.getByText("$10.99 gross less $0.00 in processing fees"),
  ).toBeVisible();
  fireEvent.click(screen.getByText("All apps"));
  expect(screen.getByRole("heading", { name: "$32.97" })).toBeVisible();
  expect(screen.getByText(/Some processing fees are unknown/)).toBeVisible();
});

it("imports a public review with numeric stars and leaves unrated messages alone", async () => {
  vi.mocked(request).mockResolvedValue([
    {
      app: "hidden",
      key: "a",
      id: 1,
      kind: "Review",
      reviewer: "Dana",
      stars: 2,
      draft: "Thanks",
      body: "Help",
      shop: "Mac",
    },
  ]);
  show(true);
  expect(await screen.findByText("Dana")).toBeVisible();
  expect(screen.getByRole("img", { name: "2 out of 5 stars" })).toBeVisible();
  fireEvent.click(screen.getByText("Add a message"));
  for (const [key, value] of [
    ["Public display name (optional)", "Teo"],
    ["Star rating", "5"],
    ["Original message ID", "mac-1"],
    ["Message without private details", "Fast"],
  ] as const)
    fireEvent.change(screen.getByLabelText(key), { target: { value } });
  fireEvent.click(screen.getByText("Add to inbox"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "business/people",
      expect.objectContaining({ reviewer: "Teo", stars: 5 }),
    ),
  );
});

it("groups a feature by app across replies and shares only a reviewed title", async () => {
  const item = {
    app: "hidden",
    key: "1",
    kind: "Review",
    shop: "Mac",
    draft: "secret",
    reviewer: "Dana",
    body: "private",
    wish: "Share with family",
  };
  vi.mocked(request).mockImplementation(async (path) =>
    path === "business/people/planner"
      ? { url: "https://plan.example/authoring" }
      : [
          { ...item, id: 1 },
          {
            ...item,
            id: 2,
            key: "2",
            answered: true,
            wish: "share   WITH family",
          },
          { ...item, id: 3, app: "other" },
        ],
  );
  show(true);
  expect(await screen.findByText("hidden, 2 messages")).toBeVisible();
  expect(screen.queryByText(/other, 1 message/)).toBeNull();
  expect(request).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("Plan it"));
  const link = await screen.findByText("Open Plan Manager");
  expect(link).toHaveAttribute(
    "href",
    "https://plan.example/authoring#title=hidden%20%C2%B7%20Share%20with%20family",
  );
  fireEvent.change(screen.getByLabelText("Plan title"), {
    target: { value: "Check A & B" },
  });
  expect(link).toHaveAttribute(
    "href",
    "https://plan.example/authoring#title=Check%20A%20%26%20B",
  );
  fireEvent.change(screen.getByLabelText("Plan title"), {
    target: { value: "<bad>" },
  });
  expect(screen.queryByText("Open Plan Manager")).toBeNull();
  expect(request).toHaveBeenCalledTimes(2);
});

it("separates a live checkout cohort from sales, other apps and test mode", async () => {
  vi.mocked(request).mockResolvedValue({
    month: new Date().toISOString().slice(0, 7),
    sales: [],
    unassigned: 0,
    checkouts: [
      { app: "hidden", shop: "website", started: 4, paid: 0 },
      { app: "other", shop: "website", started: 99, paid: 50 },
    ],
  });
  show();
  expect(await screen.findByText("0 of 4")).toBeVisible();
  expect(screen.queryByText("50 of 99")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Test" }));
  expect(screen.queryByText("0 of 4")).toBeNull();
});
