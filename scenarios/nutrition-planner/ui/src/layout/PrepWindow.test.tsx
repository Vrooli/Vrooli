import { I18nextProvider } from "react-i18next";
import { i18n, setLocale } from "../i18n";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { PrepWindow } from "./PrepWindow";

vi.mock("../api/workspace", () => ({ ensureWorkspace: () => Promise.resolve({ id: "local" }) }));
vi.mock("../api/planning", () => ({ getPlan: () => Promise.resolve({
  hasPlan: true, draft: { prep: { days: [{
    date: "2026-12-20",
    meals: [
      { recipeName: "Soup", recipeId: "soup", revision: 2, slotName: "dinner" },
      { recipeName: "Reserved", recipeId: "soup", revision: 2, slotName: "lunch", leftoverFrom: { date: "2026-12-19", slotName: "dinner" } },
    ],
    tasks: [
      { slotName: "lunch", startMinute: 0, activeMinutes: 10, passiveMinutes: 0 },
      { slotName: "dinner", startMinute: 10, activeMinutes: 5, passiveMinutes: 30 },
      { slotName: "dinner", startMinute: 20, activeMinutes: 5, passiveMinutes: 0 },
    ],
  }] } },
}) }));

it("fits the whole recipe, counts overlapping steps once and links to its saved revision", async () => {
  await setLocale("en");
  render(<I18nextProvider i18n={i18n}><MemoryRouter initialEntries={["/today"]}><PrepWindow initialMinutes={60} /></MemoryRouter></I18nextProvider>);
  const soup = await screen.findByRole("checkbox", { name: "Soup" });
  expect(screen.getByRole("slider")).toHaveValue("60");
  expect(soup).toBeChecked();
  expect(screen.getByRole("status")).toHaveTextContent(/35.*10/);
  expect(screen.queryByRole("checkbox", { name: "Reserved" })).toBeNull();
  expect(screen.getByRole("link", { name: "Soup" })).toHaveAttribute("href",
    "/recipes/soup/revisions/2?return=%2Ftoday&sourceDate=2026-12-20&sourceSlot=dinner");
  fireEvent.click(screen.getByRole("button", { name: "20 min" }));
  expect(soup).not.toBeChecked();
  fireEvent.change(screen.getByRole("slider"), { target: { value: "35" } });
  expect(soup).toBeChecked();
  fireEvent.click(soup);
  expect(soup).not.toBeChecked();
});
