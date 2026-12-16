import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../test-utils";
import { ControlPanel } from "./ControlPanel";

describe("ControlPanel released Select controls", () => {
  it("keeps graph and advanced filter choices labeled and reports native selections", () => {
    const onGraphTypeChange = vi.fn();
    const onLayoutChange = vi.fn();
    const onDriftFilterChange = vi.fn();
    renderWithProviders(
      <ControlPanel
        graphType="combined"
        layout="force"
        filter=""
        driftFilter="all"
        onGraphTypeChange={onGraphTypeChange}
        onLayoutChange={onLayoutChange}
        onFilterChange={vi.fn()}
        onDriftFilterChange={onDriftFilterChange}
        onRefresh={vi.fn()}
        onAnalyzeAll={vi.fn()}
        onExport={vi.fn()}
        loading={false}
      />,
    );

    const graph = screen.getByRole("combobox", { name: "Select graph focus" });
    expect(graph).toHaveValue("combined");
    fireEvent.change(graph, { target: { value: "scenario" } });
    expect(onGraphTypeChange).toHaveBeenCalledWith("scenario");

    fireEvent.click(screen.getByRole("button", { name: /Show advanced filters/ }));
    const layout = screen.getByRole("combobox", { name: "Select layout strategy" });
    const drift = screen.getByRole("combobox", { name: "Highlight drift status" });
    expect(layout).toHaveValue("force");
    expect(drift).toHaveValue("all");
    fireEvent.change(layout, { target: { value: "grid" } });
    fireEvent.change(drift, { target: { value: "missing" } });
    expect(onLayoutChange).toHaveBeenCalledWith("grid");
    expect(onDriftFilterChange).toHaveBeenCalledWith("missing");
  });
});
