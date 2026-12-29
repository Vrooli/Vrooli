import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { ReleaseDetail } from "./ReleaseDetail";
import { Receipts } from "./ReleaseEvidence";
import * as api from "../../lib/api";

vi.mock("../../lib/api");

describe("ReleaseDetail", () => {
  const observation = {
    operationId: "operation-1",
    releaseId: "release-1",
    profileId: "p1",
    deploymentId: "cloud-deployment-1",
    healthy: false,
    observedAt: "2026-09-08T12:10:11.000Z",
    reasonCode: "release_mismatch",
    tlsStatus: "ambiguous",
    expectedReleaseDigest: "bundle-sha",
    observedReleaseDigest: "recovered-bundle",
    details: "",
  };
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(api.getReleaseDossier).mockRejectedValue(
      new Error("dossier unavailable"),
    );
    vi.mocked(api.listCloudDeployments).mockResolvedValue({
      scenario_id: "landing-page-business-suite",
      deployments: [],
    });
    vi.mocked(api.getProfile).mockImplementation(async (id) => ({
      id,
      name: "Website",
      scenario: "landing-page-business-suite",
      tiers: [],
      version: 1,
    }));
    vi.mocked(api.getCandidatePreparationContext).mockImplementation(
      async (id) => ({
        profile_id: id,
        scenario: "landing-page-business-suite",
        profile_version: 1,
        profile_revision: "deployment-manager-profile:" + id + ":v1",
        policy_version: 3,
        policy_digest: "sha256:policy",
        linux_signer_ref: "gpg:current",
      }),
    );
    vi.mocked(api.listCloudCandidateReleases).mockImplementation(
      async (source_commit) => ({
        source_commit,
        source_dirty: false,
        candidates: [],
      }),
    );
    window.history.pushState({}, "", "/releases/release-1");
  });

  afterEach(() => cleanup());

  it("separates the installed Windows payload from both download checksums and keeps work hashes private", () => {
    const release: api.Release = {
      id: "r",
      profile_id: "p",
      git_commit_hash: "commit",
      release_version: "2.0.0",
      channel: "stable",
      status: "published",
      created_at: "",
      updated_at: "",
      client_update_receipts: [
        {
          candidate_id: "c",
          target_id: "win-x64",
          outcome: "verified",
          predecessor_ref: "old-app",
          successor_digest: "new-installer",
          verified_version: "2.0.0",
          producer: "scenario-to-desktop",
          external_receipt: "client-1",
          observed_at: "",
          windows: {
            from_version: "1.0.0",
            installer: "new-installer",
            download: "installer-download",
            installer_bytes: "210",
            executable: "new-app",
            uninstaller: "uninstaller-file",
            payload: "all-files",
            files: "8",
            bytes: "410",
            saved_task: "opaque-witness",
            reopened_task: "opaque-witness",
          },
        },
      ],
    };
    renderWithProviders(<Receipts release={release} />);
    for (const value of [
      "new-installer",
      "installer-download",
      "all-files",
      "new-app",
      "old-app",
    ]) {
      expect(screen.getByText(value)).toBeInTheDocument();
    }
    expect(screen.getByText(/same work after reopening/i)).toBeInTheDocument();
    expect(screen.queryByText("opaque-witness")).not.toBeInTheDocument();
  });

  it("shows one reviewable workspace for identity, execution, and receipts", async () => {
    const release: api.Release = {
      id: "release-1",
      profile_id: "p1",
      deployment_id: "cloud-deployment-1",
      git_commit_hash: "commit-1",
      artifact_digest: "artifact-manifest-1",
      candidate_id: "candidate-1",
      destination_revision_id: "destination-1",
      readiness_review_key: "review-1",
      authorization_epoch: 4,
      release_version: "1.2.0",
      channel: "stable",
      status: "published",
      created_at: "2026-09-08T12:00:00Z",
      updated_at: "2026-09-08T12:01:00Z",
      candidate: {
        candidate_id: "candidate-1",
        source_revision: "commit-1",
        profile_revision: "profile-1",
        dependency_lock_digest: "lock-1",
        policy_digest: "policy-1",
        artifacts: [
          {
            target: {
              id: "linux-x64",
              platform: "linux",
              os: "linux",
              architecture: "amd64",
              format: "appimage",
            },
            immutable_ref: "lpbs://linux-x64/1",
            digest: "sha512:linux",
            size_bytes: 10,
            signature_digest: "sha256:sig",
            signer_ref: "release-authority",
          },
        ],
      },
      destination_revision: {
        destination_revision_id: "destination-1",
        kind: "lpbs",
        destination_id: "staging",
        configuration_digest: "config-1",
        channel: "stable",
      },
      review_binding: {
        review_id: "review-1",
        candidate_id: "candidate-1",
        destination_revision_id: "destination-1",
        targets: ["linux-x64"],
        channel: "stable",
        evidence_set_digest: "evidence-1",
        policy_digest: "policy-1",
        authorization_epoch: 4,
      },
      publication_receipts: [
        {
          candidate_id: "candidate-1",
          destination_revision_id: "destination-1",
          target_id: "linux-x64",
          artifact_digest: "sha512:linux",
          destination_object: "lpbs://staging/stable/linux-x64/1",
          producer: "lpbs",
          external_receipt: "upload-1",
          outcome: "verified",
          observed_at: "2026-09-08T12:01:00Z",
        },
      ],
      recovery_receipts: [
        {
          release_id: "release-1",
          candidate_id: "candidate-1",
          destination_revision_id: "destination-1",
          deployment_id: "cloud-deployment-1",
          action: "halt",
          outcome: "halted",
          health: "stopped",
          external_receipt: "recovery-1",
          observed_at: "2026-09-08T12:02:00Z",
          dry_run: false,
        },
      ],
      platforms: [
        { release_id: "release-1", platform: "linux-x64", status: "published" },
      ],
      operation_id: "operation-1",
    };
    vi.mocked(api.getReleaseDossier).mockResolvedValue({
      schema_version: 1,
      generated_at: "2026-09-08T12:03:00Z",
      release,
      health: {
        release_id: "release-1",
        status: "healthy",
        observed_at: "2026-09-08T12:03:00Z",
        publication_verified: true,
        client_updates_healthy: true,
        alerts: [],
        known_durations_millis: {},
        supported_controls: ["halt"],
        unsupported_controls: ["cohort_rollout"],
      },
      missing_proof: [],
    });
    const operation: api.ReleaseOperation = {
      operation_id: "operation-1",
      release_id: "release-1",
      profile_id: "p1",
      idempotency_key: "release-1-stable",
      status: "failed",
      active_stage: "publish_lpbs",
      cloud_acquire_receipt: {
        instance_id: "cm-instance-1",
        persisted_at: "2026-09-08T12:00:00Z",
      },
      created_at: "2026-09-08T12:00:00Z",
      updated_at: "2026-09-08T12:01:00Z",
      cloud_compute_manager_instance_id: "cm-instance-1",
      cloud_step: {
        state: "recovery_decision_required",
        deployment_id: "cloud-deployment-1",
        verification_state: "passed",
        target_verification_state: "passed",
        target_verification_attempted_at: "2026-09-08T12:02:30Z",
        target_verification_receipt: {
          binding: {
            deployment_id: "cloud-deployment-1",
            target_key: "linux-x64",
            https_origin: "https://shop.example",
            expected_s2c_release_digest: "release-digest",
            expected_deployed_bundle_sha256: "bundle-sha",
          },
          receipt: {
            receipt_id: "tg-receipt-1",
            state: "RECEIPT_STATE_SUCCEEDED",
            produced_evidence_set: {
              run_id: "tg-run-1",
              catalog_digest: "tg-catalog-1",
              artifacts: [
                {
                  artifact_id: "target-journey.json",
                  kind: "journey-observation",
                  checksum: "journey-sha",
                  size_bytes: 512,
                },
              ],
            },
          },
        },
        recovery_state: "rolled_back_verified",
        recovery_release_digest: "sha256:last-good",
        recovery_reason: "Recovered journeys passed.",
        recovery_target_verification_state: "passed",
        recovery_target_verification_key:
          "dm-cloud-recovery-target-verification:operation-1:s2c-recovery-1",
        recovery_target_verification_request_digest: "sha256:recovery-request",
        recovery_target_verification_attempted_at: "2026-09-08T12:04:30Z",
        recovery_target_verification_receipt: {
          binding: {
            deployment_id: "cloud-deployment-1",
            target_key: "linux-x64",
            https_origin: "https://shop.example",
            expected_s2c_release_digest: "sha256:last-good",
            expected_deployed_bundle_sha256: "recovered-bundle",
          },
          receipt: {
            receipt_id: "tg-recovery-receipt-1",
            state: "RECEIPT_STATE_SUCCEEDED",
            produced_evidence_set: {
              run_id: "tg-recovery-run-1",
              catalog_digest: "tg-recovery-catalog-1",
              artifacts: [
                {
                  artifact_id: "recovered-journey.json",
                  kind: "journey-observation",
                  checksum: "recovered-sha",
                  size_bytes: 768,
                },
              ],
            },
          },
        },
      },
      cloud_recovery_handoff: {
        operation_id: "operation-1",
        release_id: "release-1",
        deployment_id: "cloud-deployment-1",
        recovery_idempotency_key: "dm-recovery:operation-1",
        state: "awaiting_human_decision",
        failure_kind: "target_journey",
        candidate_id: "candidate-failed",
        evidence_run_id: "tg-failed-run-1",
        current_release_digest: "sha256:failed",
        last_good_release_digest: "sha256:last-good",
        verification_state: "failed",
        verification_reason: "release_mismatch",
        evidence_sha256: "sha256:evidence",
        evidence_observed_at: "2026-09-08T12:02:00Z",
        evidence_freshness: "fresh",
        available: false,
        next_action: "Review this exact operation in Scenario-to-Cloud.",
        blocked_reason: "S2C start remains human-only.",
      },
    };
    vi.mocked(api.getReleaseOperation).mockResolvedValue(operation);
    vi.mocked(api.observeCloudHealth)
      .mockResolvedValueOnce(observation)
      .mockRejectedValueOnce(new Error("Cloud service unavailable"))
      .mockResolvedValueOnce({
        ...observation,
        deploymentId: "another-server",
      });
    vi.mocked(api.reconcileCloudRecovery).mockResolvedValue(operation);

    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByTestId("release-detail")).toBeInTheDocument();
    expect(await screen.findByText("Release operation")).toBeVisible();
    expect(screen.getByRole("link", { name: "Versions" })).toHaveAttribute(
      "href",
      "/?page=versions&app=landing-page-business-suite&profile=p1",
    );
    expect(
      screen.getByRole("link", { name: "Readiness checks" }),
    ).toHaveAttribute(
      "href",
      "/?page=checks&app=landing-page-business-suite&profile=p1&review=review-1",
    );
    expect(api.listCloudCandidateReleases).not.toHaveBeenCalled();
    for (const summary of [
      "Release identity",
      "Candidate evidence",
      "Publication receipt",
      "Publication and failure evidence",
      "Journey evidence",
      "Recovered build evidence",
    ])
      fireEvent.click(screen.getByText(summary));
    expect(screen.getByText("Candidate evidence")).toBeInTheDocument();
    expect(screen.getByText("Release health")).toBeInTheDocument();
    expect(screen.getAllByText("Healthy").length).toBeGreaterThan(0);
    expect(screen.getByText("Receipts")).toBeInTheDocument();
    expect(screen.getByText("Release operation")).toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "Target journey verification" }),
    ).toBeInTheDocument();
    expect(screen.getAllByText("https://shop.example")).toHaveLength(2);
    expect(screen.getByText("tg-run-1")).toBeInTheDocument();
    expect(screen.getByText("target-journey.json")).toBeInTheDocument();
    expect(
      screen.getByRole("region", {
        name: "Recovered target journey verification",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Rolled back verified/)).toBeInTheDocument();
    expect(screen.getByText("tg-recovery-run-1")).toBeInTheDocument();
    expect(screen.getByText("recovered-journey.json")).toBeInTheDocument();
    expect(screen.getByText("Failed")).toBeVisible();
    expect(screen.getByText(/Publish lpbs/)).toBeInTheDocument();
    expect(
      screen.getByRole("region", {
        name: "Failed verification recovery handoff",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("candidate-failed")).toBeInTheDocument();
    expect(screen.getByText("tg-failed-run-1")).toBeInTheDocument();
    expect(screen.getAllByText("sha256:last-good")).toHaveLength(2);
    expect(
      screen.getByText(/S2C start remains human-only/),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Prepare renewal review" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Compute Manager supplies a new quote/),
    ).toBeInTheDocument();
    expect(
      screen.getAllByText("cloud-deployment-1").length,
    ).toBeGreaterThanOrEqual(1);
    expect(
      screen.getByText("lpbs://staging/stable/linux-x64/1"),
    ).toBeInTheDocument();
    expect(screen.getByText("Halt · Recovery")).toBeInTheDocument();
    expect(screen.getByText("release-authority")).toBeInTheDocument();
    expect(api.getReleaseDossier).toHaveBeenCalledWith("release-1");
    expect(api.getRelease).not.toHaveBeenCalled();
    expect(api.getReleaseOperation).toHaveBeenCalledWith("operation-1");
    expect(
      screen.getByRole("button", { name: "Check service health" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Check recovery" }),
    ).toBeInTheDocument();
    fireEvent.click(
      screen.getByRole("button", { name: "Check service health" }),
    );
    expect(await screen.findByText(/running bundle differs/)).toBeVisible();
    expect(api.observeCloudHealth).toHaveBeenCalledWith("operation-1");
    expect(document.querySelector("time")).toHaveAttribute(
      "datetime",
      observation.observedAt,
    );
    expect(screen.getByText("tg-failed-run-1")).toBeInTheDocument();
    expect(screen.getByText("tg-recovery-run-1")).toBeInTheDocument();
    expect(api.getReleaseOperation).toHaveBeenCalledTimes(1);
    expect(
      screen.queryByRole("button", { name: "Resume verification" }),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "Check service health" }),
    );
    expect(await screen.findByText("Cloud service unavailable")).toBeVisible();
    expect(screen.queryByText("Latest service check")).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "Check service health" }),
    );
    expect(
      await screen.findByText(/belongs to another deployment/),
    ).toBeVisible();
    expect(api.resumeCloudVerification).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Check recovery" }));
    await waitFor(() =>
      expect(api.reconcileCloudRecovery).toHaveBeenCalledWith("operation-1"),
    );
    expect(api.startRelease).not.toHaveBeenCalled();
  });

  it.each(["complete", "ambiguous"])(
    "offers the correct service action for %s",
    async (status) => {
      const now = "2026-09-08T12:00:00Z";
      const complete = status === "complete";
      vi.mocked(api.getRelease).mockResolvedValue({
        id: "release-1",
        profile_id: "p1",
        deployment_id: observation.deploymentId,
        operation_id: "operation-1",
        git_commit_hash: "commit-1",
        release_version: "1.0.0",
        channel: "stable",
        status: complete ? "published" : "ambiguous",
        created_at: now,
        updated_at: now,
      });
      const operation = {
        operation_id: "operation-1",
        release_id: "release-1",
        profile_id: "p1",
        status,
        created_at: now,
        updated_at: now,
        cloud_step: {
          deployment_id: observation.deploymentId,
          state: complete ? "verification_passed" : "verification_ambiguous",
          verification_state: complete ? "passed" : "ambiguous",
          verification_receipt: { observed_at: now },
        },
      };
      vi.mocked(api.getReleaseOperation).mockResolvedValue(operation);
      vi.mocked(api.resumeCloudVerification).mockResolvedValue(operation);
      vi.mocked(api.observeCloudHealth).mockResolvedValue({
        ...observation,
        healthy: true,
        reasonCode: "",
        tlsStatus: "healthy",
        observedReleaseDigest: "bundle-sha",
      });
      renderWithProviders(
        <MemoryRouter initialEntries={["/releases/release-1"]}>
          <Routes>
            <Route path="/releases/:id" element={<ReleaseDetail />} />
          </Routes>
        </MemoryRouter>,
        { withoutRouter: true },
      );
      const observe = "Check service health";
      const resume = "Resume verification";
      fireEvent.click(
        await screen.findByRole("button", {
          name: complete ? observe : resume,
        }),
      );
      expect(
        screen.queryByRole("button", { name: complete ? resume : observe }),
      ).toBeNull();
      if (complete) {
        expect(
          await screen.findByText(/running this release’s bundle/),
        ).toBeVisible();
        expect(screen.getByText("Service health at release")).toBeVisible();
        expect(api.resumeCloudVerification).not.toHaveBeenCalled();
      } else {
        await waitFor(() =>
          expect(api.resumeCloudVerification).toHaveBeenCalledWith(
            "operation-1",
          ),
        );
        expect(api.observeCloudHealth).not.toHaveBeenCalled();
      }
      expect(api.startRelease).not.toHaveBeenCalled();
    },
  );

  it("retains a closed journey’s owner outcome and allows a new health sample without replay or recovery", async () => {
    const now = "2026-09-08T12:00:00Z";
    vi.mocked(api.getRelease).mockResolvedValue({
      id: "release-1",
      profile_id: "p1",
      operation_id: "operation-1",
      deployment_id: observation.deploymentId,
      git_commit_hash: "commit-1",
      release_version: "1.0.0",
      channel: "stable",
      status: "failed",
      created_at: now,
      updated_at: now,
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValue({
      operation_id: "operation-1",
      release_id: "release-1",
      profile_id: "p1",
      status: "failed",
      active_stage: "closed-unapproved",
      created_at: now,
      updated_at: now,
      cloud_existing_deployment_id: observation.deploymentId,
      cloud_step: {
        deployment_id: observation.deploymentId,
        state: "closed_unverified",
        verification_state: "passed",
        target_verification_state: "inconclusive",
        target_verification_receipt: {
          binding: { deployment_id: observation.deploymentId },
          receipt: {
            receipt_id: "saved-journey",
            state: "RECEIPT_STATE_CANCELLED",
          },
        },
        publication_closure: {
          review_key: "review",
          deployment_id: observation.deploymentId,
          original_evidence_digest: "same",
          current_evidence_digest: "same",
          observed_bundle_sha256: "closed-bundle",
          observed_healthy: true,
          observed_at: now,
          closed_at: now,
          closed_by: "Operator",
        },
      },
    });
    vi.mocked(api.observeCloudHealth).mockResolvedValue(observation);
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    fireEvent.click(
      await screen.findByText("Closure decision and serving bundle"),
    );
    expect(screen.getByText("closed-bundle")).toBeVisible();
    fireEvent.click(screen.getByText("Journey evidence"));
    expect(screen.getByText("Test Genie · Cancelled")).toBeVisible();
    expect(
      screen.queryByRole("button", {
        name: /recovery|close without promotion|resume verification/i,
      }),
    ).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "Check service health" }),
    );
    await waitFor(() =>
      expect(api.observeCloudHealth).toHaveBeenCalledWith("operation-1"),
    );
    expect(api.resumeCloudVerification).not.toHaveBeenCalled();
    expect(api.reconcileCloudRecovery).not.toHaveBeenCalled();
    expect(api.startRelease).not.toHaveBeenCalled();
  });

  it.each(["ended", "imported"])(
    "keeps the expired staging order read-only (%s)",
    async (state) => {
      const now = "2026-12-27T12:00:00Z";
      const profile = "web-console/staging";
      const expired = state === "ended";
      vi.mocked(api.getRelease).mockResolvedValue({
        id: "release-1",
        operation_id: "operation-1",
        profile_id: profile,
        git_commit_hash: "commit-1",
        release_version: "1.0.0",
        channel: "staging",
        status: "failed",
        created_at: now,
        updated_at: now,
      });
      vi.mocked(api.getReleaseOperation).mockResolvedValue({
        operation_id: "operation-1",
        release_id: "release-1",
        profile_id: profile,
        status: expired ? "ambiguous" : "failed",
        active_stage: expired ? "reservation-ended" : "orchestrate",
        created_at: now,
        updated_at: now,
        cloud_acquire_compute: true,
        cloud_compute_manager_instance_id: "cm-1",
        cloud_acquire_receipt: { instance_id: "cm-1", persisted_at: now },
        cloud_step: expired
          ? undefined
          : {
              operation_id: "operation-1",
              deployment_id: "dep",
              state: "downstream_started",
              request_key: "dm-cloud:operation-1",
            },
        cloud_teardown_receipt: expired
          ? undefined
          : {
              state: "released",
              compute_manager_instance_id: "cm-1",
              reason: "Confirmed",
              persisted_at: now,
              teardown_idempotency_key: "dm-observed-retirement:operation-1",
              owner_receipt: { state: "RELEASE_STATE_RELEASED" },
            },
      });
      renderWithProviders(
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>,
        { route: "/releases/release-1" },
      );
      await screen.findByText(
        expired ? "Lease ended" : /These checks describe the original release/,
      );
      expect(screen.queryByText("Check service health")).toBeNull();
      expect(screen.queryByText("Resume verification")).toBeNull();
      expect(screen.queryByText("Prepare renewal review")).toBeNull();
      expect(api.resumeCloudVerification).not.toHaveBeenCalled();
    },
  );

  it("checks retirement without offering lease renewal or another retirement", async () => {
    const now = "2026-09-08T12:00:00Z";
    const operation = {
      operation_id: "operation-1",
      release_id: "release-1",
      profile_id: "p1",
      status: "canceled",
      created_at: now,
      updated_at: now,
      cloud_compute_manager_instance_id: "cm-1",
      cloud_acquire_receipt: { instance_id: "cm-1", persisted_at: now },
      cloud_teardown_receipt: {
        state: "ambiguous",
        reason: "Awaiting reply",
        persisted_at: now,
      },
    };
    vi.mocked(api.getRelease).mockResolvedValue({
      id: "release-1",
      profile_id: "p1",
      operation_id: "operation-1",
      git_commit_hash: "commit-1",
      release_version: "1.0.0",
      channel: "staging",
      status: "failed",
      created_at: now,
      updated_at: now,
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValue(operation);
    vi.mocked(api.requestCloudTeardown).mockImplementation(async () => {
      const saved = {
        ...operation,
        cloud_teardown_receipt: {
          state: "released",
          reason: "Confirmed",
          persisted_at: now,
        },
      };
      vi.mocked(api.getReleaseOperation).mockResolvedValue(saved);
      return saved;
    });
    renderWithProviders(
      <Routes>
        <Route path="/releases/:id" element={<ReleaseDetail />} />
      </Routes>,
      { route: "/releases/release-1" },
    );
    const check = await screen.findByRole("button", {
      name: "Check retirement",
    });
    expect(screen.queryByText("Prepare renewal review")).toBeNull();
    expect(api.requestCloudTeardown).not.toHaveBeenCalled();
    fireEvent.click(check);
    expect(await screen.findByText("Server retired")).toBeVisible();
    expect(api.requestCloudTeardown).toHaveBeenCalledOnce();
    expect(api.requestCloudTeardown).toHaveBeenCalledWith(
      "operation-1",
      "check",
    );
    expect(api.prepareLeaseRenewalReview).not.toHaveBeenCalled();
    expect(screen.queryByText("Prepare renewal review")).toBeNull();
    expect(screen.queryByText("Check retirement")).toBeNull();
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
    vi.mocked(api.getReleaseDossier).mockRejectedValue(
      new Error("dossier unavailable"),
    );

    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-incomplete"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );

    expect(await screen.findByTestId("release-detail")).toBeInTheDocument();
    expect(screen.getByText("Candidate evidence")).toBeInTheDocument();
    expect(screen.getByText("dossier unavailable")).toBeVisible();
    expect(screen.getByText(/Health unavailable/)).toBeInTheDocument();
    expect(
      screen.getByText(
        "No publication, client update or recovery receipts recorded.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("Destination kind")).toBeInTheDocument();
    expect(screen.getByText("No target status recorded.")).toBeInTheDocument();
  });

  it.each([
    ["release-1", /belongs to a different release/],
    ["release-2", /doesn’t match this release and profile/],
  ])(
    "hides reconnect actions for a foreign release or deployment (%s)",
    async (releaseId, reason) => {
      vi.mocked(api.getRelease).mockResolvedValue({
        id: "release-2",
        profile_id: "p2",
        deployment_id: "dep-2",
        git_commit_hash: "commit-2",
        release_version: "2.0.0",
        channel: "stable",
        status: "failed",
        created_at: "2026-09-08T12:00:00Z",
        updated_at: "2026-09-08T12:00:00Z",
      });
      vi.mocked(api.getReleaseOperation).mockResolvedValue({
        operation_id: "operation-1",
        release_id: releaseId,
        profile_id: "p2",
        cloud_step: { deployment_id: "dep-1", state: "verification_pending" },
        status: "failed",
        created_at: "2026-09-08T12:00:00Z",
        updated_at: "2026-09-08T12:00:00Z",
      });
      renderWithProviders(
        <MemoryRouter
          initialEntries={["/releases/release-2?operation_id=operation-1"]}
        >
          <Routes>
            <Route path="/releases/:id" element={<ReleaseDetail />} />
          </Routes>
        </MemoryRouter>,
        { withoutRouter: true },
      );
      expect(await screen.findByText(reason)).toBeVisible();
      expect(
        screen.queryByRole("button", { name: "Check service health" }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "Check recovery" }),
      ).not.toBeInTheDocument();
    },
  );

  it("shows the settled owner receipt after recovery reconciliation", async () => {
    const release: api.Release = {
      id: "release-1",
      profile_id: "p1",
      deployment_id: "dep-1",
      git_commit_hash: "commit-1",
      release_version: "1.0.0",
      channel: "stable",
      status: "failed",
      created_at: "2026-09-08T12:00:00Z",
      updated_at: "2026-09-08T12:01:00Z",
    };
    const operation: api.ReleaseOperation = {
      operation_id: "operation-1",
      release_id: "release-1",
      profile_id: "p1",
      status: "failed",
      created_at: "2026-09-08T12:00:00Z",
      updated_at: "2026-09-08T12:01:00Z",
      cloud_step: {
        deployment_id: "dep-1",
        state: "recovery_decision_required",
      },
      cloud_recovery_handoff: {
        operation_id: "operation-1",
        release_id: "release-1",
        deployment_id: "dep-1",
        recovery_idempotency_key: "dm-recovery:operation-1",
        state: "awaiting_human_decision",
        verification_state: "failed",
        evidence_freshness: "fresh",
        available: false,
        next_action: "Review this exact operation in Scenario-to-Cloud.",
      },
    };
    vi.mocked(api.getRelease)
      .mockResolvedValueOnce(release)
      .mockResolvedValueOnce({
        ...release,
        recovery_receipts: [
          {
            release_id: "release-1",
            candidate_id: "candidate-1",
            destination_revision_id: "destination-1",
            deployment_id: "dep-1",
            action: "rollback",
            outcome: "rolled_back",
            health: "healthy",
            external_receipt: "s2c-recovery-receipt",
            observed_at: "2026-09-08T12:05:00Z",
            dry_run: false,
          },
        ],
      });
    vi.mocked(api.getReleaseOperation)
      .mockResolvedValueOnce(operation)
      .mockResolvedValueOnce({
        ...operation,
        status: "complete",
        cloud_recovery_handoff: undefined,
      });
    vi.mocked(api.reconcileCloudRecovery).mockResolvedValue({
      ...operation,
      status: "complete",
      cloud_recovery_handoff: undefined,
    });

    renderWithProviders(
      <MemoryRouter
        initialEntries={["/releases/release-1?operation_id=operation-1"]}
      >
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(
      await screen.findByRole("region", {
        name: "Failed verification recovery handoff",
      }),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Check recovery" }));
    expect(await screen.findByText("s2c-recovery-receipt")).toBeInTheDocument();
    expect(api.reconcileCloudRecovery).toHaveBeenCalledWith("operation-1");
    expect(api.startRelease).not.toHaveBeenCalled();
  });

  it("reports release retrieval failures and empty records", async () => {
    vi.mocked(api.getRelease).mockRejectedValueOnce(
      new Error("release unavailable"),
    );
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByText("release unavailable")).toBeInTheDocument();

    cleanup();
    vi.mocked(api.getRelease).mockResolvedValueOnce(null);
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/release-1"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(
      await screen.findByText("Release record was not returned."),
    ).toBeInTheDocument();
  });

  it("doesn’t mistake missing default protobuf fields, a refused upload or a recovery preview for success", async () => {
    const now = "2026-09-08T12:00:00Z";
    const row: api.Release = {
      id: "r",
      profile_id: "p",
      release_version: "2.3",
      git_commit_hash: "abc",
      status: "verify_failed",
      channel: "stable",
      created_at: now,
      updated_at: now,
      destination_revision: {
        destination_id: "site",
        kind: "lpbs",
        channel: "stable",
        configuration_digest: "digest",
      },
      platforms: [
        { platform: "linux", status: "verify_failed", release_id: "r" },
      ],
      publication_receipts: [
        {
          candidate_id: "c",
          destination_revision_id: "d",
          target_id: "linux",
          outcome: "RECEIPT_OUTCOME_REFUSED",
          producer: "site",
          external_receipt: "upload",
          artifact_digest: "file",
          destination_object: "path",
          observed_at: now,
        },
      ],
      recovery_receipts: [
        {
          candidate_id: "c",
          release_id: "r",
          destination_revision_id: "d",
          deployment_id: "dep",
          action: "halt",
          health: "stopped",
          dry_run: true,
          outcome: "halted",
          external_receipt: "",
          observed_at: now,
        },
      ],
      verification_evidence: [
        {
          channel: "stable",
          platform: "linux",
          expected_version: "2.3",
          observed_version: "2.2",
          checked_at: now,
          sha512_match: false,
          match: false,
        },
      ],
    };
    vi.mocked(api.getReleaseDossier).mockResolvedValue({
      release: row,
      schema_version: 1,
      generated_at: now,
      health: {
        release_id: "r",
        status: "unknown",
        observed_at: now,
        publication_verified: false,
        client_updates_healthy: false,
        known_durations_millis: {},
        supported_controls: [],
        unsupported_controls: [],
      },
    });
    vi.mocked(api.reverifyRelease).mockRejectedValue(
      new Error("Download check timed out"),
    );
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/r"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(await screen.findByText("Refused")).toHaveClass("rd-bad");
    expect(screen.getByText("Not executed")).toBeVisible();
    expect(screen.getByText("Expected 2.3 · Found 2.2")).toBeVisible();
    expect(screen.getByText(/SHA-512 unconfirmed/)).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Check service health" }),
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Check downloads" }));
    expect(await screen.findByText("Download check timed out")).toBeVisible();
    expect(api.reverifyRelease).toHaveBeenCalledWith("r", true);
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(api.getReleaseDossier).toHaveBeenCalledTimes(3));
    expect(api.reverifyRelease).toHaveBeenCalledTimes(1);
  });

  it("refuses a stale operation URL before fetching and recovers to the exact saved operation", async () => {
    const now = "2026-09-08T12:00:00Z";
    const release: api.Release = {
      id: "r",
      operation_id: "real",
      profile_id: "p",
      release_version: "1",
      git_commit_hash: "c",
      status: "pending",
      channel: "test",
      created_at: now,
      updated_at: now,
    };
    vi.mocked(api.getReleaseDossier).mockResolvedValue({
      release,
      generated_at: now,
      schema_version: 1,
      health: {
        release_id: "r",
        status: "unknown",
        observed_at: now,
        publication_verified: false,
        client_updates_healthy: false,
        known_durations_millis: {},
        supported_controls: [],
        unsupported_controls: [],
      },
    });
    vi.mocked(api.getReleaseOperation).mockResolvedValue({
      operation_id: "real",
      release_id: "r",
      profile_id: "p",
      status: "running",
      active_stage: "upload_files",
      created_at: now,
      updated_at: now,
    });
    renderWithProviders(
      <MemoryRouter initialEntries={["/releases/r?operation_id=stale"]}>
        <Routes>
          <Route path="/releases/:id" element={<ReleaseDetail />} />
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    expect(
      await screen.findByText(/link names a different operation/),
    ).toBeVisible();
    expect(api.getReleaseOperation).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Open saved release" }));
    expect(await screen.findByText(/Upload files/)).toBeVisible();
    expect(api.getReleaseOperation).toHaveBeenCalledWith("real");
    expect(api.startRelease).not.toHaveBeenCalled();
  });
});
