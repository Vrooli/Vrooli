import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { RunQueue } from "./collection-queue.contract";

it("finds and opens the right run when two projects have the same scenario", () => {
  const run = { id: "b", scenario: "Console", reason: "Reader lost focus", project: "Desktop", outcome: "Failed" };
  const runs = [{ ...run, id: "a", project: "Mobile" }, run];
  const open = vi.fn();
  const view = renderWithProviders(<RunQueue runs={runs} query="desk" open={open} />);
  expect(screen.queryByText("Mobile")).toBeNull();
  for (const label of [run.scenario, run.project, run.reason, run.outcome]) {
    expect(screen.getByText(label)).toBeVisible();
  }
  fireEvent.click(screen.getByText(run.scenario));
  expect(open).toHaveBeenCalledWith(run);
  view.rerender(<RunQueue runs={runs} query="unknown" open={open} />);
  expect(screen.getByText("No matching runs")).toBeVisible();
});
