import { render, screen } from "@testing-library/react";
import axe from "axe-core";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { selectors } from "../consts/selectors";
import { AppErrorBoundary } from "./AppErrorBoundary";

function Broken(): never {
  throw new RangeError("Incorrect locale information provided");
}

beforeEach(() => {
  // React reports what a boundary catches. Here that is the point.
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  localStorage.setItem("vrooli.theme", "dark");
  delete document.documentElement.dataset.resolvedTheme;
});
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  window.history.replaceState(null, "", "/");
});

describe("when a part of the app fails to draw", () => {
  it("draws the app itself while nothing does", () => {
    render(<AppErrorBoundary><p data-testid="fine" /></AppErrorBoundary>);
    expect(screen.getByTestId("fine")).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.errorBoundary.root)).not.toBeInTheDocument();
  });

  it("says what went wrong and offers to load it again, in the chosen theme, without any of the app's own surroundings", () => {
    render(<AppErrorBoundary><Broken /></AppErrorBoundary>);
    expect(screen.getByRole("heading", { level: 1 })).toBeInTheDocument();
    expect(screen.getByTestId(selectors.errorBoundary.retryButton)).toBeEnabled();
    expect(screen.getByTestId(selectors.errorBoundary.root)).toHaveTextContent("RangeError: Incorrect locale information provided");
    expect(document.documentElement.dataset.resolvedTheme).toBe("dark");
  });

  it("offers the first page only from another one", () => {
    const { unmount } = render(<AppErrorBoundary><Broken /></AppErrorBoundary>);
    const atHome = screen.getAllByRole("link").length;
    unmount();
    window.history.replaceState(null, "", "/costs");
    render(<AppErrorBoundary><Broken /></AppErrorBoundary>);
    expect(screen.getAllByRole("link")).toHaveLength(atHome + 1);
    expect(screen.getAllByRole("link").at(-1)).toHaveAttribute("href", "/");
  });

  it("has no accessibility faults", async () => {
    render(<AppErrorBoundary><Broken /></AppErrorBoundary>);
    const { violations } = await axe.run(document.body, { rules: { "color-contrast": { enabled: false } } });
    expect(violations.map((one) => one.id)).toEqual([]);
  });
});
