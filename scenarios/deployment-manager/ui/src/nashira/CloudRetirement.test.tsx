import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { CloudActivity } from "./CloudActivity";
import { Lease } from "../features/releases/ReleaseOperationPanel";

const id = "release-op-stage";
const profileId = "web-console/staging";
const operationURL = "/api/v1/release-operations/" + id;
const retireURL = operationURL + "/request-cloud-teardown";
const time = "2026-12-26T12:00:00Z";
const order = {
  operation_id: id,
  profile_id: profileId,
  release_id: "stage",
  status: "failed",
  active_stage: "cloud_admission",
  created_at: time,
  updated_at: time,
  cloud_acquire_compute: true,
  cloud_compute_manager_instance_id: "cm-1",
  cloud_acquire_receipt: { instance_id: "cm-1", persisted_at: time },
};

function show(
  initial = "",
  change: object = {},
  receipt: object = {},
  missing = false,
) {
  const calls: string[] = [];
  let state = initial;
  let reads = 0;
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const { pathname, search } = new URL(url, location.href);
    if (pathname.includes("/embedded/"))
      return Response.json({
        scenario: "compute-manager",
        url: "https://example.invalid/compute",
      });
    if (init.method === "POST") {
      calls.push(pathname + search);
      if (missing)
        return Response.json(
          {
            error:
              "Compute Manager has no retirement receipt for this request.",
          },
          { status: 409 },
        );
      if (search === "?intent=cancel-reservation") state = "pending";
      if (search === "?intent=check" || search === "?intent=retry")
        state = "released";
    } else if (pathname === operationURL) reads++;
    return Response.json({
      ...order,
      ...change,
      ...(state && {
        status: "canceled",
        active_stage: "reservation-canceled",
        cloud_teardown_receipt: {
          state,
          reason: "Server record",
          persisted_at: time,
          compute_manager_instance_id: "cm-1",
          teardown_idempotency_key: "dm-release:" + id,
          ...receipt,
        },
      }),
    });
  });
  renderWithProviders(
    <CloudActivity
      id={id}
      profileId={profileId}
      scenario="web-console"
      environment="staging"
      ready
      checking={false}
      inventory={[]}
      select={vi.fn()}
    />,
  );
  return { calls, reads: () => reads };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("opens the same rental from staging, lease review and retirement", async () => {
  const instance = "west/one ?#";
  const operation = {
    ...order,
    cloud_compute_manager_instance_id: instance,
    cloud_acquire_receipt: { instance_id: instance, persisted_at: time },
  };
  const { calls } = show("", operation);
  fireEvent.click(await screen.findByText("Server and lease"));
  const retirement = {
    ...operation,
    cloud_teardown_receipt: { state: "pending", reason: "Checking", persisted_at: time },
  };
  renderWithProviders(
    <>
      <Lease operation={operation} disabled={false} run={vi.fn()} />
      <Lease operation={retirement} disabled={false} run={vi.fn()} />
    </>,
  );
  await waitFor(() => {
    const links = screen.getAllByRole("link", { name: /View server/ });
    expect(links).toHaveLength(3);
    for (const link of links) {
      expect(link).toHaveAttribute(
        "href",
        "https://example.invalid/compute/computers/rental%3Awest%2Fone%20%3F%23",
      );
    }
  });
  expect(calls).toEqual([]);
});

it.each(["cloud_admission", "deployment-unsent"])("requires a separate hold after %s, then reads the same retirement", async (stage) => {
  const { calls } = show("", { active_stage: stage });
  fireEvent.click(await screen.findByText("Server and lease"));
  if (stage === "deployment-unsent")
    expect(screen.queryByText("Hold to resume this operation")).toBeNull();
  const cancel = screen.getByRole("button", {
    name: "Hold to cancel and retire",
  });
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
  fireEvent.keyDown(cancel, { key: "Enter" });
  fireEvent.keyUp(cancel, { key: "Enter" });
  expect(calls).toEqual([]);
  fireEvent.keyDown(cancel, { key: "Enter" });
  await screen.findByText("Retirement pending", {}, { timeout: 3500 });
  expect(calls).toEqual([retireURL + "?intent=cancel-reservation"]);
  expect(screen.queryByText("Hold to cancel and retire")).toBeNull();
  expect(screen.queryByText("Hold to resume this operation")).toBeNull();
  fireEvent.click(screen.getByText("Check retirement"));
  await screen.findByText("Server retired");
  expect(calls).toEqual([
    retireURL + "?intent=cancel-reservation",
    retireURL + "?intent=check",
  ]);
  expect(screen.queryByText("Review renewal")).toBeNull();
  expect(screen.queryByText("Check retirement")).toBeNull();
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
});

it.each(["pending", "ambiguous"])(
  "distinguishes local refresh from the explicit %s receipt lookup",
  async (state) => {
    const { calls, reads } = show(state);
    await screen.findByText("Check retirement");
    fireEvent.click(screen.getByText("Refresh status"));
    await waitFor(() => expect(reads()).toBe(2));
    expect(calls).toEqual([]);
    expect(screen.queryByText("Review renewal")).toBeNull();
    await waitFor(() =>
      expect(screen.getByText("Check retirement")).toBeEnabled(),
    );
    fireEvent.click(screen.getByText("Check retirement"));
    await screen.findByText("Server retired");
    expect(calls).toEqual([retireURL + "?intent=check"]);
  },
);

it("offers cancellation after an independent server order check", async () => {
  const { calls } = show("", {
    status: "ambiguous",
    active_stage: "reservation-confirmed",
  });
  fireEvent.click(await screen.findByText("Server and lease"));
  expect(
    screen.getByRole("button", { name: "Hold to cancel and retire" }),
  ).toBeEnabled();
  expect(calls).toEqual([]);
});

it.each(["pending", "ambiguous"])(
  "requires a fresh hold to retry retirement when %s with no owner receipt",
  async (state) => {
    const { calls } = show(state);
    const retry = await screen.findByRole("button", {
      name: "Hold to retry retirement",
    });
    expect(
      screen.getByText(/Deployment Manager verifies the same server/i),
    ).toBeVisible();
    fireEvent.click(retry);
    fireEvent.keyDown(retry, { key: "Enter" });
    fireEvent.keyUp(retry, { key: "Enter" });
    expect(calls).toEqual([]);
    fireEvent.keyDown(retry, { key: "Enter" });
    await screen.findByText("Server retired", {}, { timeout: 3500 });
    expect(calls).toEqual([retireURL + "?intent=retry"]);
    expect(screen.queryByText("Hold to retry retirement")).toBeNull();
  },
);

it("keeps the saved server and deliberate retry when a fresh owner read finds no receipt", async () => {
  const { calls } = show("ambiguous", {}, {}, true);
  fireEvent.click(await screen.findByText("Check retirement"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Compute Manager has no retirement receipt",
  );
  expect(calls).toEqual([retireURL + "?intent=check"]);
  const retry = screen.getByRole("button", {
    name: "Hold to retry retirement",
  });
  expect(retry).toBeEnabled();
  fireEvent.keyDown(retry, { key: "Enter" });
  await waitFor(
    () =>
      expect(calls).toEqual([
        retireURL + "?intent=check",
        retireURL + "?intent=retry",
      ]),
    { timeout: 3500 },
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Compute Manager has no retirement receipt",
  );
  expect(screen.getByText("Retirement unconfirmed")).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Hold to retry retirement" }),
  ).toBeEnabled();
});

it.each([
  { owner_receipt: { state: "RELEASE_STATE_PENDING" } },
  { compute_manager_instance_id: "other" },
  { teardown_idempotency_key: "dm-release:another" },
])(
  "only allows readback when the owner has a receipt or the local target differs %#",
  async (receipt) => {
    const { calls } = show("pending", {}, receipt);
    await screen.findByText("Check retirement");
    expect(screen.queryByText("Hold to retry retirement")).toBeNull();
    expect(calls).toEqual([]);
  },
);

it.each(["cloud_admission", "deployment-unsent"])("protects the owner intent even if the stage reads %s", async (stage) => {
  const { calls } = show("", {
    active_stage: stage,
    cloud_step: { state: "intent", operation_id: id },
  });
  fireEvent.click(await screen.findByText("Server and lease"));
  expect(screen.getByText("Hold to resume this operation")).toBeVisible();
  expect(screen.queryByText("Hold to cancel and retire")).toBeNull();
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
  expect(calls).toEqual([]);
});

it("warns when an existing server operation has no assigned deployment", async () => {
  const { calls } = show("", {
    cloud_acquire_compute: false,
    cloud_step: { state: "intent", operation_id: id },
  });
  expect(await screen.findByRole("alert")).toHaveTextContent("no assigned deployment");
  expect(screen.queryByText("Server and lease")).toBeNull();
  expect(screen.queryByText("Hold to cancel and retire")).toBeNull();
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
  expect(calls).toEqual([]);
});

it.each([
  { status: "ambiguous", active_stage: "acquire-reconcile" },
  { status: "failed", active_stage: "orchestrate" },
  {
    cloud_acquire_receipt: { instance_id: "wrong-server", persisted_at: time },
  },
])(
  "protects uncertain deployments and mismatched receipts %#",
  async (change) => {
    const { calls } = show("", change);
    fireEvent.click(await screen.findByText("Server and lease"));
    expect(screen.queryByText("Hold to cancel and retire")).toBeNull();
    expect(screen.queryByText("Hold to request retirement")).toBeNull();
    expect(calls).toEqual([]);
  },
);
