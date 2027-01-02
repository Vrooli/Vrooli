import { describe, it, expect } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { StatCard } from "./index";

describe("StatCard", () => {
  it("renders the label", () => {
    render(<StatCard label="Total Runs" value="42" />);
    expect(screen.getByText("Total Runs")).toBeInTheDocument();
  });

  it("renders numeric values", () => {
    render(<StatCard label="Count" value="42" />);
    expect(screen.getByText("42")).toBeInTheDocument();
  });

  it("renders values exactly as supplied", () => {
    render(<StatCard label="Count" value="5" />);
    expect(screen.getByText("5")).toBeInTheDocument();
  });

  it("renders string values as-is", () => {
    render(<StatCard label="Status" value="Active" />);
    expect(screen.getByText("Active")).toBeInTheDocument();
  });

  it("renders the released trend slot", () => {
    render(
      <StatCard
        label="Queue"
        value="3"
        trend={<span>Pending requests</span>}
      >
      </StatCard>
    );
    expect(screen.getByText("Pending requests")).toBeInTheDocument();
  });

  it("does not render extra content when not provided", () => {
    render(<StatCard label="Queue" value="3" />);
    const article = screen.getByRole("article");
    expect(article.children).toHaveLength(2);
  });

  it("applies custom className", () => {
    render(<StatCard label="Test" value="1" className="custom-class" />);
    const article = screen.getByRole("article");
    expect(article).toHaveClass("custom-class");
  });

  it("marks the released metric surface", () => {
    render(<StatCard label="Test" value="1" />);
    const article = screen.getByRole("article");
    expect(article).toHaveAttribute("data-rcl-stat-card");
  });

  it("renders zero correctly", () => {
    render(<StatCard label="Count" value="0" />);
    expect(screen.getByText("0")).toBeInTheDocument();
  });
});
