import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Select } from "../../../../components/Select/versions/2.0.1/Select";

describe("Select automation contract", () => {
  it("provides a stable catalog selector and supports unique selectors for repeated fields", () => {
    render(
      <>
        <Select aria-label="Unit" options={[]} />
        <Select aria-label="Priority" options={[]} testId="logs-priority-filter" />
      </>,
    );

    expect(screen.getByTestId("forms.select")).toHaveAccessibleName("Unit");
    expect(screen.getByTestId("logs-priority-filter")).toHaveAccessibleName("Priority");
  });
});
