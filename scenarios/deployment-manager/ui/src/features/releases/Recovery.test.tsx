import { cleanup, screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { Route, Routes } from "react-router-dom";
import { it, expect, vi, afterEach } from "vitest";
import { ReleaseDetail } from "./ReleaseDetail";
import * as api from "../../lib/api";
import * as link from "./candidatePreparationLink";
vi.mock("../../lib/api");
afterEach(() => {
  cleanup();
  sessionStorage.clear();
});
it("rejects incomplete deep links and corrupt stored intents without reusing another review", () => {
  const params = new URLSearchParams("readiness_review_key=old");
  expect(link.candidatePreparationLinkFromSearchParams(params)).toBeNull();
  const value = {
    candidate_id: "c",
    candidate_intent_id: "i",
    artifact_manifest_digest: "d",
    receipt_id: "r",
  };
  link.writeCandidatePreparationLinkToSearchParams(params, value);
  expect(params.has("readiness_review_key")).toBe(false);
  expect(link.candidatePreparationLinkFromSearchParams(params)).toEqual(value);
  params.set("cloud_candidate_id", " ");
  expect(link.candidatePreparationLinkFromSearchParams(params)).toBeNull();
  link.writeCandidatePreparationLink("", value);
  expect(link.readCandidatePreparationLink("")).toBeNull();
  expect(sessionStorage.length).toBe(0);
  for (const input of ["bad", "{}", JSON.stringify({ ...value, receipt_id: null })]) {
    sessionStorage.setItem("deployment-manager:candidate-qualification:p", input);
    expect(link.readCandidatePreparationLink("p")).toBeNull();
  }
});
it("exposes missing journey evidence and health actions during a failed recovery", async () => {
  const now = "2026-12-01T00:00:00Z";
  const release: api.Release = {
    id: "r",
    profile_id: "p",
    git_commit_hash: "commit",
    release_version: "1",
    channel: "stable",
    status: "failed",
    created_at: now,
    updated_at: now,
    platforms: [],
    candidate: {
      source_revision: "source",
      profile_revision: "revision",
      dependency_lock_digest: "lock",
      policy_digest: "policy",
      artifacts: [],
      capability_declaration: {
        support_owner: "Support team",
        incident_owner: "Incident team",
        customer_contact: "Help desk",
        release_authority: "Manager",
        rollback_authority: "Repair team",
        degraded_mode_authority: "Operations",
      },
    },
  };
  vi.mocked(api.getProfile).mockResolvedValue({
    id: "p",
    name: "Demo",
    scenario: "demo",
    tiers: [],
    version: 1,
  });
  vi.mocked(api.getCandidatePreparationContext).mockResolvedValue({
    profile_id: "p",
    scenario: "demo",
    profile_version: 1,
    profile_revision: "rev",
    policy_version: 1,
    policy_digest: "digest",
    linux_signer_ref: "ref",
  });
  vi.mocked(api.listCloudCandidateReleases).mockResolvedValue({
    source_commit: "source",
    source_dirty: false,
    candidates: [],
  });
  vi.mocked(api.listCloudDeployments).mockResolvedValue({
    scenario_id: "demo",
    deployments: [],
  });
  vi.mocked(api.getRelease).mockResolvedValue(release);
  vi.mocked(api.getReleaseDossier).mockResolvedValue({
    release,
    schema_version: 1,
    generated_at: now,
    missing_proof: ["No signed receipt"],
    health: {
      release_id: "r",
      status: "attention",
      observed_at: now,
      publication_verified: false,
      client_updates_healthy: false,
      recovery_standing: "unconfirmed",
      alerts: [
        {
          code: "paused",
          severity: "error",
          message: "Probe failed",
          next_action: "Check host",
        },
      ],
      known_durations_millis: {},
      supported_controls: [],
      unsupported_controls: [],
    },
  });
  vi.mocked(api.getReleaseOperation).mockResolvedValue({
    operation_id: "op",
    release_id: "r",
    profile_id: "p",
    status: "failed",
    created_at: now,
    updated_at: now,
    cloud_step: {
      target_verification_state: "failed",
      reason: "No public origin",
      recovery_target_verification_state: "failed",
      recovery_reason: "No restored origin",
    },
  });
  renderWithProviders(
    <Routes>
      <Route path="/releases/:id" element={<ReleaseDetail />} />
    </Routes>,
    { initialEntries: ["/releases/r?operation_id=op"] },
  );
  await screen.findByText("No signed receipt");
  fireEvent.click(screen.getByText("Candidate evidence"));
  expect(screen.getByText("Repair team")).toBeVisible();
  expect(screen.getByText(/Check host/)).toBeVisible();
  expect(await screen.findByText("No restored origin")).toBeVisible();
  expect(screen.getByText("No public origin")).toBeVisible();
  expect(api.reconcileCloudRecovery).not.toHaveBeenCalled();
});
