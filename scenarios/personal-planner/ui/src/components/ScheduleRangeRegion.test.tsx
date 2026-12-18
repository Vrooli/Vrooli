import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { renderWithProviders } from "../test-utils";
import { ScheduleRangeRegion } from "./ScheduleRangeRegion";

describe("RCL schedule-range presentation boundary", () => {
  it("places live behavior slots in their declared order under a stable region identity", () => {
    renderWithProviders(
      <ScheduleRangeRegion
        visible
        slots={{
          composer: <button type="button">Open composer</button>,
          "job-status": <section aria-label="Schedule job">Running</section>,
          feedback: <p role="alert">Needs review</p>,
          proposal: <article>Proposed schedule</article>,
        }}
      />,
    );

    const region = document.querySelector('[data-rcl-region="schedule-range"]');
    expect(region).toBeInTheDocument();
    expect(region).toHaveAttribute("data-rcl-region-version", "1");
    // These receiver-authored edits must survive a later RCL region update.
    expect(region).toHaveAttribute("data-planner-region", "schedule-range");
    expect(region).toHaveAccessibleName("Schedule placement controls");
    const slots = Array.from(region?.querySelectorAll("[data-rcl-slot]") ?? []);
    expect(slots.map((slot) => slot.getAttribute("data-rcl-slot"))).toEqual([
      "composer",
      "job-status",
      "feedback",
      "proposal",
    ]);
    expect(slots[0]).toContainElement(screen.getByRole("button", { name: "Open composer" }));
    expect(slots[1]).toContainElement(screen.getByRole("region", { name: "Schedule job" }));
    expect(slots[2]).toContainElement(screen.getByRole("alert"));
    expect(slots[3]).toHaveTextContent("Proposed schedule");
  });

  it("follows Plan visibility without inventing application state", () => {
    const view = renderWithProviders(
      <ScheduleRangeRegion visible={false} slots={{}} />,
    );
    expect(document.querySelector('[data-rcl-region="schedule-range"]')).not.toBeInTheDocument();

    view.rerender(<ScheduleRangeRegion visible slots={{ feedback: <p role="alert">Error</p> }} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Error");
    view.rerender(<ScheduleRangeRegion visible={false} slots={{}} />);
    expect(document.querySelector('[data-rcl-region="schedule-range"]')).not.toBeInTheDocument();
  });
});
