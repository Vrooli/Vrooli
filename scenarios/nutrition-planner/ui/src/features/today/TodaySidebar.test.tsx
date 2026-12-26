import { localDateString } from "../../lib/dates";
import { expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { EatingStrip, TodayShoppingCard } from "./TodaySidebar";
import { useShellSummary } from "../../layout/useShellSummary";

const preview = vi.hoisted(() => vi.fn());
vi.mock("../../api/planning", () => ({ getShoppingPreview: preview }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: () => Promise.resolve({ id: "w" }) }));
vi.mock("../../api/fasting", () => ({ listFastOccurrences: () => Promise.resolve({ occurrences: [] }) }));
vi.mock("../../api/inventory", () => ({ listInventoryEvents: () => Promise.resolve([]) }));

it("splits overnight eating windows and shows only timed meals", () => {
  const { container } = renderWithProviders(<EatingStrip opens={1200} closes={240} now={60} format={String}
    meals={[{ name: "Oats", eaten: true, minute: 30 }, { name: "Soup", eaten: false }]} />);
  expect(container.querySelectorAll(".f-eat")).toHaveLength(2);
  expect(container.querySelectorAll(".f-meal")).toHaveLength(1);
  expect(screen.getByTitle(/^Oats · 30$/)).toHaveClass("on");
});

it("shares the shell preview and distinguishes purchases from pantry checks", async () => {
  await setLocale("en");
  preview.mockResolvedValue({ lines: [
    { label: "Rice", missing: "100 g", checkoutTotal: "2.50 USD" },
    { label: "Oats", missing: "unknown" }, { label: "Beans", missing: "0 g" },
    { label: "Bought", missing: "1 g", checked: true }, { label: "Owned", missing: "2 g", haveThis: true },
  ] });
  function Home() {
    const shell = useShellSummary(true);
    return <><output>{shell.groceryCount}</output><TodayShoppingCard workspaceId="w" day={localDateString()} /></>;
  }
  renderWithProviders(<Home />);
  expect(await screen.findByText(i18n.t(strings.today.board.buyOne))).toBeVisible();
  expect(await screen.findByText("2")).toBeVisible();
  expect(screen.getByText(/^Rice$/)).toBeVisible();
  expect(screen.getByText(/about .*2.50/)).toBeVisible();
  expect(screen.getByRole("link", { name: /1 to check/ })).toHaveAttribute("href", "/groceries#checkPantry");
  expect(preview).toHaveBeenCalledTimes(1);
});
