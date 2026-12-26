import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CollapsibleRegion } from "../../../../components/CollapsibleRegion/versions/1.0.5-draft.1/CollapsibleRegion";

describe("CollapsibleRegion 1.0.5-draft.1", () => {
  it("keeps closed content mounted, hidden from assistive technology, and inert", () => {
    const { rerender } = render(
      <CollapsibleRegion open><button data-testid="nested-action">Nested action</button></CollapsibleRegion>,
    );
    const region = screen.getByTestId("motion.collapsible-region");
    const presence = region.parentElement;
    expect(screen.getByRole("button", { name: "Nested action" })).toBeInTheDocument();

    rerender(<CollapsibleRegion open={false}><button data-testid="nested-action">Nested action</button></CollapsibleRegion>);

    expect(region).toHaveAttribute("data-open", "false");
    expect(region).toHaveAttribute("aria-hidden", "true");
    expect(presence).toHaveAttribute("inert", "");
    expect(screen.getByTestId("nested-action")).toBeInTheDocument();
  });

  it("delegates interrupted exit and re-entry to shared Presence", () => {
    const { rerender } = render(<CollapsibleRegion open>Content</CollapsibleRegion>);
    const presence = screen.getByTestId("motion.collapsible-region").parentElement;

    rerender(<CollapsibleRegion open={false}>Content</CollapsibleRegion>);
    expect(presence).toHaveAttribute("data-presence-phase", "exiting");

    rerender(<CollapsibleRegion open>Content</CollapsibleRegion>);
    expect(presence).toHaveAttribute("data-presence-phase", "entering");
  });
});
