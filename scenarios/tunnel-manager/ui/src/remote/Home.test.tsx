import { create } from "@bufbuild/protobuf";
import { cleanup, screen, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { GetAccessHistoryResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import { ListEventsResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/recovery/recovery_pb";
import { ListRoutesResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/routes/routes_pb";
import { ListExposuresResponseSchema } from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import { accessClient } from "../api/access";
import { recoveryClient } from "../api/recovery";
import { routesClient } from "../api/routes";
import { exposureClient } from "../api/exposure";
import { useRoutes } from "react-router-dom";
import { routes } from "../app/routeConfig";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});
import { beforeEach } from "vitest";
import en from "../i18n/locales/en.json";
const copy = en.remote;
const notes = { scenario: "notes", name: "Notes", localPort: 32000 };
const saved = {
  id: "saved",
  scenario: "journal",
  subdomain: "journal",
  domain: "example.invalid",
  publicUrl: "https://journal.example.invalid",
  enabled: true,
};
const firstRun = create(ListRoutesResponseSchema, { availableApps: [notes] });
const installed = create(ListRoutesResponseSchema, {
  availableApps: [notes],
  routes: [saved],
});

beforeEach(async () => {
  await setLocale("en");
  vi.spyOn(accessClient, "getAccessHistory").mockResolvedValue(
    create(GetAccessHistoryResponseSchema),
  );
  vi.spyOn(recoveryClient, "listEvents").mockResolvedValue(
    create(ListEventsResponseSchema),
  );
  vi.spyOn(exposureClient, "listExposures").mockResolvedValue(
    create(ListExposuresResponseSchema),
  );
  vi.spyOn(exposureClient, "expose").mockRejectedValue(
    new Error("Unexpected grant"),
  );
});
function Destinations() {
  return useRoutes(routes);
}
function open() {
  return renderWithProviders(<Destinations />);
}
async function click(text: string) {
  const [button] = await screen.findAllByText(text);
  if (!button) throw new Error("Missing " + text);
  fireEvent.click(button);
}
it("[REQ:DASH-001] explores a first installation and cancels setup without publishing", async () => {
  vi.spyOn(routesClient, "listRoutes").mockResolvedValue(firstRun);
  open();
  await click(copy.chooseMyFirstApp);
  await click(notes.name);
  await click(copy.stayLocal);
  await click(copy.exploreWithAccessOff);
  expect(
    await screen.findByText(copy.remoteAccessIsOffLabel),
  ).toBeInTheDocument();
  await click(copy.chooseYourFirstApp);
  await click(copy.addALocalWebApp);
  expect(await screen.findByText(copy.checkLocalApp)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText(copy.close));
  expect(screen.queryByText(copy.checkLocalApp)).toBeNull();
  expect(exposureClient.expose).not.toHaveBeenCalled();
});
it("[REQ:DASH-003] never equates an unavailable manifest with no remote apps", async () => {
  vi.spyOn(routesClient, "listRoutes")
    .mockRejectedValueOnce(new Error("Manifest unavailable"))
    .mockResolvedValue(installed);
  open();
  expect(await screen.findByRole("alert")).toHaveTextContent(
    copy.canTVerifyRemoteAccess,
  );
  expect(screen.queryByText(copy.remoteAccessIsOffLabel)).toBeNull();
  await click(copy.retry);
  await click(copy.endAllAccess);
  await click(copy.keepAccess);
  expect(screen.getByText(copy.endAllAccess)).toBeInTheDocument();
  await click(copy.viewAllLabel + "1)");
  expect(
    await screen.findByText(copy.manageRemoteAccessOnThisComputer),
  ).toBeInTheDocument();
  await click(copy.addApp);
  expect(await screen.findByText(notes.name)).toBeInTheDocument();
  expect(screen.queryByText(copy.takeYourAppsWithYou)).toBeNull();
});
it("[REQ:DASH-001] allows a phone visitor to open More and return to Activity", async () => {
  vi.spyOn(routesClient, "listRoutes").mockResolvedValue(installed);
  open();
  await screen.findByText(copy.endAllAccess);
  await click(copy.more);
  const dialog = document.querySelector("dialog");
  if (!dialog) throw new Error("Missing menu");
  const item = Array.from(dialog.querySelectorAll("button")).find((b) =>
    b.textContent.includes(copy.devices),
  );
  if (!item) throw new Error("Missing device entry");
  fireEvent.click(item);
  await waitFor(() =>
    expect(
      screen.getByRole("region", { name: copy.devices }),
    ).toBeInTheDocument(),
  );
  await click(copy.activity);
  await waitFor(() =>
    expect(
      screen.getByRole("region", { name: copy.activity }),
    ).toBeInTheDocument(),
  );
  await click(copy.home);
  expect(await screen.findByText(copy.endAllAccess)).toBeInTheDocument();
});

it("[REQ:DASH-003] retains working access controls during an activity outage", async () => {
  vi.spyOn(routesClient, "listRoutes").mockResolvedValue(installed);
  vi.mocked(accessClient.getAccessHistory).mockRejectedValueOnce(
    new Error("Activity unavailable"),
  );
  open();
  expect(await screen.findByText(copy.endAllAccess)).toBeVisible();
  expect(await screen.findByRole("alert")).toHaveTextContent(
    copy.someActivityCouldnTBeLoaded,
  );
  const region = screen.getByTestId("page-overview");
  expect(region).toHaveAttribute("data-experience-state", "partial");
  await click(copy.retry);
  await waitFor(() =>
    expect(region).toHaveAttribute("data-experience-state", "ready"),
  );
  expect(screen.queryByRole("alert")).toBeNull();
  expect(exposureClient.expose).not.toHaveBeenCalled();
});
