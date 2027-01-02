import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { DrillStatus } from "../../api/drills";

vi.mock("../../hooks/usePlans", () => ({ usePlans: vi.fn() }));
vi.mock("../../hooks/useDrills", () => ({ useDrills: vi.fn() }));
vi.mock("../../hooks/useTargets", () => ({ useTargets: () => ({ data: [{ id: "t1", name: "research" }] }) }));
vi.mock("../../hooks/useDestinations", () => ({ useDestinations: () => ({ data: [{ id: "usb", name: "Elements" }] }) }));

import { useDrills } from "../../hooks/useDrills";
import { usePlans } from "../../hooks/usePlans";
import { NotTested } from "./NotTested";

const why = "Never tested, because reading back its 900 GB could take 38 hours, and a test may take at most 24 hours.";
const drill = (id: string, status: DrillStatus, more = {}) => ({ id, planId: "p1", targetId: "t1", destinationId: "usb", status, error: why, ...more });

/** Drills are given newest first, as the API lists them. */
function show(drills: unknown[], enabled = true) {
  vi.mocked(usePlans).mockReturnValue({ data: [{ id: "p1", enabled, targetIds: ["t1"], destinationIds: ["usb"] }] } as never);
  vi.mocked(useDrills).mockReturnValue({ data: drills } as never);
  renderWithProviders(<NotTested />);
}

afterEach(() => cleanup());

describe("NotTested", () => {
  it("names the copy and says why it has no result", () => {
    show([drill("new", DrillStatus.NOT_TESTED), drill("old", DrillStatus.VERIFIED)]);
    expect(screen.getByTestId(selectors.overview.notTested)).toHaveTextContent("research → Elements");
    expect(screen.getByText(why)).toBeInTheDocument();
  });

  it.each([
    ["a later drill had a result", [drill("new", DrillStatus.VERIFIED), drill("old", DrillStatus.NOT_TESTED)], true],
    ["a drill failed, which is told elsewhere", [drill("new", DrillStatus.FAILED)], true],
    ["it was retired", [drill("new", DrillStatus.NOT_TESTED, { retiredAt: {} })], true],
    ["its plan is off", [drill("new", DrillStatus.NOT_TESTED)], false],
  ])("shows nothing when %s", (_, drills, enabled) => {
    show(drills, enabled);
    expect(screen.queryByTestId(selectors.overview.notTested)).not.toBeInTheDocument();
  });
});
