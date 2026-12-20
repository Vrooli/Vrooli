import { nextSevenDates } from "../lib/dates";
import { screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { useShellSummary } from "./useShellSummary";

const workspace = vi.hoisted(() => vi.fn());
const shopping = vi.hoisted(() => vi.fn());
const fasting = vi.hoisted(() => vi.fn());
vi.mock("../api/workspace", () => ({ ensureWorkspace: workspace }));
vi.mock("../api/planning", () => ({ getShoppingPreview: shopping }));
vi.mock("../api/fasting", () => ({ listFastOccurrences: fasting }));

function Summary({ enabled = true }: { enabled?: boolean }) {
  const summary = useShellSummary(enabled);
  return <><output>{summary.groceryCount}</output>{summary.fasting}</>;
}

beforeEach(async () => {
  await setLocale("en");
  vi.clearAllMocks();
  workspace.mockResolvedValue({ id: "personal" });
  shopping.mockResolvedValue({ lines: [
    { missing: "1 kg" }, { missing: "0 g" }, { missing: "unknown" },
    { missing: "2", checked: true }, { missing: "1", haveThis: true },
    { missing: "1", checked: true, pickup: {}, remainingToPickUp: "0.5" },
  ] });
});

it("does not read workspace data when disabled", () => {
  renderWithProviders(<Summary enabled={false} />);
  expect(workspace).not.toHaveBeenCalled();
});

function occurrence(start: number, end: number) {
  const at = (hours: number) => new Date(Date.now() + hours * 3600000).toISOString();
  return { startAt: at(start), endAt: at(end) };
}

it("counts outstanding purchases and links a live fast to Nutrition", async () => {
  fasting.mockResolvedValue({ occurrences: [occurrence(-8, 8)] });
  renderWithProviders(<Summary />);
  expect(await screen.findByText("3")).toBeVisible();
  expect(await screen.findByRole("link", { name: /Fasting/ })).toHaveAttribute("href", "/nutrition#nutrition-fasting");
  expect(shopping).toHaveBeenCalledTimes(1);
  const dates = nextSevenDates();
  expect(shopping).toHaveBeenCalledWith({ workspaceId: "personal", expectedRevision: -1n, fromDate: dates[0], toDate: dates[6] });
});

it("uses the gap between actual fasts for the eating window", async () => {
  fasting.mockResolvedValue({ occurrences: [occurrence(4, 20), occurrence(-20, -4)] });
  renderWithProviders(<Summary />);
  expect(await screen.findByRole("link", { name: /Eating window/ })).toBeVisible();
});
