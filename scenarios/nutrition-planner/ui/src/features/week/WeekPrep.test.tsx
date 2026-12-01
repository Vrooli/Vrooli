import { screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { PlanDraft } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { requireValue } from "../../test-utils/assertions";
import { WeekPrep } from "./WeekPrep";

const copy = strings.weekPrep;
const date = "2026-10-22";
const source = { date, slotName: "dinner" };
const laterUses = [
  { date: "2026-10-23", slotName: "lunch" },
  { date: "2026-10-24", slotName: "dinner" },
];
const draft: PlanDraft = {
  currentRevision: 1n, runId: "test", seed: 1, unresolved: [], inputReferences: [],
  occurrences: [{ ...source, recipeId: "rice", recipeName: "Rice", locked: false, reason: "Saved" }],
  prep: {
    activeMinutes: 4, elapsedMinutes: 8, separateActiveMinutes: 6, savingsMinutes: 2, unknownMeals: 0,
    days: [{
      date, activeMinutes: 4, elapsedMinutes: 8, separateActiveMinutes: 6,
      meals: [{ slotName: "dinner", recipeId: "rice", recipeName: "Rice", revision: 1, batchYield: "3", laterUses }],
      tasks: [
        { slotName: "dinner", label: "Cook the rice · run 2", startMinute: 0, activeMinutes: 1, passiveMinutes: 4 },
        { slotName: "dinner", label: "Portion and label leftovers", startMinute: 5, activeMinutes: 1, passiveMinutes: 0 },
        { slotName: "dinner", label: "Clean up", startMinute: 6, activeMinutes: 2, passiveMinutes: 0 },
      ],
    }],
  },
};

it("keeps both prep links actionable within Arabic copy and translates generated task labels", async () => {
  await setLocale("ar");
  renderWithProviders(<WeekPrep draft={draft} dates={[date]} returnPath="/week?start=2026-10-19" pending={false}
    saved={false} workspaceId="test" onReuse={vi.fn()} />);

  const prep = screen.getByRole("region", { name: i18n.t(copy.plan) });
  const links = within(prep).getAllByRole("link").filter((link) => link.getAttribute("href")?.startsWith("/week?"));
  const linkedDates = links.map((link) => new URL(link.getAttribute("href") ?? "", "http://localhost").searchParams.get("date"));
  expect(linkedDates).toEqual(laterUses.map((use) => use.date));
  expect(links[0]).toHaveTextContent(i18n.t(strings.week.lunch));
  expect(links[1]).toHaveTextContent(i18n.t(strings.week.dinner));
  expect(within(prep).getByText(i18n.t(copy.packLeftovers))).toBeInTheDocument();
  const format = new Intl.NumberFormat("ar");
  expect(within(prep).getByText(i18n.t(copy.taskRun, { task: "Cook the rice", run: format.format(2) }))).toBeInTheDocument();
  expect(within(prep).getAllByText(i18n.t(copy.minuteUnit), { selector: "dd span" })).toHaveLength(3);
  expect(within(prep).getByText(i18n.t(copy.taskSummary, { count: 3, tasks: format.format(3), active: format.format(4) }))).toBeInTheDocument();
});

it("keeps untimed and intentionally open slots in chronological order without treating them as measured", async () => {
  await setLocale("en");
  const assigned = { ...source, slotName: "lunch", recipeId: "untimed", recipeName: "Untimed lunch", locked: false, reason: "" };
  const open = { ...source, slotName: "breakfast", mode: "open", recipeId: "", recipeName: "", locked: false, reason: "" };
  const planned = { ...draft, occurrences: [...draft.occurrences, assigned, open] };
  const weekPath = "/week?workspace=test-scope&view=time-cost&range=all";
  renderWithProviders(<WeekPrep draft={planned} dates={[date]} returnPath="/week" pending={false}
    saved={false} workspaceId="test-scope" onReuse={vi.fn()} />, { initialEntries: [weekPath] });

  const ledger = screen.getByRole("list", { name: i18n.t(copy.dailyCoverage) });
  const rows = within(ledger).getAllByRole("article");
  expect(rows[0]).toHaveTextContent(i18n.t(strings.week.openSlotHeading));
  expect(rows[1]).toHaveTextContent(assigned.recipeName);
  expect(rows[1]).toHaveTextContent(i18n.t(copy.missingTiming));
  expect(rows[2]).toHaveTextContent(draft.occurrences[0]?.recipeName ?? "");
  expect(screen.getByText(i18n.t(copy.partialEstimate, { known: "1", total: "2", separate: "6", active: "4" }))).toBeInTheDocument();
  const workloadLink = screen.getByRole("link", { name: new RegExp(i18n.t(copy.compactWorkload, { minutes: "4" })) });
  const workloadUrl = new URL(workloadLink.getAttribute("href") ?? "", "https://nooch.test/");
  expect(workloadUrl.pathname + workloadUrl.search).toBe(weekPath);
  const workload = document.getElementById(workloadUrl.hash.slice(1));
  expect(workload).toHaveAttribute("tabindex", "-1");
  const groceries = screen.getByRole("link", { name: i18n.t(copy.groceryQuantities) });
  expect(new URL(groceries.getAttribute("href") ?? "", "http://localhost").searchParams.get("workspace")).toBe("test-scope");
  const costSummary = screen.getByRole("region", { name: i18n.t(copy.checkoutAndPortionCost) });
  expect(costSummary.tagName).toBe("SECTION");
  expect(within(costSummary).getByRole("link", { name: i18n.t(copy.groceryQuantities) })).toBe(groceries);
});

it.each([
  { locale: "en", elapsed: 60, formatted: "1 h" },
  { locale: "en", elapsed: 1344, formatted: "22 h 24 min" },
  { locale: "ja", elapsed: 1344, formatted: "22時間24分" },
] as const)("formats $elapsed elapsed minutes in $locale while preserving the hands-on comparison", async ({ locale, elapsed, formatted }) => {
  await setLocale(locale);
  const prep = requireValue(draft.prep, "draft prep workload");
  const withElapsed = {
    ...draft, prep: { ...prep, elapsedMinutes: elapsed, days: prep.days.map((day) => ({ ...day, elapsedMinutes: elapsed })) },
  };
  renderWithProviders(<WeekPrep draft={withElapsed} dates={[date]} returnPath="/week" pending={false}
    saved={false} workspaceId="test" onReuse={vi.fn()} />);

  expect(screen.getByText(i18n.t(copy.elapsed)).nextElementSibling).toHaveTextContent(formatted);
  expect(screen.getByText(i18n.t(copy.fullEstimate, { separate: "6", active: "4" }))).toBeInTheDocument();
});
