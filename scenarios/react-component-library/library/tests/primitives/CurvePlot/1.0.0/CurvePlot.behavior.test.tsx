import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { CurvePlot } from "../../../../primitives/CurvePlot/versions/1.0.0/CurvePlot";

describe("CurvePlot", () => {
  it("labels the curve, plots its path and animates progress on that same curve", () => {
    renderWithProviders(<CurvePlot label="Standard ease" points={[0.2, 0, 0, 1]} />);

    const plot = screen.getByRole("img", {
      name: "Standard ease: cubic-bezier(0.2, 0, 0, 1)",
    });
    const curve = plot.querySelector("[data-curve-path]");
    const dot = plot.querySelector("[data-curve-dot]");
    const xMotion = dot?.querySelector("animate[attributeName='cx']");
    const yMotion = dot?.querySelector("animate[attributeName='cy']");

    expect(curve?.getAttribute("d")).toMatch(/^M 9 91 C 25.4 91 9 9 91 9$/);
    expect(xMotion?.getAttribute("values")?.split(";")).toHaveLength(21);
    expect(yMotion?.getAttribute("values")?.split(";")).toHaveLength(21);
    expect(xMotion?.getAttribute("keyTimes")).toBe(yMotion?.getAttribute("keyTimes"));
    expect(xMotion?.getAttribute("repeatCount")).toBe("indefinite");
    expect(Number(yMotion?.getAttribute("values")?.split(";")[10])).toBeLessThan(50);
  });

  it("fits overshoot control points while keeping the endpoint at progress one", () => {
    renderWithProviders(<CurvePlot label="Expressive" points={[0.16, 1.2, 0.3, 1.05]} />);

    const plot = screen.getByTestId("motion.curve-plot");
    const curve = plot.querySelector("[data-curve-path]")?.getAttribute("d");
    expect(curve).toContain("C 22.12 9 33.6 19.25 91 19.25");
    expect(plot.querySelector("[data-curve-endpoint][cx='91']")).toHaveAttribute("cy", "19.25");
  });

  it("rejects invalid CSS timing coordinates instead of drawing a misleading curve", () => {
    expect(() => renderWithProviders(<CurvePlot label="Invalid" points={[-0.1, 0, 0, 1]} />)).toThrow(
      "CurvePlot requires finite points and x control points from 0 to 1.",
    );
  });
});
