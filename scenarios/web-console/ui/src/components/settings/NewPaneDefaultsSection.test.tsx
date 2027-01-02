import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { HEADER_COLORS } from "../../consts/config";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { renderWithProviders } from "../../test-utils";
import NewPaneDefaultsSection from "./NewPaneDefaultsSection";

describe("NewPaneDefaultsSection", () => {
  beforeEach(() => {
    const store = useWorkspaceStore.getState();
    store.setDefaultHeaderColor("transparent");
    store.setDefaultThemeId("slate-ocean");
    store.setDefaultFontSize(14);
    store.setPlusButtonBehavior("launcher");
  });

  it("uses the shared appearance editor to preview and update new-pane defaults", () => {
    renderWithProviders(<NewPaneDefaultsSection />);

    expect(screen.getByTestId("defaults-preview")).toBeInTheDocument();
    expect(screen.getByTestId("defaults-theme-slate-ocean")).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(screen.getByTestId("defaults-theme-dracula"));

    expect(useWorkspaceStore.getState().defaultThemeId).toBe("dracula");
  });

  it("keeps header color defaults and plus-button behavior available", () => {
    renderWithProviders(<NewPaneDefaultsSection />);
    const firstColor = HEADER_COLORS[0];

    if (!firstColor) throw new Error("expected a configured header color");
    fireEvent.click(screen.getByTestId(`forms.color-picker-defaults-header-color-palette-${firstColor}`));
    fireEvent.click(screen.getByTestId("plus-behavior-new-terminal"));

    expect(useWorkspaceStore.getState().defaultHeaderColor).toBe(firstColor);
    expect(useWorkspaceStore.getState().plusButtonBehavior).toBe("new-terminal");
  });
});
