import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { Cloud } from "./Cloud";
import { retiredTarget } from "./retirement";

const profile = {
  id: "web-console/staging",
  scenario: "web-console",
  name: "Web Console",
  version: 1,
  tiers: [4],
};
const id = "release-op-order";
const time = "2026-12-27T02:01:02Z";
const pending = {
  deployment_id: "first",
  scenario_id: profile.scenario,
  environment: "staging",
  status: "pending",
  target_id: "machine:bridge-1",
};
const order = {
  operation_id: id,
  release_id: "order",
  profile_id: profile.id,
  status: "failed",
  active_stage: "orchestrate",
  created_at: time,
  updated_at: time,
  cloud_acquire_compute: true,
  cloud_compute_manager_instance_id: "cm-1",
  cloud_target_id: pending.target_id,
  cloud_acquire_receipt: { instance_id: "cm-1", persisted_at: time },
  cloud_step: {
    operation_id: id,
    state: "cancelled",
    owner_operation_id: "op-first",
    request_key: "dm-cloud:" + id,
    deployment_id: "first",
  },
};
const imported = {
  cloud_teardown_receipt: {
    state: "released",
    teardown_idempotency_key: "dm-observed-retirement:" + id,
    compute_manager_instance_id: "cm-1",
    owner_receipt: { state: "RELEASE_STATE_RELEASED" },
    persisted_at: time,
    reason: "The server was already retired. No retirement request was sent.",
  },
};
const hold = "Hold to import retirement receipt";
const importURL =
  "/api/v1/release-operations/" +
  id +
  "/request-cloud-teardown?intent=import-retirement";
function openOrder(change: object = {}, rows = [pending]) {
  let confirmed = false;
  let conflict = false;
  const calls: string[] = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const { pathname: path, search } = new URL(url, location.href);
    if (path.includes("/embedded/")) {
      const scenario = path.split("/embedded/")[1]?.split("/")[0] ?? "";
      return Response.json({
        scenario,
        url: "https://example.invalid/" + scenario,
      });
    }
    if (path.endsWith("/ListOperationsByProfile"))
      return Response.json({ operationIds: [id] });
    if (path.endsWith("/cloud/deployments"))
      return Response.json({
        scenario_id: profile.scenario,
        deployments: rows,
      });
    if (path.includes("/release-operations/")) {
      if (init.method === "POST") {
        calls.push(path + search);
        if (conflict)
          return Response.json(
            { error: "Compute Manager hasn’t confirmed retirement." },
            { status: 409 },
          );
        confirmed = true;
      }
      const standing = { ...order, ...change };
      const closed =
        standing.status === "ambiguous" && standing.cloud_step
          ? { status: "failed", active_stage: "retired-unapproved" }
          : {};
      return Response.json({
        ...standing,
        ...(confirmed && { ...imported, ...closed }),
      });
    }
    throw new Error("Unexpected request " + path);
  });
  renderWithProviders(<Cloud profile={profile} back={vi.fn()} />, {
    route: "/?page=cloud&profile=web-console%2Fstaging",
  });
  return {
    calls,
    refuse: () => {
      conflict = true;
    },
  };
}
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("records retirement separately while keeping the canceled deployment in history", async () => {
  const { calls } = openOrder();
  const button = await screen.findByRole("button", { name: hold });
  await waitFor(() => expect(button).toBeEnabled());
  expect(screen.getByText(/won’t shut down a server/)).toBeVisible();
  expect(
    screen.queryByText(
      /Hold to cancel|Hold to request retirement|Prepare another staging order/,
    ),
  ).toBeNull();
  fireEvent.keyDown(button, { key: "Enter" });
  fireEvent.keyUp(button, { key: "Enter" });
  expect(calls).toEqual([]);
  fireEvent.keyDown(button, { key: "Enter" });
  await screen.findByText("Server retired", {}, { timeout: 3500 });
  expect(screen.getByText("Cloud operation canceled")).toBeVisible();
  expect(screen.getByText(/No retirement request was sent/)).toBeVisible();
  expect(
    screen.queryByText(/Hold to import|Review renewal|Prepare an update/),
  ).toBeNull();
  fireEvent.click(await screen.findByText("Prepare another staging order"));
  expect(screen.getByRole("button", { name: "Prepare staging" })).toBeVisible();
  expect(calls).toEqual([importURL]);
});
it("retains access when inventory has lost this deployment but owner evidence is incomplete", async () => {
  const o = openOrder({}, []);
  o.refuse();
  const button = await screen.findByRole("button", { name: hold });
  await waitFor(() => expect(button).toBeEnabled());
  fireEvent.keyDown(button, { key: "Enter" });
  expect(
    await screen.findByText(
      /hasn’t confirmed retirement/,
      {},
      { timeout: 3500 },
    ),
  ).toBeVisible();
  expect(
    screen.queryByText(/Server retired|Prepare another staging order/),
  ).toBeNull();
  expect(button).toBeEnabled();
  expect(o.calls).toEqual([importURL]);
});
it.each([
  { status: "ambiguous" },
  { cloud_existing_deployment_id: "first" },
  { cloud_step: { ...order.cloud_step, state: "waiting_input" } },
  { cloud_step: { ...order.cloud_step, verification_state: "passed" } },
  { cloud_step: { ...order.cloud_step, request_key: "other" } },
  { cloud_compute_manager_instance_id: "elsewhere" },
])("hides receipt import on active or mismatched work %#", async (change) => {
  const { calls } = openOrder(change);
  await screen.findByText("Refresh status");
  expect(screen.queryByText(hold)).toBeNull();
  expect(calls).toEqual([]);
});
it.each([{ target_id: "machine:replacement" }, { deployment_id: "other" }])(
  "never treats a different deployment or target as vacant %#",
  (change) => {
    expect(
      retiredTarget({ ...order, ...imported }, { ...pending, ...change }),
    ).toBe(false);
  },
);

it.each([
  { status: "deployed", last_deployed_at: time },
  { target_id: "compute-manager:cm-1" },
])(
  "recognizes the retired deployment even when inventory still shows it %#",
  (change) => {
    expect(
      retiredTarget({ ...order, ...imported }, { ...pending, ...change }),
    ).toBe(true);
  },
);

it.each([
  "enrolling",
  "reservation-ended",
  "reservation-confirmed",
  "acquire-reconcile",
])(
  "offers an explicit receipt import while stopped at %s",
  async (active_stage) => {
    const { calls } = openOrder(
      {
        cloud_step: undefined,
        cloud_target_id: undefined,
        status: "ambiguous",
        active_stage,
      },
      [],
    );
    const importButton = await screen.findByRole("button", { name: hold });
    await waitFor(() => expect(importButton).toBeEnabled());
    if (active_stage === "reservation-ended") {
      expect(
        screen.queryByText(
          /Hold to cancel|Review renewal|Resume|Prepare another staging order/,
        ),
      ).toBeNull();
    }
    expect(calls).toEqual([]);
  },
);

it.each(["closed_direct", "closed_unverified"])(
  "can import after a decision to close without approval (%s)",
  async (state) => {
    const { calls } = openOrder({
      active_stage: "closed-unapproved",
      cloud_step: {
        ...order.cloud_step,
        state,
        publication_closure: {
          review_key: "review",
          original_evidence_digest: "previous",
          current_evidence_digest: "next",
          deployment_id: pending.deployment_id,
          observed_bundle_sha256: "serving",
          observed_healthy: true,
          observed_at: time,
          closed_at: time,
          closed_by: "operator",
        },
      },
    });
    const importButton = await screen.findByRole("button", { name: hold });
    await waitFor(() => expect(importButton).toBeEnabled());
    expect(calls).toEqual([]);
  },
);

it.each([
  { state: "intent", deployment_id: undefined, owner_operation_id: undefined },
  { state: "deployment_ready", owner_operation_id: undefined },
  { state: "operation_admitted" },
])(
  "keeps receipt import available for a failed $state dispatch",
  async (change) => {
    const { calls } = openOrder({
      cloud_step: { ...order.cloud_step, ...change },
    });
    const button = await screen.findByRole("button", { name: hold });
    await waitFor(() => expect(button).toBeEnabled());
    expect(screen.getByText(/can’t resume or be promoted/)).toBeVisible();
    expect(calls).toEqual([]);
  },
);

const failedActivation = {
  cloud_step: {
    ...order.cloud_step,
    state: "recovery_decision_required",
    verification_state: "failed",
    recovery_state: "awaiting_human_recovery",
    recovery_idempotency_key: "dm-recovery:" + id,
  },
  cloud_recovery_handoff: {
    operation_id: id,
    release_id: "order",
    deployment_id: pending.deployment_id,
    recovery_idempotency_key: "",
    state: "direct_activation",
    verification_state: "failed",
    evidence_freshness: "current",
    available: false,
    next_action: "Confirm the original bundle",
  },
};

it("can record the rental's end without claiming a failed activation is still serving", async () => {
  const { calls } = openOrder(failedActivation);
  const button = await screen.findByRole("button", { name: hold });
  await waitFor(() => expect(button).toBeEnabled());
  expect(calls).toEqual([]);
});

it.each([
  { cloud_step: { ...order.cloud_step, state: "intent" } },
  { cloud_step: { ...order.cloud_step, state: "deployment_ready" } },
  {
    cloud_step: {
      ...order.cloud_step,
      state: "operation_admitted",
      owner_operation_id: undefined,
    },
  },
  {
    ...failedActivation,
    cloud_step: {
      ...failedActivation.cloud_step,
      recovery_owner_operation_id: "in-progress",
    },
  },
])("refuses a mismatched or active dispatch %#", async (change) => {
  const { calls } = openOrder(change);
  await screen.findByText("Refresh status");
  expect(screen.queryByText(hold)).toBeNull();
  expect(calls).toEqual([]);
});

it("blocks the entire handoff on a different recovery deployment", async () => {
  const { calls } = openOrder({
    ...failedActivation,
    cloud_recovery_handoff: {
      ...failedActivation.cloud_recovery_handoff,
      deployment_id: "another",
    },
  });
  expect(
    await screen.findByText(/doesn’t match this release and profile/),
  ).toBeVisible();
  expect(screen.queryByText(hold)).toBeNull();
  expect(calls).toEqual([]);
});

it("ends a release without promotion only after importing retirement for an expired decision", async () => {
  const result = openOrder({
    status: "ambiguous",
    active_stage: "journey-decision",
    cloud_step: {
      ...order.cloud_step,
      state: "verification_passed",
      verification_state: "passed",
      target_verification_state: "inconclusive",
      target_verification_receipt: {
        binding: { deployment_id: "first" },
        receipt: { receipt_id: "journey", state: "RECEIPT_STATE_CANCELLED" },
      },
    },
  });
  const button = await screen.findByRole("button", { name: hold });
  await waitFor(() => expect(button).toBeEnabled());
  expect(
    screen.getByText(/Importing closes this release without approval/),
  ).toBeVisible();
  expect(result.calls).toEqual([]);
  fireEvent.keyDown(button, { key: "Enter" });
  await screen.findByText("Server retired", {}, { timeout: 3500 });
  expect(screen.getByText("Retired without promotion")).toBeVisible();
  expect(
    screen.queryByText(
      /Hold to import|Resume verification|Close without promotion/,
    ),
  ).toBeNull();
  expect(
    await screen.findByText("Prepare another staging order"),
  ).toBeVisible();
  expect(result.calls).toEqual([importURL]);
});
