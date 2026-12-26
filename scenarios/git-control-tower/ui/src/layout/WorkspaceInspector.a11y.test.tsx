import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { WorkspaceInspector } from "./WorkspaceInspector";

it("exposes the primary comparison and supporting repository panels to assistive technology", async () => {
  const { container } = renderWithProviders(<WorkspaceInspector
    position="left"
    primary={<section aria-label="File diff">Selected file changes</section>}
    stack={<section aria-label="Changes">Working directory files</section>}
    onResize={vi.fn()}
  />);
  expect(screen.getByRole("main")).toContainElement(screen.getByRole("region", { name: "File diff" }));
  expect(screen.getByRole("main")).toContainElement(screen.getByRole("region", { name: "Changes" }));
  await expectNoA11yViolations(container);
});
