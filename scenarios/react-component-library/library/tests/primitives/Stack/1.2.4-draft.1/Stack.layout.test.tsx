import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Stack } from "../../../../primitives/Stack/versions/1.2.4-draft.1/Stack";
import { Cluster } from "../../../../primitives/Cluster/versions/1.0.3-draft.1/Cluster";
import { Inline } from "../../../../primitives/Inline/versions/1.1.3-draft.1/Inline";

describe("Stack layout axes", () => {
  it("uses a vertical axis by default and applies explicit gap tokens", () => {
    renderWithProviders(<Stack gap="2xs">Vertical</Stack>);
    const layout = screen.getByText("Vertical");
    expect(layout).toHaveAttribute("data-axis", "column");
    expect(layout).toHaveAttribute("data-gap", "2xs");
  });

  it("supports horizontal layout and wrapping", () => {
    renderWithProviders(
      <Stack axis="row" wrap gap="lg">
        Horizontal
      </Stack>,
    );
    const layout = screen.getByText("Horizontal");
    expect(layout).toHaveAttribute("data-axis", "row");
    expect(layout).toHaveAttribute("data-wrap", "true");
  });

  it("keeps the old Cluster and Inline specifiers as aliases with their former defaults", () => {
    renderWithProviders(
      <>
        <Cluster>Cluster alias</Cluster>
        <Inline>Inline alias</Inline>
      </>,
    );
    const cluster = screen.getByText("Cluster alias");
    const inline = screen.getByText("Inline alias");
    expect(cluster).toHaveAttribute("data-testid", "primitives.cluster");
    expect(cluster).toHaveAttribute("data-axis", "row");
    expect(cluster).toHaveAttribute("data-wrap", "true");
    expect(cluster).toHaveAttribute("data-align", "baseline");
    expect(inline).toHaveAttribute("data-testid", "primitives.inline");
    expect(inline).toHaveAttribute("data-axis", "row");
    expect(inline).not.toHaveAttribute("data-wrap");
  });
});
