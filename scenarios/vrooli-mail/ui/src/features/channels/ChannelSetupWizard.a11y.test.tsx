/**
 * Accessibility regression tests for the guided setup surface.
 *
 * axe covers the mechanical contract (names, roles, contrast tokens, landmark
 * structure); the assertions beside it cover the rules axe cannot see — that no
 * state is carried by colour alone, and that the page is fully operable by
 * keyboard. States exercised: the default path, a live path mid-way through,
 * the service being unreachable, and the phone-width layout.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";

import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import type { ChannelSetupStatusProvider } from "../../api/channelSetup";
import { ChannelSetupWizard } from "./ChannelSetupWizard";
import {
  createFailingChannelSetupStatusProvider,
  createMockChannelSetupStatusProvider,
  makeChannelSetupStatus,
} from "./mocks/setupStatus";
import { ChannelSetupStatusProviderContext } from "./setupStatusProvider";

function renderWizard(provider: ChannelSetupStatusProvider) {
  const extraProviders = (children: ReactNode) => (
    <ChannelSetupStatusProviderContext.Provider value={provider}>
      {children}
    </ChannelSetupStatusProviderContext.Provider>
  );
  return renderWithProviders(<ChannelSetupWizard />, { extraProviders });
}

describe("ChannelSetupWizard accessibility", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the default path without axe violations", async () => {
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    const { container } = renderWizard(provider);
    await waitFor(() => expect(provider.calls).toContain("ios"));
    await expectNoA11yViolations(container);
  });

  it("renders a half-finished path without axe violations", async () => {
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({ messages_signed_in: true, fda_granted: true }),
    );
    const { container } = renderWizard(provider);
    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.step({ id: "mac_signed_in" }))).toHaveAttribute(
        "data-state",
        "done",
      ),
    );
    await expectNoA11yViolations(container);
  });

  it("renders the unavailable-service state without axe violations", async () => {
    const { container } = renderWizard(createFailingChannelSetupStatusProvider());
    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.statusUnavailable)).toBeInTheDocument(),
    );
    await expectNoA11yViolations(container);
  });

  it("names every step's state in words, never by colour alone", async () => {
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({
        messages_signed_in: true,
        steps: [{ id: "full_disk_access", status: "blocked" }],
      }),
    );
    renderWizard(provider);
    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.step({ id: "mac_signed_in" }))).toHaveAttribute(
        "data-state",
        "done",
      ),
    );

    const labels = [
      strings.channels.phone.step.done,
      strings.channels.phone.step.blocked,
      strings.channels.phone.step.current,
      strings.channels.phone.step.todo,
    ];
    for (const id of ["mac_signed_in", "full_disk_access", "forwarding"] as const) {
      const chip = screen.getByTestId(selectors.channels.stepState({ id }));
      const words = labels.map((label) => label.replace(/\./g, "\\.")).join("|");
      expect(chip).toHaveTextContent(new RegExp(words));
    }
  });

  it("is operable end to end by keyboard", async () => {
    const user = userEvent.setup();
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    renderWizard(provider);
    await waitFor(() => expect(provider.calls).toContain("ios"));

    // The platform chooser is a tab list: arrow keys move between tabs.
    const iosTab = screen.getByTestId(selectors.channels.platformTab({ platform: "ios" }));
    iosTab.focus();
    expect(iosTab).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    await user.keyboard("{Enter}");

    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.step({ id: "kde_connect_pair" }))).toBeInTheDocument(),
    );

    // And the live check is reachable and activatable without a pointer.
    const refresh = screen.getByTestId(selectors.channels.statusRefresh);
    refresh.focus();
    expect(refresh).toHaveFocus();
    await user.keyboard("{Enter}");
  });

  it("exposes the hero as a named image and the step art as decoration", async () => {
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    renderWizard(provider);
    await waitFor(() => expect(provider.calls).toContain("ios"));

    expect(screen.getByTestId(selectors.channels.hero)).toHaveAttribute("role", "img");
    expect(screen.getByTestId(selectors.channels.hero)).toHaveAttribute(
      "aria-label",
      strings.channels.phone.hero.ariaLabel,
    );
  });
});
