import { screen } from "@testing-library/react";
import { renderWithProviders as renderWithCanonicalProviders } from "../../test-utils/renderWithProviders";
import { describe, it, expect } from "vitest";
import { RollupProgressBar, rollupTotal, type GoalRollup } from "./rollup-progress-bar";


function makeRollup(overrides: Partial<GoalRollup> = {}): GoalRollup {
  const base = { completed: 0, inProgress: 0, failed: 0, pending: 0, total: 0, archived: 0, ...overrides };
  // Auto-compute total if not explicitly set
  if (!overrides.total) {
    base.total = base.completed + base.inProgress + base.failed + base.pending;
  }
  return base as GoalRollup;
}

describe("rollupTotal", () => {
  it("sums active progress fields", () => {
    expect(rollupTotal(makeRollup({ completed: 2, inProgress: 3, failed: 1, pending: 4 }))).toBe(10);
  });

  it("returns 0 for empty rollup", () => {
    expect(rollupTotal(makeRollup())).toBe(0);
  });

  it("excludes archived-only count from the total", () => {
    expect(rollupTotal(makeRollup({ completed: 2, pending: 1, archived: 5 }))).toBe(3);
  });
});

describe("RollupProgressBar", () => {
  it("renders nothing when total is 0", () => {
    const { container } = renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup()} />);
    expect(container.querySelector('[data-testid="rollup-progress-bar"]')).toBeNull();
  });

  it("renders segmented bar with correct segments", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 5, pending: 5 })} />);
    const bar = screen.getByTestId("rollup-progress-bar");
    expect(bar).toBeDefined();
    // Two segments: completed and pending
    const segments = Array.from(bar.querySelectorAll("svg title"), (title) => title.textContent);
    expect(segments).toEqual(["5 completed", "5 pending"]);
  });

  it("hides failed segment when count is 0", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 3, pending: 2 })} />);
    const bar = screen.getByTestId("rollup-progress-bar");
    const titles = Array.from(bar.querySelectorAll("svg title"), (title) => title.textContent);
    expect(titles).not.toContain(expect.stringContaining("failed"));
  });

  it("shows numeric labels when showLabels is true", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 2, inProgress: 1, pending: 3 })} showLabels />);
    expect(screen.getByText("2 completed", { selector: "span" })).toBeDefined();
    expect(screen.getByText("1 in progress", { selector: "span" })).toBeDefined();
    expect(screen.getByText("3 pending", { selector: "span" })).toBeDefined();
    expect(screen.getByText("6 total", { selector: "span" })).toBeDefined();
  });

  it("hides failed label when showLabels is true but failed count is 0", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 1, pending: 1 })} showLabels />);
    expect(screen.queryByText(/failed/)).toBeNull();
  });

  it("shows failed label when count > 0", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ failed: 2, pending: 1 })} showLabels />);
    expect(screen.getByText("2 failed", { selector: "span" })).toBeDefined();
  });

  it("does not show labels by default", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 1, pending: 1 })} />);
    expect(screen.queryByText("1 completed")).toBeNull();
  });

  it("applies custom barHeight class", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 1 })} barHeight="h-1" />);
    const bar = screen.getByTestId("rollup-progress-bar");
    const inner = bar.querySelector(".h-1");
    expect(inner).not.toBeNull();
  });

  it("renders archived completed work through the completed segment when supplied by the backend", () => {
    renderWithCanonicalProviders(<RollupProgressBar rollup={makeRollup({ completed: 3, archived: 4 })} showLabels />);
    expect(screen.getByText("3 completed", { selector: "span" })).toBeDefined();
    expect(screen.getByText("3 total", { selector: "span" })).toBeDefined();
    expect(screen.queryByText(/archived/i)).toBeNull();
  });
});
