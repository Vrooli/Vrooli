import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import operation from "../../../api/releases/testdata/cloud_recovery_operation.json";
import { Cloud } from "./Cloud";
import {
  getCandidatePreparationContext,
  getReleaseOperation,
  listCloudDeployments,
  reconcileCloudRecovery,
  startRelease,
} from "../lib/api";
import { useSearchParams } from "react-router-dom";
import * as profilesApi from "../api/profiles";
import { operatorApi } from "../api/operator";

vi.mock("../api/operator", () => ({
  operatorApi: { operationIndex: vi.fn(), prepareCloudDestination: vi.fn() },
}));
vi.mock("../lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../lib/api")>();
  return {
    ...actual,
    getCandidatePreparationContext: vi.fn(),
    listCloudDeployments: vi.fn(),
    getReleaseOperation: vi.fn(),
    reconcileCloudRecovery: vi.fn(),
    startRelease: vi.fn(),
  };
});

const staging = {
  id: "web-console/staging",
  scenario: "web-console",
  name: "Web Console",
  tiers: [4],
  version: 1,
};
const lpbs = {
  id: "lpbs-prod",
  scenario: "landing-page-business-suite",
  name: "Landing Page Business Suite",
  tiers: [4],
  version: 1,
};
const target = {
  deployment_id: operation.cloud_step.deployment_id,
  scenario_id: staging.scenario,
  target_id: "machine:b",
  environment: "staging",
  status: "active",
  domain: "shop.example",
};
const opId = operation.operation_id;
const recoveryKey = operation.cloud_recovery_handoff.recovery_idempotency_key;
function ready() {
  listOperations([opId]);
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: staging.scenario,
    deployments: [target],
  });
  vi.mocked(getReleaseOperation).mockResolvedValue(operation);
}
function open(profile = staging, query = "") {
  renderWithProviders(<Cloud profile={profile} back={vi.fn()} />, {
    route:
      "/?page=cloud&app=" +
      profile.scenario +
      "&profile=" +
      encodeURIComponent(profile.id) +
      query,
  });
}
function listOperations(operationIds: string[]) {
  vi.mocked(operatorApi.operationIndex).mockResolvedValue({
    $typeName:
      "vrooli.deployment_manager.v1.releases.ListReleaseOperationsByProfileResponse",
    operationIds,
    nextPageToken: "",
  });
}
describe("Cloud deployment", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        const scenario = input.split("/embedded/")[1]?.split("/")[0] ?? "";
        return Response.json({
          scenario,
          url: "http://127.0.0.1:18888/app/" + scenario + "/",
        });
      }),
    );
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: staging.scenario,
      deployments: [],
    });
    listOperations([]);
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });
  it("opens the staging profile with only the existing deployment, even after a lost setup reply", async () => {
    const generic = { ...staging, id: "profile-web-console-cloud" };
    const preset = vi
      .spyOn(profilesApi, "openPreset")
      .mockRejectedValueOnce(new Error("Reply lost"))
      .mockResolvedValue(staging);
    const other = {
      ...target,
      deployment_id: "other",
      target_id: "machine:c",
      domain: "other.example",
    };
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: staging.scenario,
      deployments: [other, target],
    });
    function Route() {
      const [params] = useSearchParams();
      const profile = params.get("profile") === staging.id ? staging : generic;
      return (
        <>
          <output data-testid="route">{params.toString()}</output>
          <Cloud profile={profile} back={vi.fn()} />
        </>
      );
    }
    renderWithProviders(<Route />, {
      route:
        "/?page=cloud&profile=" +
        generic.id +
        "&deployment=" +
        encodeURIComponent(target.deployment_id) +
        "&cloud_revision=old&cloud_version=old",
    });
    fireEvent.click(
      await screen.findByRole("button", { name: "Open staging profile" }),
    );
    expect(await screen.findByText("Couldn’t open staging")).toBeVisible();
    expect(screen.queryByText("Prepare an update")).toBeNull();
    expect(getCandidatePreparationContext).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /try again|retry/i }));
    expect(await screen.findByText("Prepare an update")).toBeVisible();
    expect(screen.getByText("shop.example")).toBeVisible();
    expect(
      Object.fromEntries(
        new URLSearchParams(screen.getByTestId("route").textContent || ""),
      ),
    ).toEqual({
      page: "cloud",
      app: staging.scenario,
      profile: staging.id,
      environment: "staging",
      deployment: target.deployment_id,
    });
    expect(preset).toHaveBeenCalledTimes(2);
    expect(preset).toHaveBeenCalledWith(
      staging.scenario,
      "Web Console staging",
      staging.id,
    );
    expect(startRelease).not.toHaveBeenCalled();
    preset.mockRestore();
  });
  it("offers a provider handoff and keeps staging read-only while the signer is unavailable", async () => {
    vi.mocked(getCandidatePreparationContext).mockRejectedValue(
      new Error("profile has no current enabled Linux signing identity"),
    );
    open();
    expect(
      await screen.findByRole("link", { name: /Connect a provider/ }),
    ).toHaveAttribute(
      "href",
      "http://127.0.0.1:18888/app/compute-manager/accounts",
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Prepare staging" }),
    );
    expect(
      await screen.findByRole("link", { name: /Set up Linux signing/ }),
    ).toHaveAttribute(
      "href",
      "http://127.0.0.1:18888/app/scenario-to-desktop/?view=signing&scenario=web-console",
    );
    expect(operatorApi.prepareCloudDestination).not.toHaveBeenCalled();
    expect(startRelease).not.toHaveBeenCalled();
  });
  it("keeps signer access failures distinct from missing keys", async () => {
    vi.mocked(getCandidatePreparationContext).mockRejectedValue(
      new Error("Access denied"),
    );
    open();
    fireEvent.click(
      await screen.findByRole("button", { name: "Prepare staging" }),
    );
    expect(await screen.findByText("Access denied")).toBeVisible();
    expect(
      screen.queryByRole("link", { name: /Set up Linux signing/ }),
    ).toBeNull();
    expect(operatorApi.prepareCloudDestination).not.toHaveBeenCalled();
  });
  it("leaves ordinary first deployments with the compute and deployment owners", async () => {
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: lpbs.scenario,
      deployments: [],
    });
    open(lpbs);
    expect(
      await screen.findByText("Connect a production server"),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("link", { name: /Choose a server/ }),
    ).toHaveAttribute(
      "href",
      "http://127.0.0.1:18888/app/compute-manager/get-more",
    );
    expect(
      await screen.findByRole("link", { name: /Set up the first deployment/ }),
    ).toHaveAttribute(
      "href",
      "http://127.0.0.1:18888/app/scenario-to-cloud/#wizard",
    );
    expect(screen.queryByText("Prepare staging")).toBeNull();
  });
  it("hands off only the exact dry run after independent confirmation, then checks the same key", async () => {
    ready();
    vi.mocked(reconcileCloudRecovery).mockResolvedValue(operation);
    open();
    expect(await screen.findByText(recoveryKey)).toBeInTheDocument();
    expect(screen.queryByText("Prepare staging")).toBeNull();
    expect(
      screen.getByRole("link", { name: "View release details" }),
    ).toHaveAttribute("href", "/releases/rel-handoff?operation_id=" + opId);
    expect(
      await screen.findByRole("link", { name: /Inspect failed deployment/ }),
    ).toHaveAttribute(
      "href",
      "http://127.0.0.1:18888/app/scenario-to-cloud/#deployments/dep-handoff",
    );
    expect(
      screen.queryByText(/scenario-to-cloud deployment rollback/),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole("checkbox", { name: /independently verified/ }),
    );
    expect(
      screen.queryByText(/scenario-to-cloud deployment rollback/),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole("checkbox", { name: /checked the deployment again/ }),
    );
    const command = screen.getByText(
      /scenario-to-cloud deployment rollback/,
    ).textContent;
    expect(command).toBe(
      "scenario-to-cloud deployment rollback --dry-run --deployment 'dep-handoff' --request-key '" +
        recoveryKey +
        "' --review-ref 'review-current' --release-digest 'sha256:" +
        "b".repeat(64) +
        "' --expected-bundle-sha256 '" +
        "e".repeat(64) +
        "' --data-compatibility compatible --json",
    );
    expect(
      screen.getByRole("button", { name: "Copy rollback preview" }),
    ).toBeVisible();
    expect(reconcileCloudRecovery).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Check recovery" }));
    await waitFor(() =>
      expect(reconcileCloudRecovery).toHaveBeenCalledWith(opId),
    );
    expect(startRelease).not.toHaveBeenCalled();
  });
  it.each([
    ["pinned", "production", "&operation_id=" + opId],
    ["latest", "staging", ""],
  ])(
    "keeps %s activity read-only until its exact deployment and environment are selected",
    async (_, environment, pin) => {
      const other = {
        ...target,
        scenario_id: lpbs.scenario,
        deployment_id: "other",
        domain: "other.example",
        target_id: "machine:a",
        environment: "production",
      };
      vi.mocked(listCloudDeployments).mockResolvedValue({
        scenario_id: lpbs.scenario,
        deployments: [
          other,
          { ...target, scenario_id: lpbs.scenario, environment },
        ],
      });
      listOperations(pin ? ["newer"] : [opId]);
      vi.mocked(getReleaseOperation).mockResolvedValue({
        ...operation,
        profile_id: lpbs.id,
        cloud_compute_manager_instance_id: "server",
        cloud_acquire_receipt: {
          instance_id: "server",
          persisted_at: operation.created_at,
        },
      });
      open(lpbs, "&deployment=other" + pin);
      expect(
        await screen.findByText(/This operation belongs to/),
      ).toHaveTextContent("shop.example in " + environment);
      expect(screen.queryByText(recoveryKey)).toBeNull();
      expect(screen.queryByText("Check recovery")).toBeNull();
      expect(screen.queryByText("Review renewal")).toBeNull();
      expect(screen.queryByText("Hold to request retirement")).toBeNull();
      fireEvent.click(
        screen.getByRole("button", { name: /Select shop.example/ }),
      );
      expect(await screen.findByText(recoveryKey)).toBeInTheDocument();
      expect(
        screen.getByRole("heading", { name: "shop.example" }),
      ).toBeVisible();
      expect(screen.getByText("Check recovery")).toBeEnabled();
      expect(screen.getByText("Review renewal")).toBeInTheDocument();
      expect(getReleaseOperation).not.toHaveBeenCalledWith("newer");
      expect(reconcileCloudRecovery).not.toHaveBeenCalled();
    },
  );
  it.each(["verification_ambiguous", "intent"])(
    "gates %s until the saved target can be matched",
    async (state) => {
      listOperations([opId]);
      vi.mocked(getReleaseOperation).mockResolvedValue({
        ...operation,
        cloud_recovery_handoff: undefined,
        cloud_step: {
          operation_id: opId,
          state,
          deployment_id: state === "intent" ? undefined : target.deployment_id,
        },
      });
      open();
      expect(
        await screen.findByText(/This operation belongs to/),
      ).toBeVisible();
      expect(screen.queryByText("Resume verification")).toBeNull();
      expect(screen.queryByText("Hold to resume this operation")).toBeNull();
      vi.mocked(listCloudDeployments).mockResolvedValue({
        scenario_id: staging.scenario,
        deployments: [target],
      });
      fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
      expect(
        await screen.findByText(
          state === "intent"
            ? "Hold to resume this operation"
            : "Resume verification",
        ),
      ).toBeVisible();
    },
  );
  it.each(["retained", "empty", "other server", "new order", "pinned order"])(
    "keeps the original staging order reachable after updates (%s)",
    async (state) => {
      const current = "new-update";
      const old = { ...target, status: "deployed", retired_by_operation_id: opId };
      listOperations([current]);
      vi.mocked(listCloudDeployments).mockResolvedValue({
        scenario_id: staging.scenario,
        deployments: state === "empty" ? [] : state === "other server"
          ? [old, { ...target, deployment_id: "live", target_id: "machine:other" }]
          : [old],
        staging_order_id: state === "new order" ? "next" : opId,
        staging_order_retired: state !== "new order",
      });
      vi.mocked(getReleaseOperation).mockImplementation(async (id) => ({
        ...operation,
        operation_id: id,
        status: "complete",
        active_stage: "complete",
        cloud_existing_deployment_id: id === opId ? undefined : target.deployment_id,
        cloud_acquire_compute: id === opId,
        cloud_compute_manager_instance_id: id === opId ? "server" : undefined,
        cloud_acquire_receipt: id === opId ? { instance_id: "server", persisted_at: operation.updated_at } : undefined,
        cloud_teardown_receipt: id === opId ? { state: "released", reason: "recorded", persisted_at: operation.updated_at } : undefined,
        cloud_step: { ...operation.cloud_step, operation_id: id, state: "complete", recovery_state: undefined },
        cloud_recovery_handoff: undefined,
      }));
      open(staging, state === "pinned order" || state === "new order" ? "&operation_id=" + opId : "");
      await screen.findByText(/Updated /);
      expect(screen.queryByText("Prepare an update")).toBeNull();
      if (state === "other server" || state === "new order") {
        expect(screen.queryByText("Prepare another staging order")).toBeNull();
      } else {
        fireEvent.click(await screen.findByText("Prepare another staging order"));
        expect(await screen.findByText("Prepare staging")).toBeVisible();
      }
      if (state === "retained") {
        fireEvent.click(screen.getByText("View retirement receipt"));
        await waitFor(() => expect(getReleaseOperation).toHaveBeenCalledWith(opId));
      }
      expect(startRelease).not.toHaveBeenCalled();
      expect(operatorApi.prepareCloudDestination).not.toHaveBeenCalled();
    },
  );
  it("trusts current inventory when a machine has a different rental", async () => {
    listOperations([opId]);
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: staging.scenario,
      deployments: [target],
      staging_order_id: opId,
      staging_order_retired: true,
    });
    vi.mocked(getReleaseOperation).mockResolvedValue({
      ...operation, status: "complete", active_stage: "complete",
      cloud_existing_deployment_id: undefined, cloud_acquire_compute: true,
      cloud_target_id: target.target_id, cloud_compute_manager_instance_id: "old",
      cloud_acquire_receipt: { instance_id: "old", persisted_at: operation.created_at },
      cloud_teardown_receipt: { state: "released", reason: "recorded", persisted_at: operation.updated_at },
      cloud_recovery_handoff: undefined,
    });
    open();
    await screen.findByText(/Updated /);
    expect(await screen.findByText("Prepare an update")).toBeVisible();
    expect(screen.queryByText("Prepare another staging order")).toBeNull();
  });
  it.each(["acquire-unsent", "acquire-blocked", "acquire-reconcile"])(
    "offers a replacement only for a confirmed unsent order (%s)",
    async (active_stage) => {
      listOperations([opId]);
      vi.mocked(getReleaseOperation).mockResolvedValue({
        ...operation,
        status: active_stage==="acquire-reconcile" ? "ambiguous" : "failed",
        active_stage,
        cloud_acquire_compute: true,
        cloud_compute_manager_instance_id: undefined,
        cloud_acquire_receipt: undefined,
        cloud_recovery_handoff: undefined,
        cloud_step: undefined,
        cloud_existing_deployment_id: undefined,
      });
      open();
      await screen.findByText(/Updated /);
      if (active_stage==="acquire-unsent") {
        expect(await screen.findByText("Hold to retry this server order")).toBeVisible();
        fireEvent.click(screen.getByText("Prepare a different build"));
        expect(await screen.findByText("Prepare staging")).toBeVisible();
      } else {
        expect(screen.queryByText("Hold to retry this server order")).toBeNull();
        expect(screen.queryByText("Prepare a different build")).toBeNull();
      }
      expect(startRelease).not.toHaveBeenCalled();
    },
  );
  it.each(["refused", "released", "pending", "unconfirmed"])(
    "uses recorded server outcomes to gate the next build (%s)",
    async (state) => {
      listOperations([opId]);
      const refusal = state === "refused";
      vi.mocked(getReleaseOperation).mockResolvedValue({
        ...operation,
        status: refusal ? "failed" : "complete",
        active_stage: refusal ? "acquire-refused" : "complete",
        cloud_acquire_compute: true,
        cloud_compute_manager_instance_id: refusal ? undefined : "server",
        cloud_acquire_receipt: refusal ? undefined : {instance_id: "server", persisted_at:"2026-12-01T12:00:00Z"},
        cloud_teardown_receipt: refusal || state==="unconfirmed" ? undefined : {state,reason:"recorded",persisted_at:"2026-12-01T12:00:00Z"},
        cloud_step: refusal ? undefined : operation.cloud_step,
        cloud_existing_deployment_id: undefined,
        cloud_recovery_handoff: undefined,
      });
      open();
      await screen.findByText(/Updated /);
      if(refusal || state==="released"){
        fireEvent.click(await screen.findByText("Prepare another staging order"));
        expect(await screen.findByText("Prepare staging")).toBeVisible();
      }else{
        expect(screen.queryByText("Prepare another staging order")).toBeNull();
      }
      expect(startRelease).not.toHaveBeenCalled();
    },
  );
  it("preserves interrupted enrollment before the first deployment exists", async () => {
    listOperations([opId]);
    vi.mocked(getReleaseOperation).mockResolvedValue({
      ...operation,
      status: "ambiguous",
      active_stage: "awaiting_enrollment",
      cloud_acquire_compute: true,
      cloud_recovery_handoff: undefined,
      cloud_step: undefined,
      cloud_existing_deployment_id: undefined,
    });
    open();
    expect(
      await screen.findByText("Hold to resume this operation"),
    ).toBeVisible();
    expect(screen.queryByText("Prepare staging")).toBeNull();
  });
  it("hides a preview for an unbound or malformed review", async () => {
    ready();
    vi.mocked(getReleaseOperation).mockResolvedValue({
      ...operation,
      cloud_recovery_handoff: {
        ...operation.cloud_recovery_handoff,
        review_ref: "invalid ' review",
      },
    });
    open();
    expect(
      await screen.findByText(/Rollback preview unavailable/),
    ).toBeVisible();
    expect(
      screen.queryByRole("checkbox", { name: /independently verified/ }),
    ).toBeNull();
    expect(screen.getByText(recoveryKey)).toBeVisible();
  });
  it("refuses a recovery key from another operation", async () => {
    ready();
    vi.mocked(getReleaseOperation).mockResolvedValue({
      ...operation,
      cloud_recovery_handoff: {
        ...operation.cloud_recovery_handoff,
        recovery_idempotency_key: "dm-recovery:someone-else",
      },
    });
    open();
    expect(
      await screen.findByText(/saved recovery key doesn’t match/),
    ).toBeVisible();
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(screen.queryByText("dm-recovery:someone-else")).toBeNull();
  });
  it("does not offer recovery or a new order for a mismatched operation", async () => {
    vi.mocked(getReleaseOperation).mockResolvedValue({
      ...operation,
      profile_id: lpbs.id,
    });
    open(staging, "&operation_id=" + opId);
    expect(
      await screen.findByText("Couldn’t confirm operation status"),
    ).toBeInTheDocument();
    expect(screen.queryByText(recoveryKey)).toBeNull();
    expect(screen.queryByText("Check recovery")).toBeNull();
    expect(screen.queryByText("Prepare staging")).toBeNull();
  });
  it("requires a new choice when an automatically selected deployment is replaced on refresh", async () => {
    const replacement = {
      ...target,
      deployment_id: "replacement",
      domain: "replacement.example",
      target_id: "machine:z",
    };
    vi.mocked(listCloudDeployments)
      .mockResolvedValueOnce({
        scenario_id: staging.scenario,
        deployments: [target],
      })
      .mockResolvedValue({
        scenario_id: staging.scenario,
        deployments: [replacement],
      });
    open();
    expect(await screen.findByText(target.domain)).toBeVisible();
    const refresh = screen.getByRole("button", { name: "Refresh" });
    await waitFor(() => expect(refresh).toBeEnabled());
    fireEvent.click(refresh);
    expect(await screen.findByText(/no longer matches the app/)).toBeVisible();
    expect(screen.queryByText("Prepare an update")).toBeNull();
    expect(screen.queryByText("Prepare staging")).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "Show available targets" }),
    );
    expect(await screen.findByText(replacement.domain)).toBeVisible();
    expect(getCandidatePreparationContext).not.toHaveBeenCalled();
    expect(startRelease).not.toHaveBeenCalled();
  });
  it("refuses a stale target instead of silently switching to the only deployment", async () => {
    vi.mocked(listCloudDeployments).mockResolvedValue({
      scenario_id: lpbs.scenario,
      deployments: [
        {
          scenario_id: lpbs.scenario,
          deployment_id: "different",
          target_id: "machine:other",
          environment: "production",
          status: "active",
        },
      ],
    });
    open(lpbs, "&deployment=gone");
    expect(
      await screen.findByText(/no longer matches the app/),
    ).toBeInTheDocument();
    expect(screen.queryByText("Prepare an update")).toBeNull();
  });
});
