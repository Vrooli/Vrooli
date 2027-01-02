import { describe, it, expect, vi } from "vitest";
import { screen, fireEvent } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { SubtabNav } from "./SubtabNav";

describe("SubtabNav", () => {
  it("renders scenarios and history subtabs", () => {
    const onSubtabChange = vi.fn();
    render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    expect(screen.getByText("Scenarios")).toBeInTheDocument();
    expect(screen.getByText("History")).toBeInTheDocument();
  });

  it("highlights the active subtab", () => {
    const onSubtabChange = vi.fn();
    render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    const scenariosTab = screen.getByRole("button", { name: "Scenarios" });
    expect(scenariosTab).toHaveClass("bg-white/10");
    expect(scenariosTab).toHaveClass("text-white");
  });

  it("inactive subtab has muted styling", () => {
    const onSubtabChange = vi.fn();
    render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    const historyTab = screen.getByRole("button", { name: "History" });
    expect(historyTab).toHaveClass("text-slate-400");
    expect(historyTab).not.toHaveClass("bg-white/10");
  });

  it("calls onSubtabChange when a subtab is clicked", () => {
    const onSubtabChange = vi.fn();
    render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    fireEvent.click(screen.getByText("History"));
    expect(onSubtabChange).toHaveBeenCalledWith("history");
  });

  it("has correct data-testid attributes", () => {
    const onSubtabChange = vi.fn();
    render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    expect(screen.getByTestId("test-genie-subtab-scenarios")).toBeInTheDocument();
    expect(screen.getByTestId("test-genie-subtab-history")).toBeInTheDocument();
  });

  it("switches active styling when subtab changes", () => {
    const onSubtabChange = vi.fn();
    const { rerender } = render(<SubtabNav activeSubtab="scenarios" onSubtabChange={onSubtabChange} />);

    expect(screen.getByRole("button", { name: "Scenarios" })).toHaveClass("bg-white/10");
    expect(screen.getByRole("button", { name: "History" })).not.toHaveClass("bg-white/10");

    rerender(<SubtabNav activeSubtab="history" onSubtabChange={onSubtabChange} />);

    expect(screen.getByRole("button", { name: "Scenarios" })).not.toHaveClass("bg-white/10");
    expect(screen.getByRole("button", { name: "History" })).toHaveClass("bg-white/10");
  });
});
