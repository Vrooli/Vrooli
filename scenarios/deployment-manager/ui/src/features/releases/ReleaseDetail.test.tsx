import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { ReleaseDetail } from "./ReleaseDetail";
import * as api from "../../lib/api";

vi.mock("../../lib/api");

describe("ReleaseDetail", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.listCloudDeployments).mockResolvedValue({ scenario_id: "landing-page-business-suite", deployments: [] });
    vi.mocked(api.getProfile).mockImplementation(async (id) => ({
      id, name: "Website", scenario: "landing-page-business-suite", tiers: [], version: 1,
    }));
    vi.mocked(api.getCandidatePreparationContext).mockImplementation(async (id) => ({
      profile_id: id, scenario: "landing-page-business-suite", profile_version: 1,
      profile_revision: "deployment-manager-profile:" + id + ":v1",
      policy_version: 3, policy_digest: "sha256:policy", linux_signer_ref: "gpg:current",
    }));
    vi.mocked(api.listCloudCandidateReleases).mockImplementation(async (source_commit) => ({
      source_commit, source_dirty: false, candidates: [],
    }));
    window.history.pushState({}, "", "/releases/release-1");
  });

  afterEach(() => cleanup());

  it("shows one reviewable workspace for identity, execution, and receipts", async () => {
    vi.mocked(api.getRelease).mockResolvedValue({
      id: "release-1", profile_id: "p1", deployment_id: "cloud-deployment-1", git_commit_hash: "commit-1", artifact_digest: "artifact-manifest-1",
      candidate_id: "candidate-1", destination_revision_id: "destination-1", readiness_review_key: "review-1",
      authorization_epoch: 4, release_version: "1.2.0", channel: "stable", status: "published",
      created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:01:00Z",
      candidate: { candidate_id: "candidate-1", source_revision: "commit-1", profile_revision: "profile-1", dependency_lock_digest: "lock-1", policy_digest: "policy-1", artifacts: [{ target: { id: "linux-x64", platform: "linux", os: "linux", architecture: "amd64", format: "appimage" }, immutable_ref: "lpbs://linux-x64/1", digest: "sha512:linux", size_bytes: 10, signature_digest: "sha256:sig", signer_ref: "release-authority" }] },
      destination_revision: { destination_revision_id: "destination-1", kind: "lpbs", destination_id: "staging", configuration_digest: "config-1", channel: "stable" },
      review_binding: { review_id: "review-1", candidate_id: "candidate-1", destination_revision_id: "destination-1", targets: ["linux-x64"], channel: "stable", evidence_set_digest: "evidence-1", policy_digest: "policy-1", authorization_epoch: 4 },
      publication_receipts: [{ candidate_id: "candidate-1", destination_revision_id: "destination-1", target_id: "linux-x64", artifact_digest: "sha512:linux", destination_object: "lpbs://staging/stable/linux-x64/1", producer: "lpbs", external_receipt: "upload-1", outcome: "verified", observed_at: "2026-09-08T12:01:00Z" }],
      recovery_receipts: [{ release_id: "release-1", candidate_id: "candidate-1", destination_revision_id: "destination-1", deployment_id: "cloud-deployment-1", action: "halt", outcome: "halted", health: "stopped", external_receipt: "recovery-1", observed_at: "2026-09-08T12:02:00Z", dry_run: false }],
      platforms: [{ release_id: "release-1", platform: "linux-x64", status: "published" }],
    });
    vi.mocked(api.getReleaseDossier).mockResolvedValue({
      schema_version: 1, generated_at: "2026-09-08T12:03:00Z",
      release: {} as api.Release,
      health: { release_id: "release-1", status: "healthy", observed_at: "2026-09-08T12:03:00Z", publication_verified: true, client_updates_healthy: true, alerts: [], known_durations_millis: {}, supported_controls: ["halt"], unsupported_controls: ["cohort_rollout"] },
      missing_proof: [],
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValue({
      operation_id: "operation-1", release_id: "release-1", profile_id: "p1", idempotency_key: "release-1-stable",
      status: "publishing", active_stage: "publish_lpbs", created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:01:00Z",
      cloud_compute_manager_instance_id: "cm-instance-1",
      cloud_step: {
        deployment_id: "cloud-deployment-1",
        verification_state: "passed",
        target_verification_state: "passed",
        target_verification_attempted_at: "2026-09-08T12:02:30Z",
        target_verification_receipt: {
          binding: { deployment_id: "cloud-deployment-1", target_key: "linux-x64", https_origin: "https://shop.example", expected_s2c_release_digest: "release-digest", expected_deployed_bundle_sha256: "bundle-sha" },
          receipt: { receipt_id: "tg-receipt-1", state: "RECEIPT_STATE_SUCCEEDED", produced_evidence_set: { run_id: "tg-run-1", catalog_digest: "tg-catalog-1", artifacts: [{ artifact_id: "target-journey.json", kind: "journey-observation", checksum: "journey-sha", size_bytes: 512 }] } },
        },
        recovery_state: "rolled_back_verified",
        recovery_release_digest: "sha256:last-good",
        recovery_reason: "Recovered journeys passed.",
        recovery_target_verification_state: "passed",
        recovery_target_verification_key: "dm-cloud-recovery-target-verification:operation-1:s2c-recovery-1",
        recovery_target_verification_request_digest: "sha256:recovery-request",
        recovery_target_verification_attempted_at: "2026-09-08T12:04:30Z",
        recovery_target_verification_receipt: {
          binding: { deployment_id: "cloud-deployment-1", target_key: "linux-x64", https_origin: "https://shop.example", expected_s2c_release_digest: "sha256:last-good", expected_deployed_bundle_sha256: "recovered-bundle" },
          receipt: { receipt_id: "tg-recovery-receipt-1", state: "RECEIPT_STATE_SUCCEEDED", produced_evidence_set: { run_id: "tg-recovery-run-1", catalog_digest: "tg-recovery-catalog-1", artifacts: [{ artifact_id: "recovered-journey.json", kind: "journey-observation", checksum: "recovered-sha", size_bytes: 768 }] } },
        },
      },
      cloud_recovery_handoff: {
        operation_id: "operation-1", release_id: "release-1", deployment_id: "cloud-deployment-1",
        recovery_idempotency_key: "dm-recovery:operation-1", state: "awaiting_human_decision",
        failure_kind: "target_journey", candidate_id: "candidate-failed", evidence_run_id: "tg-failed-run-1",
        current_release_digest: "sha256:failed", last_good_release_digest: "sha256:last-good",
        verification_state: "failed", verification_reason: "release_mismatch", evidence_sha256: "sha256:evidence",
        evidence_observed_at: "2026-09-08T12:02:00Z", evidence_freshness: "fresh", available: false,
        next_action: "Review this exact operation in Scenario-to-Cloud.", blocked_reason: "S2C start remains human-only.",
      },
    });

    renderWithProviders(<MemoryRouter initialEntries={["/releases/release-1?operation_id=operation-1"]}><Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes></MemoryRouter>, { withoutRouter: true });
    expect(await screen.findByTestId("release-detail")).toBeInTheDocument();
    expect(screen.getByText("Release identity")).toBeInTheDocument();
    expect(screen.getByText("Candidate evidence")).toBeInTheDocument();
    expect(screen.getByText("Current release standing")).toBeInTheDocument();
    expect(screen.getByText("Health: healthy")).toBeInTheDocument();
    expect(screen.getByText("External effect receipts")).toBeInTheDocument();
    expect(screen.getByText("Release operation")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Target journey verification" })).toBeInTheDocument();
    expect(screen.getAllByText("https://shop.example")).toHaveLength(2);
    expect(screen.getByText("tg-run-1")).toBeInTheDocument();
    expect(screen.getByText("target-journey.json")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Recovered target journey verification" })).toBeInTheDocument();
    expect(screen.getByText("rolled_back_verified")).toBeInTheDocument();
    expect(screen.getByText("tg-recovery-run-1")).toBeInTheDocument();
    expect(screen.getByText("recovered-journey.json")).toBeInTheDocument();
    expect(screen.getByText("publishing")).toBeInTheDocument();
    expect(screen.getByText("publish_lpbs")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Failed verification recovery handoff" })).toBeInTheDocument();
    expect(screen.getByText("candidate-failed")).toBeInTheDocument();
    expect(screen.getByText("tg-failed-run-1")).toBeInTheDocument();
    expect(screen.getAllByText("sha256:last-good")).toHaveLength(2);
    expect(screen.getByText(/S2C start remains human-only/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Prepare renewal review" })).toBeInTheDocument();
    expect(screen.getByText(/Renewal cost is unavailable until Compute Manager supplies a fresh incremental quote and cap/)).toBeInTheDocument();
    expect(screen.getAllByText("cloud-deployment-1").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("lpbs://staging/stable/linux-x64/1")).toBeInTheDocument();
    expect(screen.getByText("halt · owner recovery")).toBeInTheDocument();
    expect(screen.getByText("release-authority")).toBeInTheDocument();
    expect(api.getRelease).toHaveBeenCalledWith("release-1");
    expect(api.getReleaseOperation).toHaveBeenCalledWith("operation-1");
    expect(screen.getByRole("button", { name: "Resume read-only cloud verification" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reconcile owner recovery" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Resume read-only cloud verification" }));
    await waitFor(() => expect(api.resumeCloudVerification).toHaveBeenCalledWith("operation-1"));
    fireEvent.click(screen.getByRole("button", { name: "Reconcile owner recovery" }));
    await waitFor(() => expect(api.reconcileCloudRecovery).toHaveBeenCalledWith("operation-1"));
    expect(api.startRelease).not.toHaveBeenCalled();
  });

  it("shows explicit incomplete-state guidance when durable evidence is missing", async () => {
    vi.mocked(api.getRelease).mockResolvedValue({
      id: "release-incomplete",
      profile_id: "profile-1",
      git_commit_hash: "commit-incomplete",
      release_version: "2.0.0",
      channel: "beta",
      status: "failed",
      created_at: "2026-09-09T12:00:00Z",
      updated_at: "2026-09-09T12:00:00Z",
      candidate: {
        source_revision: "commit-incomplete",
        profile_revision: "profile-revision-1",
        dependency_lock_digest: "lock-incomplete",
        policy_digest: "policy-incomplete",
        artifacts: [],
      },
    });
    vi.mocked(api.getReleaseDossier).mockRejectedValue(new Error("dossier unavailable"));

    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-incomplete"]}>
        <Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );

    expect(await screen.findByTestId("release-detail")).toBeInTheDocument();
    expect(screen.getByText("Candidate evidence")).toBeInTheDocument();
    expect(screen.getByText("Current release standing")).toBeInTheDocument();
    expect(screen.getByText(/Canonical health is unavailable/)).toBeInTheDocument();
    expect(screen.getByText("No external effect receipt has been recorded.")).toBeInTheDocument();
    expect(screen.getByText("Destination kind:")).toBeInTheDocument();
    expect(screen.getByText("No platform execution rows.")).toBeInTheDocument();
  });

  it("hides reconnect actions when the URL operation belongs to another release", async () => {
    vi.mocked(api.getRelease).mockResolvedValue({
      id: "release-2", profile_id: "p2", git_commit_hash: "commit-2", release_version: "2.0.0", channel: "stable", status: "failed",
      created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:00:00Z",
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValue({
      operation_id: "operation-1", release_id: "release-1", profile_id: "p1", status: "failed",
      created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:00:00Z",
    });
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-2?operation_id=operation-1"]}>
        <Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByRole("alert")).toHaveTextContent("belongs to a different release");
    expect(screen.queryByRole("button", { name: "Resume read-only cloud verification" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reconcile owner recovery" })).not.toBeInTheDocument();
  });

  it("shows the settled owner receipt after recovery reconciliation", async () => {
    const release: api.Release = {
      id: "release-1", profile_id: "p1", deployment_id: "dep-1", git_commit_hash: "commit-1", release_version: "1.0.0", channel: "stable", status: "failed",
      created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:01:00Z",
    };
    const operation: api.ReleaseOperation = {
      operation_id: "operation-1", release_id: "release-1", profile_id: "p1", status: "failed",
      created_at: "2026-09-08T12:00:00Z", updated_at: "2026-09-08T12:01:00Z",
      cloud_recovery_handoff: {
        operation_id: "operation-1", release_id: "release-1", deployment_id: "dep-1", recovery_idempotency_key: "dm-recovery:operation-1",
        state: "awaiting_human_decision", verification_state: "failed", evidence_freshness: "fresh", available: false,
        next_action: "Review this exact operation in Scenario-to-Cloud.",
      },
    };
    vi.mocked(api.getRelease).mockResolvedValueOnce(release).mockResolvedValueOnce({
      ...release,
      recovery_receipts: [{
        release_id: "release-1", candidate_id: "candidate-1", destination_revision_id: "destination-1", deployment_id: "dep-1",
        action: "rollback", outcome: "rolled_back", health: "healthy", external_receipt: "s2c-recovery-receipt",
        observed_at: "2026-09-08T12:05:00Z", dry_run: false,
      }],
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValueOnce(operation).mockResolvedValueOnce({ ...operation, status: "complete", cloud_recovery_handoff: undefined });
    vi.mocked(api.reconcileCloudRecovery).mockResolvedValue({ ...operation, status: "complete", cloud_recovery_handoff: undefined });

    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1?operation_id=operation-1"]}>
        <Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByRole("region", { name: "Failed verification recovery handoff" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Reconcile owner recovery" }));
    expect(await screen.findByText("s2c-recovery-receipt")).toBeInTheDocument();
    expect(api.reconcileCloudRecovery).toHaveBeenCalledWith("operation-1");
    expect(api.startRelease).not.toHaveBeenCalled();
  });

  it("reports release retrieval failures and empty records", async () => {
    vi.mocked(api.getRelease).mockRejectedValueOnce(new Error("release unavailable"));
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByText("release unavailable")).toBeInTheDocument();

    cleanup();
    vi.mocked(api.getRelease).mockResolvedValueOnce(null);
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes><Route path="/releases/:id" element={<ReleaseDetail />} /></Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByText("Release record was not returned.")).toBeInTheDocument();
  });
});
