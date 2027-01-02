/**
 * The guided setup surface, driven entirely through the provider seam — no
 * network, no fake timers, and no dependence on the status endpoint existing
 * yet.
 *
 * These tests assert behaviour a person would notice: the right steps for the
 * phone they chose, the pairing-code direction stated explicitly, live state
 * landing on the right step, and the page still being a usable guide when the
 * service cannot be reached.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import type { ChannelSetupStatusProvider } from "../../api/channelSetup";
import { ChannelSetupWizard } from "./ChannelSetupWizard";
import {
  createFailingChannelSetupStatusProvider,
  createMockChannelSetupStatusProvider,
  makeChannelSetupStatus,
  makeChannelSetupStep,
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

/**
 * Renders and waits for the first status check to land, so later assertions see
 * a settled page rather than a state update arriving mid-test.
 */
async function renderSettled(
  provider: ReturnType<typeof createMockChannelSetupStatusProvider>,
  platform: "ios" | "android" = "ios",
) {
  const view = renderWizard(provider);
  await waitFor(() => expect(provider.calls).toContain(platform));
  return view;
}

const step = (id: Parameters<typeof selectors.channels.step>[0]["id"]) =>
  screen.getByTestId(selectors.channels.step({ id }));
const stepState = (id: Parameters<typeof selectors.channels.stepState>[0]["id"]) =>
  screen.getByTestId(selectors.channels.stepState({ id }));

describe("ChannelSetupWizard", () => {
  afterEach(() => {
    cleanup();
  });

  it("leads with the recommended iPhone path and its steps", async () => {
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    await renderSettled(provider);

    expect(screen.getByTestId(selectors.channels.recommended)).toHaveTextContent(
      strings.channels.phone.recommended,
    );
    expect(screen.getByTestId(selectors.channels.pathSummary)).toHaveTextContent(
      strings.channels.phone.path.iosSummary,
    );
    expect(step("mac_signed_in")).toBeInTheDocument();
    expect(step("forwarding_code")).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.channels.step({ id: "kde_connect_pair" }))).toBeNull();
  });

  it("numbers the steps and points at the one to do next", async () => {
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    await renderSettled(provider);

    expect(step("mac_signed_in")).toHaveTextContent("1");
    expect(step("full_disk_access")).toHaveTextContent("2");
    expect(stepState("mac_signed_in")).toHaveTextContent(strings.channels.phone.step.current);
    expect(stepState("full_disk_access")).toHaveTextContent(strings.channels.phone.step.todo);
    expect(step("mac_signed_in")).toHaveAttribute("data-state", "todo");
    expect(step("mac_signed_in")).toHaveAttribute("data-current", "true");
  });

  it("states which way round the pairing code goes", async () => {
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    await renderSettled(provider);

    const note = screen.getByTestId(selectors.channels.codeNote);
    expect(note).toHaveTextContent(strings.channels.phone.code.note);
    expect(note).toHaveTextContent(strings.channels.phone.code.expiry);
    expect(step("forwarding_code")).toHaveTextContent(strings.channels.phone.steps.forwarding_code.title);
  });

  it("switches the steps and the queried platform when another phone is chosen", async () => {
    const user = userEvent.setup();
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({ platform: "android" }),
    );
    await renderSettled(provider);

    await user.click(screen.getByTestId(selectors.channels.platformTab({ platform: "android" })));

    await waitFor(() => expect(provider.calls).toContain("android"));
    expect(step("kde_connect_pair")).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.channels.step({ id: "mac_signed_in" }))).toBeNull();
  });

  it("shows the webhook address on the iPhone-only path", async () => {
    const user = userEvent.setup();
    const provider = createMockChannelSetupStatusProvider(makeChannelSetupStatus());
    await renderSettled(provider);

    await user.click(screen.getByTestId(selectors.channels.platformTab({ platform: "ios_only" })));

    expect(screen.getByTestId(selectors.channels.webhookValue)).toHaveTextContent(
      "/channels/phone/inbound",
    );
    expect(screen.getByTestId(selectors.channels.webhookCopy)).toHaveTextContent(
      strings.channels.phone.webhook.copy,
    );
  });

  it("keeps the webhook alternative reachable on Android", async () => {
    const user = userEvent.setup();
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({ platform: "android" }),
    );
    await renderSettled(provider);

    await user.click(screen.getByTestId(selectors.channels.platformTab({ platform: "android" })));
    expect(screen.getByTestId(selectors.channels.androidAlternative)).toHaveTextContent(
      strings.channels.phone.androidAlt.heading,
    );
  });

  it("reflects live state on the right step and counts progress", async () => {
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({ messages_signed_in: true, fda_granted: true }),
    );
    await renderSettled(provider);

    expect(step("mac_signed_in")).toHaveAttribute("data-state", "done");
    expect(step("full_disk_access")).toHaveAttribute("data-state", "done");
    expect(stepState("mac_signed_in")).toHaveTextContent(strings.channels.phone.step.done);
    expect(stepState("forwarding")).toHaveTextContent(strings.channels.phone.step.current);
    expect(step("code_received")).toHaveAttribute("data-state", "todo");
    expect(screen.getByTestId(selectors.channels.progressInline)).toHaveTextContent(
      strings.channels.phone.progress.count,
    );
    expect(screen.getByTestId(selectors.channels.signal({ key: "signedIn" }))).toHaveTextContent(
      strings.channels.phone.status.yes,
    );
    expect(screen.getByTestId(selectors.channels.signal({ key: "forwarding" }))).toHaveTextContent(
      strings.channels.phone.status.no,
    );
  });

  it("surfaces a blocked step with the service's own explanation", async () => {
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({
        messages_signed_in: true,
        steps: [
          makeChannelSetupStep({
            id: "full_disk_access",
            status: "blocked",
            detail: "the reader is not installed",
          }),
        ],
      }),
    );
    await renderSettled(provider);

    expect(step("full_disk_access")).toHaveAttribute("data-state", "blocked");
    expect(stepState("full_disk_access")).toHaveTextContent(strings.channels.phone.step.blocked);
    expect(step("full_disk_access")).toHaveTextContent("the reader is not installed");
  });

  it("announces a step transition once, in one live region", async () => {
    const user = userEvent.setup();
    const provider = createMockChannelSetupStatusProvider([
      makeChannelSetupStatus(),
      makeChannelSetupStatus({ messages_signed_in: true }),
    ]);
    await renderSettled(provider);

    const live = screen.getByTestId(selectors.channels.announcement);
    expect(live).toHaveAttribute("aria-live", "polite");
    // Nothing is announced for the first reading of the checklist.
    expect(live).toHaveTextContent("");

    provider.advance();
    await user.click(screen.getByTestId(selectors.channels.statusRefresh));

    await waitFor(() =>
      expect(live).toHaveTextContent(strings.channels.phone.announce.stepDone),
    );
  });

  it("says the channel is ready once the service reports it", async () => {
    const provider = createMockChannelSetupStatusProvider(
      makeChannelSetupStatus({
        messages_signed_in: true,
        forwarding_enabled: true,
        fda_granted: true,
        last_message_at: "2026-12-31T10:00:00Z",
        ready: true,
      }),
    );
    await renderSettled(provider);

    expect(screen.getByTestId(selectors.channels.readyBanner)).toHaveTextContent(
      strings.channels.phone.status.readyTitle,
    );
    expect(step("code_received")).toHaveAttribute("data-state", "done");
    expect(screen.getByTestId(selectors.channels.progressInline)).toHaveTextContent(
      strings.channels.phone.progress.count,
    );
  });

  it("stays a usable guide when the status service cannot be reached", async () => {
    renderWizard(createFailingChannelSetupStatusProvider());

    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.statusUnavailable)).toHaveTextContent(
        strings.channels.phone.status.unavailableTitle,
      ),
    );
    // Every step is still there, still numbered, and still says what to do.
    expect(step("mac_signed_in")).toHaveTextContent("1");
    expect(step("mac_signed_in")).toHaveAttribute("data-state", "todo");
    expect(stepState("mac_signed_in")).toHaveTextContent(strings.channels.phone.step.current);
    expect(step("forwarding")).toHaveTextContent(strings.channels.phone.steps.forwarding.title);
    // And "unknown" is never rendered as a false "no".
    expect(screen.getByTestId(selectors.channels.signal({ key: "signedIn" }))).toHaveTextContent(
      strings.channels.phone.status.unknown,
    );
  });
});
