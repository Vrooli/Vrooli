import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { ControlSurfacePage } from "./ControlSurfacePage";

afterEach(cleanup);

describe("ControlSurfacePage", () => {
  it("renders the add-machine join/SSH tabs on Setup", () => {
    renderWithProviders(<ControlSurfacePage area="Setup" description="setup" />);
    expect(screen.getByTestId(selectors.fleet.addMachine.panel)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.fleet.join.panel)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.fleet.addMachine.joinTab)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.fleet.addMachine.sshTab)).toBeInTheDocument();
  });

  it("opens the SSH form with the server named in the address", () => {
    renderWithProviders(<ControlSurfacePage area="Setup" description="setup" />, { initialEntries: ["/setup?host=203.0.113.7"] });
    expect(screen.getByTestId(selectors.fleet.onboard.host)).toHaveValue("203.0.113.7");
  });
});
