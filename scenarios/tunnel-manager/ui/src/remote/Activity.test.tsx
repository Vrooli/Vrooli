import { create } from "@bufbuild/protobuf";
import { cleanup, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { GetAccessHistoryResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import { ListEventsResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/recovery/recovery_pb";
import { ListRoutesResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { ListExposuresResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import { accessClient } from "../api/access";
import { recoveryClient } from "../api/recovery";
import { routesClient } from "../api/routes";
import { exposureClient } from "../api/exposure";
import { TestAppRouter } from "../app/routes";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("interleaves grant and recovery events within one second without displaying undated history", async () => {
  await setLocale("en");
  const seconds = BigInt(Math.floor(Date.now() / 1000) - 10);
  const title = "notes · Remote access grant revoked";
  const undated = "Missing time";
  const action = "connector_restarted";
  const history = vi.spyOn(accessClient, "getAccessHistory").mockResolvedValue(
    create(GetAccessHistoryResponseSchema, {
      events: [
        { at: { seconds, nanos: 10000000 }, text: title },
        { text: undated },
      ],
    }),
  );
  vi.spyOn(recoveryClient, "listEvents").mockResolvedValue(
    create(ListEventsResponseSchema, {
      events: [
        {
          createdAt: { seconds, nanos: 900000000 },
          action,
        },
      ],
    }),
  );
  vi.spyOn(routesClient, "listRoutes").mockResolvedValue(
    create(ListRoutesResponseSchema),
  );
  vi.spyOn(exposureClient, "listExposures").mockResolvedValue(
    create(ListExposuresResponseSchema),
  );
  renderWithProviders(<TestAppRouter initialEntries={["/activity"]} />, {
    withoutRouter: true,
  });
  const grant = await screen.findByText(title);
  const recovery = await screen.findByText(action.replace("_", " "));
  expect(
    recovery.compareDocumentPosition(grant) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  expect(screen.queryByText(undated)).toBeNull();
  expect(history).toHaveBeenCalledWith({ limit: 1000 });
});
