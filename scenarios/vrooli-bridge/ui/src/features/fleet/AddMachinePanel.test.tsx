import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { makeOnboardingOp } from "./mocks/factories";
import { AddMachinePanel } from "./AddMachinePanel";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("AddMachinePanel", () => {
  it("defaults to the machine-side join flow and switches to SSH onboarding", async () => {
    const user = userEvent.setup();
    renderWithProviders(<AddMachinePanel />);

    expect(screen.getByTestId(selectors.fleet.addMachine.panel)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.fleet.join.panel)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.onboard.form)).not.toBeInTheDocument();

    await user.click(screen.getByTestId(selectors.fleet.addMachine.sshTab));
    expect(await screen.findByTestId(selectors.fleet.onboard.form)).toBeInTheDocument();
  });

  it("opens SSH onboarding directly when retrying a saved onboarding failure", async () => {
    renderWithProviders(<AddMachinePanel retryTarget={makeOnboardingOp({ host: "retry.example" })} />);
    await waitFor(() => expect(screen.getByTestId(selectors.fleet.onboard.form)).toBeInTheDocument());
    expect(screen.getByTestId(selectors.fleet.onboard.host)).toHaveValue("retry.example");
  });
});
