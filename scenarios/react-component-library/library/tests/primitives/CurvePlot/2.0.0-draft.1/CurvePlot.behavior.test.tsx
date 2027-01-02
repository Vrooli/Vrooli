import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { CurvePlot } from "../../../../primitives/CurvePlot/versions/2.0.0-draft.1/CurvePlot";

describe("CurvePlot", () => {
  it("keeps SVG points as a string while plotting a cubic-bezier tuple", () => {
    renderWithProviders(
      <CurvePlot label="Standard ease" curve={[0.2, 0, 0, 1]} points="0,0 10,10" />,
    );

    const plot = screen.getByRole("img", {
      name: "Standard ease: cubic-bezier(0.2, 0, 0, 1)",
    });
    const curve = plot.querySelector("[data-curve-path]");
    const dot = plot.querySelector("[data-curve-dot]");
    const xMotion = dot?.querySelector("animate[attributeName='cx']");
    const yMotion = dot?.querySelector("animate[attributeName='cy']");

    expect(plot).toHaveAttribute("points", "0,0 10,10");
    expect(curve?.getAttribute("d")).toMatch(/^M 9 91 C 25.4 91 9 9 91 9$/);
    expect(xMotion?.getAttribute("values")?.split(";")).toHaveLength(21);
    expect(yMotion?.getAttribute("values")?.split(";")).toHaveLength(21);
    expect(xMotion?.getAttribute("keyTimes")).toBe(yMotion?.getAttribute("keyTimes"));
    expect(xMotion?.getAttribute("repeatCount")).toBe("indefinite");
    expect(Number(yMotion?.getAttribute("values")?.split(";")[10])).toBeLessThan(50);
  });

  it("fits overshoot control points while keeping the endpoint at progress one", () => {
    renderWithProviders(<CurvePlot label="Expressive" curve={[0.16, 1.2, 0.3, 1.05]} />);

    const plot = screen.getByTestId("motion.curve-plot");
    const curve = plot.querySelector("[data-curve-path]")?.getAttribute("d");
    expect(curve).toContain("C 22.12 9 33.6 19.25 91 22.67");
    expect(plot.querySelector("[data-curve-endpoint][cx='91']")).toHaveAttribute("cy", "22.67");
  });

  it("rejects invalid CSS timing coordinates instead of drawing a misleading curve", () => {
    expect(() => CurvePlot({ label: "Invalid", curve: [-0.1, 0, 0, 1] })).toThrow(
      "CurvePlot requires finite curve coordinates and x control points from 0 to 1.",
    );
  });
});
