import { createRef } from "react";
import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";

import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Stack } from "../../../../primitives/Stack/versions/1.2.4-draft.1/Stack";
import { NamedSection } from "../../../../primitives/Stack/versions/1.2.4-draft.1/story";

describe("Stack semantic element", () => {
  it("keeps the div and its ref as the default", () => {
    const ref = createRef<HTMLDivElement>();
    renderWithProviders(<Stack ref={ref}>Default stack</Stack>);

    expect(screen.getByText("Default stack").tagName).toBe("DIV");
    expect(ref.current).toBe(screen.getByText("Default stack"));
  });

  it("renders a section and forwards its ref", () => {
    const ref = createRef<HTMLElement>();
    renderWithProviders(
      <Stack as="section" aria-label="Summary" ref={ref}>
        Section stack
      </Stack>,
    );

    expect(screen.getByRole("region", { name: "Summary" }).tagName).toBe("SECTION");
    expect(ref.current).toBe(screen.getByRole("region", { name: "Summary" }));
  });

  it("renders the catalog specimen as a named narrow region", () => {
    renderWithProviders(<NamedSection />);
    const region = screen.getByRole("region", { name: "Account summary" });
    expect(region.tagName).toBe("SECTION");
    expect(region).toHaveAttribute("data-measure", "narrow");
    expect(screen.getByRole("heading", { name: "Account summary", level: 2 })).toBe(region.firstElementChild);
  });
});
