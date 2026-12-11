import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { NotificationDelivery } from "./NotificationDelivery";

const delivery = strings.pages.notificationDelivery;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it.each([
  ["unavailable", () => new Response(null, { status: 503 })],
  ["returning an unsupported status", () => Response.json({
    available: true, kinds: ["fixed"], review_minute: 1080, transition_minutes: 15, status: "unsupported",
  })],
])("leaves Settings usable when the Hub settings endpoint is %s", async (_condition, reply) => {
  await setLocale("en");
  const fetch = vi.fn(() => Promise.resolve(reply()));
  vi.stubGlobal("fetch", fetch);
  const calendarConnections = i18n.t(strings.pages.settings.integrationsHeading);
  const { queryClient } = renderWithProviders(<><p>{calendarConnections}</p><NotificationDelivery /></>);

  await waitFor(() => expect(queryClient.getQueryState(["reminder-delivery"])?.status).toBe("error"));
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(screen.getByText(calendarConnections)).toBeInTheDocument();
  expect(screen.queryByRole("switch")).not.toBeInTheDocument();
});

it("keeps the selected review and transition times after a failed save and retries the same choices", async () => {
  await setLocale("en");
  const initial = { available: true, kinds: ["fixed"], review_minute: 1080, transition_minutes: 0, status: "retrying" };
  let failSave: () => void = () => { throw new Error("Save has not started"); };
  let confirmSave: (response: Response) => void = (_response) => { throw new Error("Retry has not started"); };
  const put = vi.fn<(body: RequestInit["body"]) => Promise<Response>>()
    .mockImplementationOnce(() => new Promise((resolve) => {
      failSave = () => resolve(new Response(null, { status: 503 }));
    }))
    .mockImplementationOnce(() => new Promise((resolve) => { confirmSave = (response) => resolve(response); }));
  vi.stubGlobal("fetch", vi.fn((_url: string, init: RequestInit) => init.method === "PUT"
    ? put(init.body) : Promise.resolve(Response.json(initial))));
  const user = userEvent.setup();
  renderWithProviders(<NotificationDelivery />);

  expect(await screen.findByText(i18n.t(delivery.status.retrying))).toBeInTheDocument();
  const save = screen.getByRole("button", { name: i18n.t(delivery.save) });
  expect(save).toBeDisabled();
  await user.click(screen.getByRole("switch", { name: i18n.t(delivery.kinds.fixed) }));
  await user.click(screen.getByRole("switch", { name: i18n.t(delivery.kinds.review) }));
  await user.click(screen.getByRole("switch", { name: i18n.t(delivery.kinds.stop) }));
  const review = screen.getByLabelText(i18n.t(delivery.reviewTime));
  const transition = screen.getByLabelText(i18n.t(delivery.transitionTime));
  expect(transition).toHaveValue(15);
  fireEvent.change(review, { target: { value: "17:45" } });
  fireEvent.change(review, { target: { value: "" } });
  expect(review).toHaveValue("17:45");
  fireEvent.change(transition, { target: { value: "121" } });
  expect(transition).toBeInvalid();
  await user.click(save);
  expect(put).not.toHaveBeenCalled();

  fireEvent.change(transition, { target: { value: "25" } });
  await user.click(save);
  await waitFor(() => expect(save).toBeDisabled());
  act(() => { failSave(); });
  expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(delivery.error));
  expect(review).toHaveValue("17:45");
  expect(transition).toHaveValue(25);

  await user.click(save);
  const saved = { kinds: ["review", "stop"], review_minute: 1065, transition_minutes: 25 };
  await waitFor(() => expect(put).toHaveBeenCalledTimes(2));
  expect(put).toHaveBeenNthCalledWith(1, JSON.stringify(saved));
  expect(put).toHaveBeenNthCalledWith(2, JSON.stringify(saved));
  act(() => { confirmSave(Response.json({ ...initial, ...saved, status: "accepted" })); });
  expect(await screen.findByText(i18n.t(delivery.status.accepted))).toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("defaults to in-app delivery and saves an explicitly selected reminder", async () => {
  await setLocale("en");
  const defaults = { available: true, kinds: [], review_minute: 1080, transition_minutes: 15, status: "in_app" };
  const fetch = vi.fn((_url: string, init: RequestInit) => {
    if (init.method === "PUT") {
      return Promise.resolve(Response.json({ ...defaults, kinds: ["fixed"], status: "waiting" }));
    }
    return Promise.resolve(Response.json(defaults));
  });
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();

  renderWithProviders(<NotificationDelivery />);
  expect(await screen.findByText(i18n.t(strings.pages.notificationDelivery.status.in_app))).toBeInTheDocument();
  const fixed = screen.getByRole("switch", { name: i18n.t(strings.pages.notificationDelivery.kinds.fixed) });
  expect(fixed).not.toBeChecked();
  await user.click(fixed);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.pages.notificationDelivery.save) }));
  await waitFor(() => expect(fetch).toHaveBeenCalledWith(
    expect.stringContaining("/api/v1/review/reminder-delivery"),
    expect.objectContaining({
      method: "PUT",
      body: JSON.stringify({ kinds: ["fixed"], review_minute: 1080, transition_minutes: 15 }),
    }),
  ));
  expect(await screen.findByText(i18n.t(strings.pages.notificationDelivery.status.waiting))).toBeInTheDocument();
});

it("shows in-app availability when the owner cannot enable Hub delivery", async () => {
  await setLocale("en");
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json({
    available: false, kinds: [], review_minute: 1080, transition_minutes: 15, status: "in_app",
  }))));

  renderWithProviders(<NotificationDelivery />);
  expect(await screen.findByText(/Hub delivery requires deployment setup and a linked owner account/)).toBeInTheDocument();
  expect(screen.queryByRole("switch")).toBeNull();
});

it("refreshes an unresolved delivery status without discarding unsaved transition time", async () => {
  await setLocale("en");
  const initial = { available: true, kinds: ["stop"], review_minute: 1080, transition_minutes: 15, status: "retrying" };
  const fetch = vi.fn(() => Promise.resolve(Response.json(initial)))
    .mockImplementationOnce(() => Promise.resolve(Response.json(initial)))
    .mockImplementationOnce(() => Promise.resolve(Response.json({ ...initial, status: "unresolved" })));
  vi.stubGlobal("fetch", fetch);
  const { queryClient } = renderWithProviders(<NotificationDelivery />);

  const transition = await screen.findByLabelText(i18n.t(delivery.transitionTime));
  const save = screen.getByRole("button", { name: i18n.t(delivery.save) });
  expect(save).toBeDisabled();
  fireEvent.change(transition, { target: { value: "20" } });
  expect(save).toBeEnabled();

  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ["reminder-delivery"] });
  });
  expect(await screen.findByText(i18n.t(delivery.status.unresolved))).toBeInTheDocument();
  expect(transition).toHaveValue(20);
  expect(save).toBeEnabled();
});


it.each(["setup_required", "authority_unavailable"] as const)("shows %s while preserving owner opt-out", async (status) => {
  await setLocale("en");
  const settings = { available: true, kinds: ["fixed"], review_minute: 1080, transition_minutes: 15, status };
  const fetch = vi.fn((_url: string, init: RequestInit) => Promise.resolve(
    Response.json(init.method === "PUT" ? { ...settings, kinds: [] } : settings),
  ));
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();

  renderWithProviders(<NotificationDelivery />);
  expect(await screen.findByText(i18n.t(delivery.status[status]))).toBeInTheDocument();
  const fixed = screen.getByRole("switch", { name: i18n.t(delivery.kinds.fixed) });
  expect(fixed).toBeChecked();
  await user.click(fixed);
  await user.click(screen.getByRole("button", { name: i18n.t(delivery.save) }));
  await waitFor(() => expect(fetch).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({
    method: "PUT", body: JSON.stringify({ kinds: [], review_minute: 1080, transition_minutes: 15 }),
  })));
});
