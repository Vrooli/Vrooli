import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { request } from "./shops";
import { Building, BuildActivity } from "./Building";
import type { Build } from "./builds";

vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const run: Build = {
  id: "private-job",
  scenario: "web-console",
  version: "1.2.3",
  commit: "abc",
  devices: { linux: ["local"] },
  gaps: ["linux"],
  platforms: ["linux"],
  started_at: "2026-12-18T08:00:00Z",
  tracks: [
    {
      id: "linux",
      name: "Linux",
      owner: "Scenario to Desktop",
      state: "completed",
      steps: [{ id: "build", state: "completed" }],
      artifacts: [
        {
          path: "web-console/builder-123/Aquila.AppImage",
          sha256: "a".repeat(64),
          bytes: 12345,
        },
      ],
    },
    {
      id: "test-genie",
      name: "Test Genie",
      owner: "Test Genie",
      state: "running",
      message: "Testing sign-in",
      steps: [
        { id: "unit", state: "skipped" },
        { id: "integration", state: "running" },
      ],
    },
  ],
};
function show() {
  const review = vi.fn();
  renderWithProviders(
    <Building id={run.id} review={review} home={vi.fn()} back={vi.fn()} />,
  );
  return review;
}
it("keeps live tracks selectable while animation is paused and requests cancellation once", async () => {
  vi.mocked(request).mockResolvedValue(run);
  show();
  fireEvent.click(await screen.findByText("Pause animation"));
  fireEvent.click(screen.getByRole("button", { name: /Test Genie/ }));
  expect(screen.getByText("Test Genie · Comprehensive suite")).toBeVisible();
  expect(screen.getByText("Integration")).toHaveAttribute(
    "aria-current",
    "step",
  );
  expect(screen.getByText("Unit")).not.toHaveClass("passed");
  expect(screen.getByText("Resume animation")).toBeVisible();
  expect(screen.queryByText("Review release")).toBeNull();
  fireEvent.click(screen.getByText("Cancel build"));
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith("builds/private-job/cancel", {}),
  );
});
it("shows the recorded job file, target and unconfirmed check before review", async () => {
  vi.mocked(request).mockResolvedValue({
    ...run,
    finished_at: "2026-12-18T08:00:45Z",
    tracks: run.tracks.map((t) =>
      t.id === "test-genie" ? { ...t, state: "unknown" } : t,
    ),
  });
  const review = show();
  fireEvent.click(await screen.findByText("Inspect files"));
  expect(
    screen.getByText("web-console/builder-123/Aquila.AppImage"),
  ).toBeVisible();
  expect(
    screen.getByRole("link", { name: "Download" }).getAttribute("href"),
  ).toContain("/api/v1/builds/private-job/files/linux");
  expect(screen.getByText(/Device checks pending/)).toBeVisible();
  expect(screen.getByText("Result unconfirmed")).toBeVisible();
  fireEvent.click(screen.getByText("Review release"));
  expect(review).toHaveBeenCalledWith(run.id);
});
it("opens a running job from the Street without starting it again", async () => {
  const open = vi.fn();
  vi.mocked(request).mockResolvedValue([run]);
  renderWithProviders(<BuildActivity open={open} />);
  fireEvent.click(await screen.findByRole("button", { name: /Web Console/ }));
  expect(open).toHaveBeenCalledWith(run.id);
  expect(request).toHaveBeenCalledWith("builds");
});

it("keeps long suites on one track and lets operators inspect finished files while tests continue", async () => {
  const steps = Array.from({ length: 23 }, (_, index) => ({
    id: "check-" + String(index),
    state: index === 0 ? "failed" : index === 22 ? "running" : "completed",
  }));
  steps[1] = { id: "quality", state: "unavailable" };
  vi.mocked(request).mockResolvedValue({
    ...run,
    tracks: run.tracks.map((row) =>
      row.id === "test-genie" ? { ...row, steps, phase_total: 28 } : row,
    ),
  });
  show();
  fireEvent.click(await screen.findByRole("button", { name: /Test Genie/ }));
  expect(screen.getByText(/22 of 28 finished/)).toHaveTextContent("1 failed");
  fireEvent.click(screen.getByText("View test phases"));
  expect(screen.getByText("Unavailable")).toBeVisible();
  expect(screen.getByText("Check 22").parentElement).toHaveTextContent(
    "Running",
  );
  fireEvent.click(screen.getByText("Inspect files"));
  expect(screen.getByRole("link", { name: "Download" })).toBeVisible();
  expect(
    screen.getByText(/Record device results when the build finishes/),
  ).toBeVisible();
  expect(screen.queryByText("Review release")).toBeNull();
});
