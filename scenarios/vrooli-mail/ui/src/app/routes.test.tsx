/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-page tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { TestAppRouter } from "./routes";

// The settings route mounts the library notification card, which loads its
// catalogue after render; shell and routing assertions do not depend on it.
vi.mock("@vrooli/react-component-library/AppNotificationSettings/1", () => ({ AppNotificationSettings: () => null }));

// The channel route's setup surface polls a status endpoint. Routing assertions
// must not depend on that service existing, so the default provider is replaced
// with one that answers immediately and offline.
vi.mock("../api/channelSetup", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/channelSetup")>();
  return {
    ...actual,
    httpChannelSetupStatusProvider: {
      name: "routing-test",
      fetchStatus: (platform: "ios" | "android") =>
        Promise.resolve(actual.normalizeChannelSetupStatus({ steps: [] }, platform)),
    },
  };
});


describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the dashboard at /", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.dashboard)).toBeInTheDocument();
  });

  // EXAMPLE-DOMAIN:notes START
  it("renders the notes page at /notes", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/notes"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.notes)).toBeInTheDocument();
  });
  // EXAMPLE-DOMAIN:notes END

  it("renders the settings page at /settings", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/settings"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.settings)).toBeInTheDocument();
  });

  it("renders the channel setup page at /channels", async () => {
    renderWithProviders(<TestAppRouter initialEntries={["/channels"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.channels)).toBeInTheDocument();
    // Waiting on a value that only appears once the status provider has
    // answered keeps the check settled before the test ends.
    await waitFor(() =>
      expect(screen.getByTestId(selectors.channels.signal({ key: "signedIn" }))).toHaveTextContent(
        strings.channels.phone.status.no,
      ),
    );
  });
});
