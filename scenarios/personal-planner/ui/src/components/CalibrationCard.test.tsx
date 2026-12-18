import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CalibrationCard } from "./CalibrationCard";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";

const copy = strings.calibration;

describe("review calibration", () => {
  it("distinguishes loading, outage and an empty sample", () => {
    const view = renderWithProviders(<CalibrationCard isLoading />);
    expect(screen.getByRole("status")).toHaveTextContent(copy.loading);
    view.rerender(<CalibrationCard isLoading={false} unavailable />);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.unavailable);
    view.rerender(<CalibrationCard isLoading={false} calibration={{ avgErrorPercent: 0, sampleSize: 0, accuracyTrend: [] }} />);
    expect(screen.getByRole("heading", { name: copy.firstReading })).toBeInTheDocument();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });

  it.each([
    { average: 25, key: copy.over, history: [20, 30], points: "0,88 100,12" },
    { average: -15, key: copy.under, history: [-15], points: "50,88" },
    { average: 0, key: copy.matched, history: [], points: "50,88" },
  ])("shows descriptive history for calibration average $average", ({ average, key, history, points }) => {
    renderWithProviders(<CalibrationCard isLoading={false} calibration={{ avgErrorPercent: average, sampleSize: 8, accuracyTrend: history }} />);
    expect(screen.getByRole("heading", { name: key })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: copy.trend }).querySelector("polyline")).toHaveAttribute("points", points);
    expect(screen.getByText(copy.readings)).toBeInTheDocument();
  });
});
