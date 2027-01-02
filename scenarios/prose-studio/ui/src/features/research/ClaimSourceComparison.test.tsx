import { renderWithProviders } from "../../test-utils";
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ClaimSourceComparison } from "./ClaimSourceComparison";

describe("ClaimSourceComparison", () => {
  it("makes missing material and the need for human review explicit", () => {
    renderWithProviders(<ClaimSourceComparison draft="" message="" />);
    expect(screen.getByText(/This draft is empty/)).toBeInTheDocument();
    expect(screen.getByText(/No brief was provided/)).toBeInTheDocument();
    expect(
      screen.getByText(/No background text was included in the run request/),
    ).toBeInTheDocument();
    expect(screen.getByText(/Other material may exist/)).toHaveTextContent(
      /Sources evidence panel/,
    );
    expect(
      screen.getByRole("region", { name: /Run request brief and background/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/This view does not verify claims/),
    ).toBeInTheDocument();
  });
});
