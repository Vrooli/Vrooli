import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CaptureGrid } from "@vrooli/react-component-library/CaptureGrid/1.0.8";

const cells = [
  { id: "a", viewport: "mobile", theme: "light" as const, status: "pass" as const, captureRef: "a.png" },
  { id: "b", viewport: "desktop", theme: "dark" as const, status: "missing" as const },
];

describe("CaptureGrid structure", () => {
  it("is a named list of status items, not a grid with childless cells", () => {
    render(<CaptureGrid cells={cells} />);
    const list = screen.getByRole("list", { name: "Evidence captures" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(screen.queryByRole("grid")).toBeNull();
    expect(screen.queryByRole("gridcell")).toBeNull();
  });

  it("states each capture's viewport, theme and status in text", () => {
    render(<CaptureGrid cells={cells} />);
    const items = screen.getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("mobile · light");
    expect(items[0]).toHaveTextContent("pass");
    expect(items[1]).toHaveAttribute("data-status", "missing");
  });

  it("shows a status instead of an empty list when there are no captures", () => {
    render(<CaptureGrid cells={[]} />);
    expect(screen.getByRole("status")).toHaveTextContent("No captures.");
    expect(screen.queryByRole("list")).toBeNull();
  });
});
