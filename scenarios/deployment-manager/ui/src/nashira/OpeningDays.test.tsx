import { cleanup, screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, it, expect, vi } from "vitest";
import { OpeningDays, PlayProgress } from "./OpeningDays";
import { request, type Shop, type PlayTest } from "./shops";

vi.mock("./shops", async (original) => ({
  ...(await original<typeof import("./shops")>()),
  request: vi.fn(),
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
const since = new Date(Date.now() - 8 * 86400000).toISOString().slice(0, 10);
function show(changes: Partial<PlayTest> = {}) {
  vi.mocked(request).mockResolvedValue({ revision: 8 });
  renderWithProviders(
    <PlayProgress
      app="notes"
      test={{
        today: new Date().toISOString().slice(0, 10),
        minimum: 12,
        duration: 14,
        day: 9,
        required: true,
        pending: true,
        people: 12,
        since,
        checked: since,
        access: false,
        reason: "Check participation",
        ...changes,
      }}
    />,
  );
}
it("shows the current day and saves attendance separately from production access", async () => {
  show();
  expect(
    screen
      .getByRole("img", { name: "Test day 9 of 14" })
      .querySelectorAll(".on"),
  ).toHaveLength(9);
  expect(screen.queryByRole("checkbox")).toBeNull();
  const button = screen.getByRole("button", { name: "Save test report" });
  await waitFor(() => expect(button).toBeEnabled());
  fireEvent.click(button);
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      "office",
      {
        kind: "play",
        id: "notes",
        revision: 8,
        test: { people: 12, since, access: false },
      },
      "PUT",
    ),
  );
});
it("explains the company exception without collecting tester data", () => {
  show({
    day: 0,
    required: false,
    pending: false,
    reason: "Company account. The personal account test is skipped.",
  });
  expect(screen.getByText(/Company account/)).toBeInTheDocument();
  expect(screen.queryByRole("spinbutton")).toBeNull();
});
it("withdraws confirmation if too few people remain", () => {
  show({ day: 14, since: "2024-01-01", access: true });
  expect(screen.getByRole("checkbox")).toBeChecked();
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "11" } });
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(screen.getByText(/resets the clock/)).toBeInTheDocument();
});
it("resets production confirmation when participation dates change", () => {
  show({ since: "2025-01-01" });
  const check = screen.getByRole("checkbox");
  fireEvent.click(check);
  expect(check).toBeChecked();
  fireEvent.change(screen.getByLabelText("Same testers since"), {
    target: { value: since },
  });
  expect(screen.queryByRole("checkbox")).toBeNull();
});
it("compares estimates on a shared time scale and excludes already open shops", () => {
  const visit = vi.fn();
  const plans = [
    {
      id: "ios",
      name: "App Store",
      state: "working",
      opening: {
        date: "2027-01-02",
        days: 10,
        steps: [
          { name: "Prepare", kind: "a", days: 1 },
          { name: "Review", kind: "w", days: 9 },
        ],
      },
    },
    {
      id: "website",
      name: "Site",
      state: "ready",
      opening: {
        date: "2026-12-24",
        days: 1,
        steps: [{ name: "Install", kind: "y", days: 1 }],
      },
    },
  ] as Shop[];
  renderWithProviders(
    <OpeningDays
      shops={[...plans, { ...(plans[0] as Shop), state: "open", id: "other" }]}
      visit={visit}
    />,
  );
  expect(screen.getAllByRole("button")).toHaveLength(2);
  expect(screen.getByText(/App Store takes the longest/)).toHaveTextContent(
    "Review accounts for 9 days",
  );
  expect(screen.getByTitle("Review · 9 days")).toHaveStyle({
    left: "10%",
    width: "90%",
  });
  expect(screen.getByText("Today")).toBeVisible();
  fireEvent.click(screen.getByText("Jan 2"));
  expect(visit).toHaveBeenCalledWith("ios");
});

it("uses the office date and reset boundary even if the browser clock differs", () => {
  show({
    today: "2026-12-26",
    earliest: "2026-12-13",
    since: "2026-12-13",
    day: 14,
    ends: "2026-12-27",
  });
  const field = screen.getByLabelText("Same testers since");
  expect(field).toHaveAttribute("min", "2026-12-13");
  expect(field).toHaveAttribute("max", "2026-12-26");
  expect(screen.getByText(/final day is still underway/)).toBeVisible();
  expect(screen.queryByRole("checkbox")).toBeNull();
  fireEvent.change(field, { target: { value: "2026-12-01" } });
  expect(field).toBeInvalid();
  expect(screen.queryByRole("checkbox")).toBeNull();
});

it("clears the old start when a smaller cohort is saved", async () => {
  show();
  const count = screen.getByRole("spinbutton");
  const save = screen.getByRole("button", { name: "Save test report" });
  await waitFor(() => expect(save).toBeEnabled());
  fireEvent.change(count, { target: { value: "11" } });
  fireEvent.click(save);
  expect(await screen.findByText("Report saved")).toBeVisible();
  expect(request).toHaveBeenCalledWith(
    "office",
    expect.objectContaining({
      test: { people: 11, since: "", access: false },
    }),
    "PUT",
  );
  fireEvent.change(count, { target: { value: "12" } });
  expect(screen.getByLabelText("Same testers since")).toHaveValue("");
  expect(screen.queryByText("Report saved")).toBeNull();
});
