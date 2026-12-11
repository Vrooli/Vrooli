import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { create } from "@bufbuild/protobuf";
import { screen, fireEvent } from "@testing-library/react";
import { ReleaseDeskSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { describe, expect, it, vi } from "vitest";
import { runSteps } from "./model";
import { ReleaseRunPanel } from "./ReleaseRunPanel";

describe("release run status", () => {
  it("resumes cancelled work and advances past an empty completed run", () => {
    const desk = create(ReleaseDeskSchema, { areas: [{ key: "a" }], run: { areas: { total: 1, state: "cancelled", cancelled: 1 } } });
    expect(runSteps(desk).next).toBe("summaries");
    const [area] = desk.areas;
    const progress = desk.run?.areas;
    if (!area || !progress) throw new Error("Expected an area summary run");
    area.summaryState = "manual";
    progress.state = "succeeded";
    progress.total = 0;
    expect(runSteps(desk).next).toBe("themes");
    area.excluded = true;
    expect(runSteps(desk).next).toBe("no-areas");
  });

  it("uses a manual section even with all areas excluded, and detects a newly included unsummarized area", () => {
    const area = { key: "packages/example", excluded: true };
    expect(runSteps(create(ReleaseDeskSchema, { areas: [area], themes: { themes: [{ name: "Overview" }] } })).next).toBe("draft");
    expect(runSteps(create(ReleaseDeskSchema, { areas: [{ ...area, excluded: false, summaryState: "none" }], run: { areas: { state: "succeeded" } } })).next).toBe("summaries");
  });

  it("opens manual section creation from an empty comparison", () => {
    const desk = create(ReleaseDeskSchema);
    const onTab = vi.fn();
    const controller = { desk, ref: { repositoryId: "r", deskId: "d" }, run: vi.fn(), busy: null, loading: false, loadError: null, actionError: null, clearError: vi.fn(), reload: vi.fn() };
    renderWithProviders(<ReleaseRunPanel controller={controller} tab="draft" onTab={onTab} />);
    fireEvent.click(screen.getByRole("button", { name: "Open Themes" }));
    expect(onTab).toHaveBeenCalledWith("themes");
    expect(controller.run).not.toHaveBeenCalled();
  });

  it.each([true, false])("shows terminal counts, queue and cancel control (bar=%s)", (bar) => {
    const desk = create(ReleaseDeskSchema, { run: { areas: { state: "running", total: 6, succeeded: 2, cached: 2, failed: 1, queued: 2, running: 1 } } });
    const run = vi.fn();
    const controller = { desk, ref: { repositoryId: "r", deskId: "d" }, run, busy: null, loading: false, loadError: null, actionError: null, clearError: vi.fn(), reload: vi.fn() };
    renderWithProviders(<ReleaseRunPanel controller={controller} tab="area" onTab={vi.fn()} bar={bar} />);
    if (bar) fireEvent.click(screen.getByText(/Summary progress/));
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "3");
    expect(screen.getByText(/2 queued · 1 running/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel summaries" }));
    expect(run).toHaveBeenCalledWith("cancel", expect.any(Function));
  });
});
