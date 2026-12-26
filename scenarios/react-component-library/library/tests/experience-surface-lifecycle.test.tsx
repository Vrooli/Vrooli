import { render, screen } from "@testing-library/react";
import { it, expect } from "vitest";
import { ExperienceSurface } from "@vrooli/react-component-library/ExperienceSurface/1";

it.each(["loading", "partial", "error", "ready", "empty", "static"] as const)(
  "preserves content and announces only live changes in %s",
  (state) => {
    const message = "Review the latest results";
    const surface = (statusMessage?: string) => (
      <ExperienceSurface surfaceId="results" state={state} statusMessage={statusMessage}>
        <span>Results</span>
      </ExperienceSurface>
    );
    const { rerender } = render(surface(message));
    const region = screen.getByText("Results").closest("section");
    expect(region).toHaveAttribute("data-experience-surface", "results");
    expect(region).toHaveAttribute("data-experience-state", state);
    if (state === "loading") expect(region).toHaveAttribute("aria-busy", "true");
    else expect(region).not.toHaveAttribute("aria-busy");
    if (["loading", "partial", "error"].includes(state)) {
      const announcement = screen.getByRole("status", { name: message });
      expect(announcement).toHaveTextContent(message);
      expect(announcement).toHaveAttribute("aria-live", "polite");
    } else {
      expect(screen.queryByRole("status")).toBeNull();
    }
    rerender(surface());
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.getByText("Results").closest("section")).toBe(region);
  },
);
