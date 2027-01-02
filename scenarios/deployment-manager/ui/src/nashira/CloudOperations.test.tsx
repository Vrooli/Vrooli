import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { Cloud } from "./Cloud";
import { ReleaseOperationPanel } from "../features/releases/ReleaseOperationPanel";

const profile = {
  id: "lpbs",
  scenario: "landing-page-business-suite",
  name: "Website",
  version: 2,
  tiers: [4],
};
const production = {
  deployment_id: "store",
  target_id: "host:store",
  environment: "production",
  name: "Store",
  scenario_id: profile.scenario,
  status: "active",
  last_deployed_at: "2026-01-01T12:00:00Z",
};
const stage = {
  ...production,
  deployment_id: "stage",
  target_id: "machine:test",
  environment: "staging",
  name: "Testing",
};
const first = "release-op-current";
const created = "2026-01-01T12:00:00Z";
const current = {
  operation_id: first,
  release_id: "current",
  profile_id: profile.id,
  status: "ambiguous",
  created_at: created,
  updated_at: created,
  cloud_qualification_receipt_id: "journey-rehearsal",
  cloud_step: {
    operation_id: first,
    deployment_id: "store",
    owner_operation_id: "s2c-deploy",
    state: "verification_ambiguous",
    verification_receipt: {
      observed_release_digest: "running-release",
      observed_at: created,
      tls_status: "verified",
    },
    target_verification_receipt: { receipt: { receipt_id: "journey-observation" } },
  },
};
const requests: string[] = [];
const pages: unknown[] = [];
type Server = {
  inventory?: () => Response;
  history?: (older: boolean) => Response;
  read: (id: string) => Response;
  post?: (path: string) => Response | Promise<Response>;
};
function mount(server: Server, query = "") {
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const path = new URL(url, location.href).pathname;
    if (path.includes("/embedded/")) {
      const scenario = path.split("/embedded/")[1]?.split("/")[0] ?? "";
      return Response.json({ scenario, url: "https://example.invalid/app/" + scenario });
    }
    if (path.endsWith("/ListOperationsByProfile")) {
      const body: unknown = await new Response(init.body).json();
      pages.push(body);
      const older =
        !!body &&
        typeof body === "object" &&
        "pageToken" in body &&
        body.pageToken === "earlier";
      return server.history?.(older) ?? Response.json({ operationIds: [first] });
    }
    if (path.endsWith("/cloud/deployments"))
      return (
        server.inventory?.() ??
        Response.json({ scenario_id: profile.scenario, deployments: [production, stage] })
      );
    if (path.startsWith("/api/v1/release-operations/")) {
      if (init.method === "POST") {
        requests.push(path);
        return (
          server.post?.(path) ??
          Response.json({ error: "Unexpected effect" }, { status: 400 })
        );
      }
      return server.read(path.split("/").pop() ?? "");
    }
    throw new Error("Unexpected operation " + path);
  });
  renderWithProviders(<Cloud profile={profile} back={vi.fn()} />, {
    route: "/?page=cloud&profile=lpbs" + query,
  });
}
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  requests.length = 0;
  pages.length = 0;
});
async function button(name: string | RegExp) {
  const el = await screen.findByRole("button", { name });
  await waitFor(() => expect(el).toBeEnabled());
  return el;
}

it.each([
  ["waiting_input", "Scenario to Cloud needs input", "Supply the missing input under this request key."],
  ["cancelled", "Cloud operation canceled", "Check the deployment for changes before preparing another release."],
  ["failed_recovery", "Cloud recovery failed", "Inspect the target before making any changes."],
])("explains %s on both operation views without automatically replaying it", async (state, label, reason) => {
  const op = {
    ...current,
    status: state === "waiting_input" ? "ambiguous" : "failed",
    error: "Generic release failure",
    cloud_step: {
      operation_id: first, deployment_id: "store", owner_operation_id: "s2c-wait",
      request_key: "dm-cloud:" + first, state, reason,
    },
  };
  mount({ read: () => Response.json(op) });
  expect(await screen.findByText(label)).toBeVisible();
  expect(screen.getByText(reason)).toBeVisible();
  expect(screen.queryByText("Generic release failure")).toBeNull();
  expect(screen.queryByText(/Checking every 3 seconds/)).toBeNull();
  const resume = "Hold to resume this operation";
  if (state === "waiting_input") {
    expect(screen.getByText(op.cloud_step.request_key)).toBeVisible();
    await button(resume);
  } else {
    expect(screen.queryByText(resume)).toBeNull();
  }
  expect(requests).toEqual([]);
  const panel = renderWithProviders(
    <ReleaseOperationPanel operation={op} disabled={false} run={vi.fn()} observing={false} observationError={null} />,
  );
  const detail = within(panel.container);
  expect(detail.getByText(label)).toBeVisible();
  expect(detail.getByText(reason)).toBeVisible();
  expect(detail.queryByText("Generic release failure")).toBeNull();
  expect(await detail.findByRole("link", { name: /Open deployment/ })).toHaveAttribute(
    "href", "https://example.invalid/app/scenario-to-cloud/#deployments/store",
  );
  expect(requests).toEqual([]);
});

it("withholds resume when an input request has lost its owner operation", async () => {
  mount({ read: () => Response.json({
    ...current,
    cloud_step: { operation_id: first, deployment_id: "store", request_key: "dm-cloud:" + first, state: "waiting_input" },
  }) });
  await screen.findByText("Scenario to Cloud needs input");
  expect(screen.queryByText("Hold to resume this operation")).toBeNull();
  expect(requests).toEqual([]);
});

it("recovers inventory and history, pins an earlier operation without changing targets, then follows latest", async () => {
  let failed = true;
  const previous = "release-op-prior";
  const inventory = [
    production,
    { ...production, name: "Preview", deployment_id: "other", target_id: "host:preview" },
    stage,
  ];
  mount({
    inventory: () =>
      failed
        ? Response.json({ error: "offline" }, { status: 503 })
        : Response.json({ scenario_id: profile.scenario, deployments: inventory }),
    history: (older) =>
      failed
        ? Response.json({ code: "unavailable", message: "Unavailable" }, { status: 503 })
        : Response.json({
            operationIds: [older ? previous : first],
            nextPageToken: "earlier",
          }),
    read: (id) =>
      Response.json(
        id === first
          ? current
          : {
              ...current,
              operation_id: previous,
              release_id: "prior",
              status: "complete",
              cloud_step: {
                ...current.cloud_step,
                operation_id: previous,
                deployment_id: "stage",
              },
            },
      ),
  });
  await screen.findByText("Couldn’t check existing deployments");
  await screen.findByText("Couldn’t load activity");
  failed = false;
  const activity = within(screen.getByRole("complementary"));
  fireEvent.click(activity.getByRole("button", { name: "Try again" }));
  await screen.findByText("Other operations");
  expect(screen.queryByText("Resume verification")).toBeNull();
  fireEvent.click(await button("Refresh"));
  fireEvent.click(await button(/Store.*host:store/));
  await screen.findByText(/Last deployed/);
  fireEvent.click(await button("Change server"));
  fireEvent.click(await button("Staging"));
  expect(await screen.findByRole("heading", { name: "Testing" })).toBeVisible();
  expect(screen.queryByText("Resume verification")).toBeNull();
  fireEvent.click(screen.getByText("Other operations"));
  fireEvent.click(await button("Load earlier operations"));
  fireEvent.click(await button(previous));
  await screen.findByText("complete");
  expect(screen.queryByText("Load earlier operations")).toBeNull();
  expect(screen.getByRole("link", { name: "View release details" })).toHaveAttribute(
    "href",
    "/releases/prior?operation_id=" + previous,
  );
  expect(pages[pages.length - 1]).toMatchObject({
    pageToken: "earlier",
    profileId: profile.id,
  });
  fireEvent.click(await button("Follow latest"));
  await screen.findByText(/This operation belongs to/);
  fireEvent.click(await button("Production"));
  fireEvent.click(await button(/Store.*host:store/));
  expect(await button("Resume verification")).toBeEnabled();
  expect(requests).toEqual([]);
});

it("refreshes a refused verification without repeating it and follows saved status and observed journey evidence", async () => {
  let attempts = 0;
  let complete = false;
  mount({
    read: () =>
      ++attempts === 1
        ? Response.json({ error: "Unauthenticated" }, { status: 401 })
        : Response.json(
            complete
              ? {
                  ...current,
                  status: "complete",
                  cloud_step: { ...current.cloud_step, state: "verification_passed" },
                }
              : current,
          ),
    post: () => Response.json({ error: "Not allowed" }, { status: 403 }),
  });
  await screen.findByText("Couldn’t confirm operation status");
  fireEvent.click(await button("Try again"));
  fireEvent.click(await button("Resume verification"));
  await screen.findByText(/Sign in to the workspace with permission/);
  expect(attempts).toBe(3);
  complete = true;
  fireEvent.click(await button("Refresh status"));
  await screen.findByText("complete");
  expect(screen.queryByText("Resume verification")).toBeNull();
  expect(screen.queryByText(/Sign in to the workspace with permission/)).toBeNull();
  fireEvent.click(screen.getByText("Operation and evidence"));
  for (const value of [
    "journey-rehearsal",
    "journey-observation",
    "running-release",
    "s2c-deploy",
  ])
    expect(screen.getByText(value)).toBeVisible();
  expect(requests).toEqual([
    "/api/v1/release-operations/" + first + "/resume-cloud-verification",
  ]);
});

it.each(["ambiguous", "passed"])(
  "continues an interrupted publication with a %s journey without offering deployment again",
  async (journey) => {
    let complete = false;
    const operation = () => ({
      ...current,
      status: complete ? "complete" : "ambiguous",
      cloud_existing_deployment_id: "store",
      cloud_step: {
        ...current.cloud_step,
        state: complete ? "downstream_started" : "verification_passed",
        verification_state: "passed",
        target_verification_state: complete ? "passed" : journey,
      },
    });
    mount({
      read: () => Response.json(operation()),
      post: () => {
        complete = true;
        return Response.json(operation());
      },
    });
    const resume = await button(journey === "ambiguous" ? "Check saved journey" : "Resume verification");
    expect(screen.queryByText("Hold to resume this operation")).toBeNull();
    fireEvent.click(resume);
    await screen.findByText("complete");
    expect(screen.queryByText("Resume verification")).toBeNull();
    expect(requests).toEqual([
      "/api/v1/release-operations/" + first + "/resume-cloud-verification",
    ]);
  },
);

it("rechecks a pending receipt after approval lapses and keeps a passing result separate from closure", async () => {
  const operation = () => ({
    ...current,
    cloud_existing_deployment_id: "store",
    active_stage: ["reconcile", "journey-pending", "publication-decision"][requests.length],
    cloud_step: {
      ...current.cloud_step,
      state: "verification_passed",
      verification_state: "passed",
      target_verification_state: requests.length === 2 ? "passed" : "ambiguous",
    },
  });
  mount({ read: () => Response.json(operation()), post: () => Response.json(operation()) });
  fireEvent.click(await button("Check saved journey"));
  await screen.findByText("Customer journey in progress");
  expect(screen.queryByText("If the review evidence changed")).toBeNull();
  fireEvent.click(await button("Check saved journey"));
  await screen.findByText("Publication needs a decision");
  expect(screen.queryByText("Check saved journey")).toBeNull();
  expect(screen.getByText("If the review evidence changed")).toBeVisible();
  expect(screen.queryByText("Hold to resume this operation")).toBeNull();
  expect(requests).toEqual(Array(2).fill("/api/v1/release-operations/" + first + "/resume-cloud-verification"));
});

function directFailure(status: string, closed = false) {
  return {
    ...current,
    status: closed ? "failed" : status,
    active_stage: closed ? "closed-unapproved" : "orchestrate",
    cloud_existing_deployment_id: "store",
    cloud_step: {
      ...current.cloud_step,
      state: closed ? "closed_direct" : "recovery_decision_required",
      recovery_state: closed ? undefined : status === "failed" ? "awaiting_human_recovery" : "identity_unavailable",
      recovery_idempotency_key: "dm-recovery:" + first,
      target_verification_state: "failed",
      verification_state: "passed",
      publication_closure: closed ? {
        review_key: "review", deployment_id: "store",
        original_evidence_digest: "same", current_evidence_digest: "same",
        observed_bundle_sha256: "confirmed-serving-bundle", observed_healthy: true,
        observed_at: created, closed_at: created, closed_by: "Operator",
      } : undefined,
    },
    cloud_recovery_handoff: closed ? undefined : {
      operation_id: first, release_id: "current", deployment_id: "store",
      state: "direct_activation", failure_kind: "target_journey",
      current_bundle_sha256: "a".repeat(64), current_release_digest: "b".repeat(64),
      evidence_run_id: "checkout-test",
    },
  };
}

it.each(["failed", "ambiguous"])(
  "lets a decision maker close a direct activation with status %s without offering rollback",
  async (status) => {
    let closed = false;
    mount({
      read: () => Response.json(directFailure(status, closed)),
      post: () => {
        closed = true;
        return Response.json(directFailure(status, closed));
      },
    });
    const decision = within(await screen.findByRole("region", { name: "Review the serving build" }));
    expect(await decision.findByRole("link", { name: /Inspect deployment/ })).toHaveAttribute(
      "href", "https://example.invalid/app/scenario-to-cloud/#deployments/store",
    );
    expect(screen.getByText(/went live without a rollback target/)).toBeVisible();
    fireEvent.click(screen.getByText("Deployment and verification evidence"));
    expect(screen.getByText("checkout-test")).toBeVisible();
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(screen.queryByText(/Preview rollback/)).toBeNull();
    const close = await button("Hold to close without promotion");
    fireEvent.keyDown(close, { key: "Enter" });
    fireEvent.keyUp(close, { key: "Enter" });
    expect(requests).toEqual([]);
    fireEvent.keyDown(close, { key: "Enter" });
    fireEvent.click(await screen.findByText("Closure decision and serving bundle", {}, { timeout: 3500 }));
    expect(screen.getByText("confirmed-serving-bundle")).toBeVisible();
    expect(screen.queryByText("Hold to close without promotion")).toBeNull();
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(requests).toEqual(["/api/v1/release-operations/" + first + "/close-unapproved-cloud"]);
  },
);

it.each(["handoff_incomplete", "attached"])("keeps %s recovery records read-only", async (state) => {
  const op = directFailure("ambiguous");
  mount({
    read: () => Response.json({
      ...op,
      cloud_step: { ...op.cloud_step, recovery_owner_operation_id: state === "attached" ? "owner" : undefined },
      cloud_recovery_handoff: state === "attached" ? op.cloud_recovery_handoff : {
        ...op.cloud_recovery_handoff, state, recovery_idempotency_key: op.cloud_step.recovery_idempotency_key,
      },
    }),
  });
  expect(await screen.findByText("Check the deployment record")).toBeVisible();
  expect(screen.queryByText("Hold to close without promotion")).toBeNull();
  expect(screen.queryByText("Check recovery")).toBeNull();
  expect(screen.queryByText(/Preview rollback/)).toBeNull();
  expect(requests).toEqual([]);
});

it.each(["inconclusive", "not_started"])(
  "offers a human closure without claiming a failed customer journey for %s",
  async (outcome) => {
    let closed = false;
    const operation = () => ({
      ...current,
      cloud_existing_deployment_id: "store",
      status: closed ? "failed" : "ambiguous",
      active_stage: closed ? "closed-unapproved" : "journey-decision",
      cloud_step: {
        ...current.cloud_step,
        state: closed ? "closed_unverified" : "verification_passed",
        verification_state: "passed",
        target_verification_state: outcome,
        target_verification_receipt: {
          binding: { deployment_id: "store" },
          receipt: outcome === "not_started" ? undefined : {
            receipt_id: "journey-observation",
            state: "RECEIPT_STATE_FAILED",
            reason_code: "VALIDATION_REASON_CODE_DEADLINE_EXCEEDED",
          },
        },
        publication_closure: closed ? {
          review_key: "review", deployment_id: "store",
          original_evidence_digest: "same", current_evidence_digest: "same",
          observed_bundle_sha256: "confirmed-serving-bundle", observed_healthy: true,
          observed_at: created, closed_at: created, closed_by: "Operator",
        } : undefined,
      },
    });
    mount({
      read: () => Response.json(operation()),
      post: () => {
        closed = true;
        return Response.json(operation());
      },
    });
    fireEvent.click(await screen.findByText("End this release without promotion"));
    if (outcome === "inconclusive") {
      expect(screen.getByText("Deadline exceeded")).toBeVisible();
      expect(screen.queryByText("Run journey with original approval")).toBeNull();
    } else {
      expect(screen.getByText(/Test Genie received no request/)).toBeVisible();
      expect(await button("Run journey with original approval")).toBeEnabled();
    }
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(requests).toEqual([]);
    fireEvent.keyDown(await button("Hold to close without promotion"), { key: "Enter" });
    fireEvent.click(await screen.findByText("Closure decision and serving bundle", {}, { timeout: 3500 }));
    expect(screen.getByText("confirmed-serving-bundle")).toBeVisible();
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(screen.queryByText("Run journey with original approval")).toBeNull();
    expect(requests).toEqual(["/api/v1/release-operations/" + first + "/close-unapproved-cloud"]);
  },
);

it.each(["RECEIPT_STATE_RUNNING", undefined])(
  "keeps closing unavailable for pending or missing owner proof (%s)",
  async (state) => {
    mount({
      read: () => Response.json({
        ...current,
        cloud_existing_deployment_id: "store",
        cloud_step: {
          ...current.cloud_step,
          state: "verification_passed",
          verification_state: "passed",
          target_verification_state: "ambiguous",
          target_verification_receipt: {
            binding: { deployment_id: "store" },
            receipt: state ? { receipt_id: "pending", state } : undefined,
          },
        },
      }),
    });
    await button(state ? "Check saved journey" : "Resume verification");
    expect(screen.queryByText("End this release without promotion")).toBeNull();
    expect(screen.queryByText("Hold to close without promotion")).toBeNull();
    expect(requests).toEqual([]);
  },
);

it("requires a separate hold to close an unapproved publication and reloads the owner's observation", async () => {
  let closed = false;
  const operation = () => ({
    ...current,
    status: closed ? "failed" : "ambiguous",
    cloud_existing_deployment_id: "store",
    cloud_step: {
      ...current.cloud_step,
      state: closed ? "recovery_decision_required" : "verification_passed",
      verification_state: "passed",
      target_verification_state: "passed",
      recovery_state: closed ? "awaiting_human_recovery" : undefined,
      publication_closure: closed
        ? {
            review_key: "saved-review",
            deployment_id: "store",
            original_evidence_digest: "original-digest",
            current_evidence_digest: "refreshed-digest",
            observed_bundle_sha256: "confirmed-serving-bundle",
            observed_healthy: true,
            observed_at: created,
            closed_at: created,
            closed_by: "Operator",
          }
        : undefined,
    },
  });
  mount({
    read: () => Response.json(operation()),
    post: () => {
      closed = true;
      return Response.json(operation());
    },
  });
  fireEvent.click(await screen.findByText("If the review evidence changed"));
  const close = await button("Hold to close without promotion");
  fireEvent.keyDown(close, { key: "Enter" });
  fireEvent.keyUp(close, { key: "Enter" });
  expect(requests).toEqual([]);
  fireEvent.keyDown(close, { key: "Enter" });
  fireEvent.click(
    await screen.findByText("Closure decision and serving bundle", {}, { timeout: 3500 }),
  );
  for (const text of ["confirmed-serving-bundle", "original-digest", "refreshed-digest"])
    expect(screen.getByText(text)).toBeVisible();
  expect(screen.queryByText("Resume verification")).toBeNull();
  expect(screen.queryByText("Hold to close without promotion")).toBeNull();
  expect(requests).toEqual(["/api/v1/release-operations/" + first + "/close-unapproved-cloud"]);
});

it("resumes only the selected saved deployment after a hold and hides actions while the worker runs", async () => {
  let active = false;
  mount({
    read: () =>
      Response.json({
        ...current,
        status: active ? "running" : "failed",
        error: active ? undefined : "Awaiting recheck",
        active_stage: "deployment_ready",
        cloud_step: { ...current.cloud_step, state: "deployment_ready" },
      }),
    post: () => {
      active = true;
      return Response.json(current);
    },
  });
  const resume = await button("Hold to resume this operation");
  fireEvent.keyDown(resume, { key: "Enter" });
  fireEvent.blur(resume);
  expect(requests).toEqual([]);
  fireEvent.keyDown(resume, { key: "Enter" });
  expect(
    await screen.findByText(/Checking every 3 seconds/, {}, { timeout: 3500 }),
  ).toBeVisible();
  expect(requests).toEqual(["/api/v1/release-operations/" + first + "/resume-cloud"]);
  expect(screen.queryByText("Hold to resume this operation")).toBeNull();
  expect(screen.queryByText("Awaiting recheck")).toBeNull();
});

it("requires an acquisition receipt and displays the owner’s refusal without allowing duplicate retirement", async () => {
  const server = {
    ...current,
    status: "complete",
    cloud_step: { ...current.cloud_step, state: "verification_passed" },
    cloud_compute_manager_instance_id: "vm-23",
    cloud_acquire_compute: true,
    cloud_acquire_region: "fsn1",
  };
  let acquired = false,
    quote = false,
    refused = false;
  mount({
    read: () =>
      Response.json({
        ...server,
        cloud_acquire_receipt: acquired
          ? { instance_id: "vm-23", persisted_at: created }
          : undefined,
        cloud_lease_renewal_receipt: quote
          ? { state: "pending", reason: "Quote requested" }
          : undefined,
        cloud_teardown_receipt: refused
          ? { state: "refused", reason: "Server still running" }
          : undefined,
      }),
    post: (path) => {
      quote ||= path.endsWith("/request-cloud-lease-renewal");
      refused ||= path.endsWith("/request-cloud-teardown");
      return Response.json(current);
    },
  });
  fireEvent.click(await screen.findByText("Server and lease"));
  expect(screen.queryByText("Review renewal")).toBeNull();
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
  acquired = true;
  fireEvent.click(await button("Refresh status"));
  fireEvent.click(await button("Review renewal"));
  expect(await screen.findByText(/Quote requested/)).toBeVisible();
  const retire = await button("Hold to request retirement");
  fireEvent.click(retire);
  expect(requests).toHaveLength(1);
  fireEvent.keyDown(retire, { key: " " });
  expect(
    await screen.findByText(/Server still running/, {}, { timeout: 3500 }),
  ).toBeVisible();
  expect(screen.queryByText("Hold to request retirement")).toBeNull();
  expect(requests).toEqual([
    "/api/v1/release-operations/" + first + "/request-cloud-lease-renewal",
    "/api/v1/release-operations/" + first + "/request-cloud-teardown",
  ]);
});

it("requires the operator to clear a stale target before activating a replacement", async () => {
  mount(
    { read: () => Response.json(current) },
    "&environment=production&deployment=removed",
  );
  await screen.findByText(/no longer matches/);
  expect(screen.queryByText("Resume verification")).toBeNull();
  fireEvent.click(await button("Show available targets"));
  expect(await screen.findByRole("heading", { name: "Testing" })).toBeVisible();
  expect(screen.queryByText("Resume verification")).toBeNull();
  fireEvent.click(await button(/Select Store|Select store/));
  expect(await button("Resume verification")).toBeEnabled();
  expect(requests).toHaveLength(0);
});
