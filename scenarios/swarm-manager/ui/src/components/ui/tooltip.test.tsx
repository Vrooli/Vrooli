import { screen, waitFor } from "@testing-library/react";
import { renderWithProviders as renderWithCanonicalProviders } from "../../test-utils/renderWithProviders";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { Tooltip, TooltipContent, TooltipTrigger } from "@vrooli/react-component-library/Tooltip/1";

describe("Tooltip", () => {
  it("shows on hover after a delay and hides on mouse leave", async () => {
    const user = userEvent.setup();

    renderWithCanonicalProviders(
      <Tooltip delay={0}>
        <TooltipTrigger asChild><button type="button">Hover me</button></TooltipTrigger>
        <TooltipContent data-testid="tooltip">Helpful context</TooltipContent>
      </Tooltip>,
    );

    await user.hover(screen.getByRole("button", { name: "Hover me" }));
    await waitFor(() => expect(screen.getByRole("tooltip")).toHaveTextContent("Helpful context"));

    await user.unhover(screen.getByRole("button", { name: "Hover me" }));
    await waitFor(() => expect(screen.queryByRole("tooltip")).not.toBeInTheDocument());
  });

  it("shows on focus and hides on Escape", async () => {
    const user = userEvent.setup();

    renderWithCanonicalProviders(
      <Tooltip delay={0}>
        <TooltipTrigger asChild><button type="button">Focus me</button></TooltipTrigger>
        <TooltipContent>Keyboard context</TooltipContent>
      </Tooltip>,
    );

    await user.tab();

    const trigger = screen.getByRole("button", { name: "Focus me" });
    const tooltip = await screen.findByRole("tooltip");
    expect(tooltip).toHaveTextContent("Keyboard context");
    expect(trigger).toHaveAttribute("aria-describedby");

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("tooltip")).not.toBeInTheDocument());
  });
});
