import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { renderWithProviders } from "../../test-utils";
import { SearchPage } from "./SearchPage";
import { resultPath, searchTitles } from "./search";

vi.mock("./search", async (importOriginal) => ({
  ...await importOriginal<typeof import("./search")>(),
  searchTitles: vi.fn(),
}));

const copy = en.plannerSearch;

beforeEach(async () => {
  await setLocale("en");
  vi.mocked(searchTitles).mockReset();
});
afterEach(cleanup);

describe("workspace title search", () => {
  it("stays idle until the user types and shows native links with source freshness", async () => {
    vi.mocked(searchTitles).mockResolvedValue({
      items: [
        { id: "work/4", kind: "work", title: "Budget draft", source: "planner", source_label: "Cadence" },
        { id: "milestone/1", parent_id: "goal+4", kind: "milestone", title: "Budget proof", source: "planner" },
        { id: "source:1", kind: "source", title: "Budget review", source: "agent-work", stale: true },
      ],
      has_more: true,
    });
    renderWithProviders(<SearchPage />);
    const field = screen.getByRole("searchbox", { name: copy.field });
    expect(searchTitles).not.toHaveBeenCalled();
    fireEvent.change(field, { target: { value: "  Budget   draft " } });
    const results = await screen.findByRole("list", { name: copy.resultList });
    expect(searchTitles).toHaveBeenCalledWith("Budget draft", expect.any(AbortSignal));
    expect(within(results).getByRole("link", { name: /Budget draft.*Cadence/ })).toHaveAttribute("href", "/plan/work?id=work%2F4");
    expect(within(results).getByRole("link", { name: /Budget proof/ })).toHaveAttribute("href", "/goals?goal=goal%2B4&milestone=milestone%2F1");
    expect(within(results).getByRole("link", { name: /Budget review.*Source update needed/ })).toHaveAttribute("href", "/plan/source-intents?source=agent-work&intent=source%3A1");
    expect(screen.getByText(/Refine your search/)).toBeInTheDocument();

    fireEvent.change(field, { target: { value: "" } });
    expect(screen.queryByRole("list", { name: copy.resultList })).not.toBeInTheDocument();
  });

  it("removes earlier results while a new query loads and recovers a read failure", async () => {
    vi.mocked(searchTitles).mockResolvedValueOnce({
      items: [{ id: "one", title: "First query result", source: "planner", kind: "goal" }], has_more: false,
    }).mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({ items: [], has_more: false });
    const user = userEvent.setup();
    renderWithProviders(<SearchPage />);
    const field = screen.getByRole("searchbox", { name: copy.field });
    fireEvent.change(field, { target: { value: "first" } });
    await screen.findByRole("link", { name: /First query result/ });
    fireEvent.change(field, { target: { value: "next" } });
    expect(screen.queryByRole("link", { name: /First query result/ })).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.unavailable);
    await user.click(screen.getByRole("button", { name: copy.retry }));
    expect(await screen.findByText(copy.empty)).toBeInTheDocument();
  });

  it("only builds internal paths from opaque record IDs", () => {
    expect(resultPath({ kind: "work", id: "..", title: "Fixture", source: "planner" })).toBe("/plan/work?id=..");
    expect(resultPath({ kind: "event", id: "/not-a-route", title: "Fixture", date: "2031-05-20", source: "nooch" }))
      .toBe("/plan?view=month&date=2031-05-20&event=%2Fnot-a-route");
    expect(resultPath({ kind: "commitment", id: "promise&test", title: "Fixture", source: "planner" }))
      .toBe("/plan?view=commitments&commitment=promise%26test");
  });
});
