import { Gate } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { ComputeProvider } from "@vrooli/compute-ui";
import { createFixture } from "@vrooli/compute-ui/fixtures";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { it, expect, afterEach, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Quote } from "./Quote";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
it.each([
  "unchanged",
  "price",
  "destination",
  "expiry",
  "file retention",
  "missing proof",
  "wrong machine",
  "inconsistent deadline",
  "blocked",
  "unexplained",
])(
  "reviews a bounded GPU offer with %s response without authorizing spend or copying files",
  async (variation) => {
    await setLocale("en");
    const service = await createFixture("home", { pace: 0 });
    const reason = "Your provider has paused new reservations";
    const original = service.clients.rental.reviewChange.bind(
      service.clients.rental,
    );
    const review = vi.spyOn(service.clients.rental, "reviewChange");
    review.mockImplementation(async (input, options) => {
      const response = await original(input, options);
      const result = response.review;
      if (variation === "file retention" && result?.files)
        result.files.what = "copy";
      if (variation === "missing proof" && result) result.digest = "";
      if (variation === "wrong machine" && result?.change)
        result.change.computerId = "other";
      if (
        variation === "inconsistent deadline" &&
        result?.latestEndAt &&
        result.endsAt
      )
        result.latestEndAt.seconds = result.endsAt.seconds - 1n;
      if (variation === "price" && result?.atMost)
        result.atMost = {
          ...result.atMost,
          micros: result.atMost.micros + 100n,
        };
      if (variation === "destination" && result?.change?.action.case === "rent")
        result.change.action.value.offerId = "other";
      if (variation === "expiry" && result?.expiresAt)
        result.expiresAt.seconds = 0n;
      if ((variation === "blocked" || variation === "unexplained") && result) {
        result.gate = Gate.CANNOT;
        result.gateReason = variation === "blocked" ? reason : "";
      }
      return response;
    });
    const apply = vi.spyOn(service.clients.rental, "applyChange");
    renderWithProviders(
      <ComputeProvider
        clients={service.clients}
        clock={service.clock}
        timeZone={service.timeZone}
        go={() => undefined}
        locale="en"
      >
        <Quote />
      </ComputeProvider>,
    );
    const select = screen.getByLabelText(en.studioSettings.destination);
    await waitFor(() => expect(select).toBeEnabled());
    const option = select.querySelector('option:not([value=""])');
    expect(option).toBeTruthy();
    fireEvent.change(select, {
      target: { value: option?.getAttribute("value") },
    });
    await waitFor(() => expect(review).toHaveBeenCalled());
    expect(review.mock.calls[0]?.[0]).toMatchObject({
      change: {
        action: {
          case: "rent",
          value: {
            copyFiles: false,
            rounds: [],
            term: { case: "duration", value: { seconds: 3600n } },
          },
        },
      },
    });
    if (variation === "blocked" || variation === "unexplained") {
      await screen.findByText(
        variation === "blocked" ? reason : en.studioSettings.unavailable,
      );
      expect(screen.queryByText(en.studioSettings.providerMaximum)).toBeNull();
      expect(apply).not.toHaveBeenCalled();
      return;
    }
    if (variation !== "unchanged") {
      await screen.findByText(en.studioSettings.quoteChanged);
      fireEvent.click(
        screen.getByRole("button", { name: en.studioSettings.retry }),
      );
      await waitFor(() => expect(select).toBeEnabled());
      expect(select).toHaveValue("");
      expect(screen.queryByText(en.studioSettings.quoteChanged)).toBeNull();
      expect(screen.queryByText(en.studioSettings.providerMaximum)).toBeNull();
      expect(apply).not.toHaveBeenCalled();
      return;
    }
    await screen.findByText(en.studioSettings.providerMaximum);
    fireEvent.change(screen.getByLabelText(en.studioSettings.timeLimit), {
      target: { value: "2" },
    });
    expect(screen.queryByText(en.studioSettings.providerMaximum)).toBeNull();
    expect(apply).not.toHaveBeenCalled();
  },
);
