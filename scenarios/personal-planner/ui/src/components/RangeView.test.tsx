import { create } from "@bufbuild/protobuf";
import { AllocationSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { RangeView } from "./RangeView";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";

const copy = strings.planRanges;
const items = [
  create(AllocationSchema, { id: "dated", title: "Hold for later", localDate: "2026-12-01", dated: true, startMinutes: -1, durationMinutes: 15 }),
  create(AllocationSchema, { id: "later", title: "Pack materials", localDate: "2026-12-02", startMinutes: 510, durationMinutes: 25, sourceLabel: "Native" }),
  create(AllocationSchema, { id: "first", title: "Pick up order", localDate: "2026-12-01", startMinutes: 570, durationMinutes: 45 }),
  create(AllocationSchema, { id: "second", title: "Deliver receipt", localDate: "2026-12-01", startMinutes: 675, durationMinutes: 15 }),
];

describe("accepted Plan ranges", () => {
  it.each(["agenda", "timeline", "week"] as const)("keeps %s chronological and shows date-only work without midnight", (view) => {
    renderWithProviders(<RangeView view={view} query={items} loading={false} error={false} />);
    expect(screen.getByLabelText(copy[view])).toBeInTheDocument();
    const [first, second, dateOnly, nextDay] = screen.getAllByRole("article");
    expect(first).toHaveTextContent("Pick up order");
    expect(first).toHaveTextContent("09:30");
    expect(second).toHaveTextContent("Deliver receipt");
    expect(dateOnly).toHaveTextContent(copy.dateOnly);
    expect(nextDay).toHaveTextContent("Pack materials");
    expect(nextDay).toHaveTextContent("Native");
    expect(screen.queryByText(/-1:|00:00/)).not.toBeInTheDocument();
  });

  it("separates loading, unavailable and empty states", () => {
    const render = renderWithProviders(<RangeView view="agenda" query={[]} loading error={false} />);
    expect(screen.getByRole("status")).toHaveTextContent(copy.loading);
    render.rerender(<RangeView view="agenda" query={[]} loading={false} error />);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.error);
    render.rerender(<RangeView view="agenda" query={[]} loading={false} error={false} />);
    expect(screen.getByText(copy.empty)).toBeVisible();
  });
});
