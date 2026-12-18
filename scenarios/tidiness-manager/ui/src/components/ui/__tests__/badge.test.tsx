import { describe, expect, it } from "vitest";
import "@testing-library/jest-dom/vitest";
import { render, screen } from "@testing-library/react";
import { Badge } from "@vrooli/react-component-library/Badge/1";

describe("shared Badge contract", () => {
  it("retains the default status semantics and explicit status variants", () => {
    render(<><Badge>Default</Badge><Badge variant="active">Active</Badge><Badge variant="paused">Paused</Badge><Badge variant="ghost">Ghost</Badge></>);
    expect(screen.getByRole("status", { name: "Status: default" })).toHaveAttribute("data-tone", "neutral");
    expect(screen.getByRole("status", { name: "Status: active" })).toHaveAttribute("data-tone", "info");
    expect(screen.getByRole("status", { name: "Status: paused" })).toHaveAttribute("data-tone", "warning");
    expect(screen.getByRole("status", { name: "Status: ghost" })).toHaveAttribute("data-appearance", "ghost");
  });

  it("keeps the shared small and large size contract", () => {
    render(<><Badge size="sm">Small</Badge><Badge size="lg">Large</Badge></>);
    expect(screen.getAllByRole("status", { name: "Status: default" }).map((badge) => badge.getAttribute("data-size"))).toEqual(["sm", "lg"]);
  });

  it("merges caller class names and forwards accessible labels", () => {
    render(<Badge className="custom-class" aria-label="Custom status">Badge</Badge>);
    expect(screen.getByRole("status", { name: "Custom status" })).toHaveClass("custom-class");
  });

  it("renders compound children without changing its status root", () => {
    render(<Badge><span>Icon</span><span>Text</span></Badge>);
    expect(screen.getByText("Icon")).toBeInTheDocument();
    expect(screen.getByText("Text")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveAttribute("data-rcl-badge");
  });
});
