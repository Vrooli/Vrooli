import { renderWithProviders } from "../test-utils";
import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";

import { LoadingState } from "@vrooli/react-component-library/LoadingState/1";

describe("LoadingState", () => {
  it("announces the loading label through the status region", () => {
    renderWithProviders(<LoadingState label="Loading…" />);
    const el = screen.getByRole("status");
    expect(el).toHaveTextContent("Loading…");
  });

  it("exposes the RCL loading state as a status region", () => {
    renderWithProviders(<LoadingState label="please wait" />);
    expect(screen.getByRole("status")).toHaveTextContent("please wait");
  });
});
