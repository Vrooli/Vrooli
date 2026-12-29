import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { readinessApi } from "../../api/readiness";
import type { Release } from "../../lib/api";
import { ExistingCloudUpdateReview } from "./ExistingCloudUpdateReview";
import { getCandidateIntent, getCandidatePreparationContext, getCandidateQualification, getProfile, listCloudCandidateReleases, listCloudDeployments, startRelease } from "../../lib/api";

vi.mock("../../api/readiness", () => ({ readinessApi: { getReviewScope: vi.fn(), prepareReview: vi.fn(), getReview: vi.fn(), approveReview: vi.fn() } }));
vi.mock("../../lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/api")>();
  return { ...actual, getCandidateIntent: vi.fn(), getCandidatePreparationContext: vi.fn(), getCandidateQualification: vi.fn(), getProfile: vi.fn(), listCloudCandidateReleases: vi.fn(), listCloudDeployments: vi.fn(), startRelease: vi.fn() };
});

const buildFacts = { declared_features:"true", declared_meters:"true", declared_enforcement:"true", packaged_platform:"true", persistent_storage:"true" };
const declarations = { customer_facing:"true", storefront_release:"true", commercial_release:"true", paid_release:"true", subscription_release:"true" };

const release: Release & {destination_revision: NonNullable<Release["destination_revision"]>} = {
  id: "r-1", profile_id: "profile-a", git_commit_hash: "commit-1", artifact_digest: "manifest-digest",
  candidate_id: "candidate-1", destination_revision_id: "destination-revision-1", authorization_epoch: 3,
  release_version: "1.0.0", channel: "stable", status: "pending", created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
  platforms: [{ release_id: "r-1", platform: "linux-x64", status: "pending" }],
  destination_revision: { destination_revision_id: "destination-revision-1", kind: "cloud", destination_id: "deployment-1", configuration_digest: "config", channel: "stable" },
};

describe("ExistingCloudUpdateReview", () => {
  afterEach(() => { cleanup(); sessionStorage.clear(); });

  it("blocks preview when S2C does not confirm the destination bound to the release", async () => {
    vi.mocked(getProfile).mockResolvedValue({ id: "profile-a", name: "LPBS production", scenario: "landing-page-business-suite", tiers: [], version: 1 });
    vi.mocked(listCloudCandidateReleases).mockResolvedValue({ source_commit: "commit-1", source_dirty: false, candidates: [] });
    vi.mocked(listCloudDeployments).mockResolvedValue({ scenario_id: "landing-page-business-suite", deployments: [{ deployment_id: "deployment-other", scenario_id: "landing-page-business-suite", environment: "staging", target_id: "target-other", status: "active" }] });
    renderWithProviders(<ExistingCloudUpdateReview release={{ ...release, destination_revision: { ...release.destination_revision, destination_id: "deployment-1" } }} />);
    expect(await screen.findByText(/does not match an S2C deployment/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Prepare exact preview" })).toBeDisabled();
    expect(readinessApi.prepareReview).not.toHaveBeenCalled();
  });

  it("blocks cloud preview when a succeeded TG receipt names a different S2C source digest", async () => {
    const sourceDigest = "a".repeat(64);
    sessionStorage.setItem("deployment-manager:candidate-qualification:profile-a", JSON.stringify({ candidate_id: "candidate-prepared", candidate_intent_id: "intent-prepared", artifact_manifest_digest: "appimage-manifest", receipt_id: "receipt-prepared" }));
    vi.mocked(getCandidateIntent).mockResolvedValue({ candidate_intent: { candidate_intent_id: "intent-prepared", created_at: "2026-01-01T00:00:00Z", intent: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", profile_revision: "deployment-manager-profile:profile-a:v4", expected_linux_signer_ref: "gpg:current", policy_digest: "sha256:policy", targets: [{ id: "linux-x64", platform: "linux", os: "linux", architecture: "x64", format: "appimage" }], channel: "stable", policy_version: 3, destination_revision_id: "destination-revision-1", authorization_epoch: 3, source_release_digest: sourceDigest } } });
    vi.mocked(getCandidatePreparationContext).mockResolvedValue({ profile_id: "profile-a", scenario: "landing-page-business-suite", profile_version: 4, profile_revision: "deployment-manager-profile:profile-a:v4", policy_version: 3, policy_digest: "sha256:policy", linux_signer_ref: "gpg:current" });
    vi.mocked(getCandidateQualification).mockResolvedValue({ receipt: { receipt_id: "receipt-prepared", state: "RECEIPT_STATE_SUCCEEDED", revision: 4, release_qualification: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", artifact_digest: "appimage-manifest", targets: ["linux-x64"], channel: "stable", policy_version: 3, candidate_id: "candidate-prepared", destination_revision_id: "destination-revision-1", authorization_epoch: 3 }, s2d_candidate_artifact: { object_id: "object-1", target_artifact_digest: "sha256:artifact", target: "linux-x64", platform: "linux", source_release_digest: "b".repeat(64), qualification: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", artifact_manifest_digest: "appimage-manifest", target: "linux-x64", channel: "stable", policy_version: 3, candidate_id: "candidate-prepared", destination_revision_id: "destination-revision-1", authorization_epoch: 3 } } } });
    vi.mocked(getProfile).mockResolvedValue({ id: "profile-a", name: "LPBS production", scenario: "landing-page-business-suite", tiers: [], version: 1 });
    vi.mocked(listCloudCandidateReleases).mockResolvedValue({ source_commit: "commit-2", source_dirty: false, candidates: [{ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",goos:"linux",goarch:"amd64",release_digest: sourceDigest, source_commit: "commit-2", complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64) }] });
    vi.mocked(listCloudDeployments).mockResolvedValue({ scenario_id: "landing-page-business-suite", deployments: [{ deployment_id: "deployment-1", scenario_id: "landing-page-business-suite", environment: "production", target_id: "target-a", status: "active" }] });
    renderWithProviders(<ExistingCloudUpdateReview release={release} />);
    expect(await screen.findByText(/not a succeeded receipt bound to this exact candidate/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Prepare exact preview" })).toBeDisabled();
    expect(readinessApi.prepareReview).not.toHaveBeenCalled();
  });

  it("shows the exact preview and starts only after the explicit authorize action", async () => {
    const sourceDigest = "a".repeat(64);
    sessionStorage.setItem("deployment-manager:candidate-qualification:profile-a", JSON.stringify({ candidate_id: "candidate-prepared", candidate_intent_id: "intent-prepared", artifact_manifest_digest: "appimage-manifest", receipt_id: "receipt-prepared" }));
    vi.mocked(getCandidateIntent).mockResolvedValue({ candidate_intent: { candidate_intent_id: "intent-prepared", created_at: "2026-01-01T00:00:00Z", intent: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", profile_revision: "deployment-manager-profile:profile-a:v4", expected_linux_signer_ref: "gpg:current", policy_digest: "sha256:policy", targets: [{ id: "linux-x64", platform: "linux", os: "linux", architecture: "x64", format: "appimage" }], channel: "stable", policy_version: 3, destination_revision_id: "destination-revision-1", authorization_epoch: 3, source_release_digest: sourceDigest } } });
    vi.mocked(getCandidatePreparationContext).mockResolvedValue({ profile_id: "profile-a", scenario: "landing-page-business-suite", profile_version: 4, profile_revision: "deployment-manager-profile:profile-a:v4", policy_version: 3, policy_digest: "sha256:policy", linux_signer_ref: "gpg:current" });
    vi.mocked(getCandidateQualification).mockResolvedValue({ receipt: { receipt_id: "receipt-prepared", state: "RECEIPT_STATE_SUCCEEDED", revision: 4, release_qualification: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", artifact_digest: "appimage-manifest", targets: ["linux-x64"], channel: "stable", policy_version: 3, candidate_id: "candidate-prepared", destination_revision_id: "destination-revision-1", authorization_epoch: 3 }, s2d_candidate_artifact: { object_id: "object-1", target_artifact_digest: "sha256:artifact", target: "linux-x64", platform: "linux", source_release_digest: sourceDigest, qualification: { scenario: "landing-page-business-suite", profile_id: "profile-a", candidate_commit: "commit-2", artifact_manifest_digest: "appimage-manifest", target: "linux-x64", channel: "stable", policy_version: 3, candidate_id: "candidate-prepared", destination_revision_id: "destination-revision-1", authorization_epoch: 3 } } } });
    vi.mocked(getProfile).mockResolvedValue({ id: "profile-a", name: "LPBS production", scenario: "landing-page-business-suite", tiers: [], version: 1 });
    vi.mocked(listCloudCandidateReleases).mockResolvedValue({ source_commit: "commit-2", source_dirty: false, candidates: [{ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",goos:"linux",goarch:"amd64",release_digest: sourceDigest, source_commit: "commit-2", complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64) }] });
    vi.mocked(listCloudDeployments).mockResolvedValue({ scenario_id: "landing-page-business-suite", deployments: [{ deployment_id: "deployment-1", scenario_id: "landing-page-business-suite", environment: "production", target_id: "target-a", name: "LPBS production", status: "active" }] });
    vi.mocked(readinessApi.getReviewScope).mockResolvedValueOnce({facts:buildFacts,declarations:{}} as never).mockResolvedValue({facts:buildFacts,declarations} as never);
    vi.mocked(readinessApi.prepareReview).mockResolvedValue({
      approvalReady:true, facts:{...buildFacts,...declarations}, reviewKey: "review-1", status: "agent_review", identity: { scenario: "landing-page-business-suite", profileId: "profile-a", candidateCommit: "commit-2", artifactDigest: "appimage-manifest", targets: ["linux-x64"], channel: "stable", policyVersion: 3, candidateId: "candidate-prepared", destinationRevisionId: "destination-revision-1", authorizationEpoch: 3n },
      findings: [], nextActions: [], evidence: [{ status:"passed", reference:"preview:1", criterionId: "existing-cloud-update-preview", detail: JSON.stringify({ candidate_id: "candidate-prepared", candidate_release_digest: sourceDigest, candidate_source_revision: "commit-2", candidate_source_dirty: false, candidate_release_trust_mode: "production", candidate_release_signer_key_id: "key-1", deployment_id: "deployment-1", target_id: "target-a", plan_digest: "sha256:plan", current_release_digest: "sha256:previous-release", current_bundle_sha256: "sha256:previous-bundle", target_fingerprint: "sha256:target", deployment_fence: 7, candidate_manifest_digest: "sha256:cloud-manifest", candidate_bundle_sha256: "sha256:candidate-bundle", candidate_bundle_size_bytes: 100, change_summary: "replace API and UI bundle", data_compatibility: "compatible", data_effects: ["preserve uploads"], downtime_summary: "brief restart", recovery_summary: "restore prior bundle", current_deployment_observed_at: "2026-01-01T00:00:00Z", current_deployment_observed_at_scope: "deployment record last_deployed_at; not a live target observation" }) }],
    } as never);
    vi.mocked(readinessApi.getReview).mockResolvedValue({
      approvalReady:true, facts:{...buildFacts,...declarations}, reviewKey: "review-1", status: "agent_review", identity: { scenario: "landing-page-business-suite", profileId: "profile-a", candidateCommit: "commit-2", artifactDigest: "appimage-manifest", targets: ["linux-x64"], channel: "stable", policyVersion: 3, candidateId: "candidate-prepared", destinationRevisionId: "destination-revision-1", authorizationEpoch: 3n },
      findings: [], nextActions: [], evidence: [{ status:"passed", reference:"preview:1", criterionId: "existing-cloud-update-preview", detail: JSON.stringify({ candidate_id: "candidate-prepared", candidate_release_digest: sourceDigest, candidate_source_revision: "commit-2", candidate_source_dirty: false, candidate_trust_mode: "production", candidate_signer_key_id: "key-1", deployment_id: "deployment-1", target_id: "target-a", plan_digest: "sha256:plan", current_release_digest: "sha256:previous-release", current_bundle_sha256: "sha256:previous-bundle", target_fingerprint: "sha256:target", deployment_fence: 7, candidate_manifest_digest: "sha256:cloud-manifest", candidate_bundle_sha256: "sha256:candidate-bundle", candidate_bundle_size_bytes: 100, change_summary: "replace API and UI bundle", data_compatibility: "compatible", data_effects: ["preserve uploads"], downtime_summary: "brief restart", recovery_summary: "restore prior bundle", current_deployment_observed_at: "2026-01-01T00:00:00Z", current_deployment_observed_at_scope: "deployment record last_deployed_at; not a live target observation" }) }],
    } as never);
    vi.mocked(readinessApi.approveReview).mockImplementation(async () => ({...await readinessApi.getReview("review-1"),status:"approved"}));
    const readyReview = await readinessApi.getReview("review-1");
    vi.mocked(readinessApi.getReview).mockResolvedValueOnce({...readyReview,goalRef:"independent-1"});
    const preparedView = renderWithProviders(<ExistingCloudUpdateReview release={release} />);
    expect(await screen.findByText(sourceDigest)).toBeInTheDocument();
    expect(await screen.findByText("Bound existing cloud destination")).toBeInTheDocument();
    expect(screen.getByText("deployment-1")).toBeInTheDocument();
    expect(screen.getByText("target-a")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Data compatibility declaration"), { target: { value: "compatible" } });
    expect(screen.getByRole("button", { name: "Prepare exact preview" })).toBeDisabled();
    fireEvent.change(await screen.findByLabelText("Audience"),{target:{value:"storefront"}});
    fireEvent.change(screen.getByLabelText("Payment model"),{target:{value:"subscription"}});
    expect(screen.getByRole("button", { name: "Prepare exact preview" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Prepare exact preview" }));
    await waitFor(() => expect(readinessApi.prepareReview).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByText("sha256:plan")).toBeInTheDocument());
    expect(screen.getByText("sha256:previous-release")).toBeInTheDocument();
    expect(screen.getByText("sha256:previous-bundle")).toBeInTheDocument();
    expect(screen.getAllByText(sourceDigest)).toHaveLength(2);
    expect(screen.getByRole("group", { name: "Candidate identity" })).toHaveTextContent("commit-2");
    expect(screen.getByRole("group", { name: "Candidate identity" })).toHaveTextContent("replace API and UI bundle");
    fireEvent.click(screen.getByText("Exact release and plan identities"));
    expect(screen.getByText("sha256:target / 7")).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Destination identity" })).toHaveTextContent("deployment-1");
    expect(screen.getByRole("group", { name: "Data change and compatibility" })).toHaveTextContent("preserve uploads");
    expect(screen.getByRole("group", { name: "Expected interruption" })).toHaveTextContent("brief restart");
    expect(screen.getByRole("group", { name: "Recovery plan" })).toHaveTextContent("restore prior bundle");
    expect(screen.getByRole("group", { name: "Recorded serving baseline" })).toHaveTextContent("deployment record only. Check current health separately");
    expect(screen.getByText(/reads the target’s active release pointer and bundle hash/)).toBeInTheDocument();
    expect(screen.getByText(/succeeded Test Genie receipt separately proves customer journey qualification/)).toBeInTheDocument();
    expect(await screen.findByText(/Confirm that the independent review/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Hold to authorize/ })).toBeDisabled();
    expect(screen.getByRole("link", { name: "Open this readiness review" })).toHaveAttribute("href","/?page=checks&app=landing-page-business-suite&profile=profile-a&review=review-1");
    preparedView.unmount();
    sessionStorage.clear();
    const deepLink = new URLSearchParams({
      cloud_candidate_id: "candidate-prepared",
      cloud_candidate_intent_id: "intent-prepared",
      cloud_artifact_manifest_digest: "appimage-manifest",
      cloud_qualification_receipt_id: "receipt-prepared",
      readiness_review_key: "review-1",
    });
    vi.mocked(readinessApi.getReview).mockResolvedValueOnce({...readyReview,evidence:[]});
    const incomplete = renderWithProviders(<ExistingCloudUpdateReview release={release} />, { initialEntries: [`/releases/r-1?${deepLink.toString()}`] });
    expect(await screen.findByText(/resolve missing or expired evidence/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Hold to authorize/ })).toBeDisabled();
    incomplete.unmount();
    renderWithProviders(<ExistingCloudUpdateReview release={release} />, { initialEntries: [`/releases/r-1?${deepLink.toString()}`] });
    await waitFor(() => expect(screen.getByText("sha256:plan")).toBeInTheDocument());
    expect(readinessApi.getReview).toHaveBeenCalledWith("review-1");
    expect(startRelease).not.toHaveBeenCalled();
    vi.mocked(startRelease).mockResolvedValue({ operation_id: "operation-cloud-1" } as never);
    const hold = screen.getByRole("button", { name: "Hold to authorize and start this exact update" });
    await waitFor(()=>expect(hold).toBeEnabled());
    expect(screen.getByLabelText("Payment model")).toHaveValue("subscription");
    expect(screen.getByLabelText("Audience")).toHaveValue("storefront");
    expect(readinessApi.prepareReview).toHaveBeenCalledWith(expect.objectContaining({facts:{...buildFacts,...declarations}}));
    fireEvent.click(hold);
    expect(startRelease).not.toHaveBeenCalled();
    fireEvent.keyDown(hold,{key:"Enter"});
    await waitFor(() => expect(readinessApi.approveReview).toHaveBeenCalled(), {timeout:2500});
    await waitFor(() => expect(startRelease).toHaveBeenCalledWith("profile-a", expect.objectContaining({
      candidate_id: "candidate-prepared",
      destination_revision_id: "destination-revision-1",
      readiness_review_key: "review-1",
      idempotency_key: "cloud-update:r-1:sha256:plan",
      cloud_existing_deployment_id: "deployment-1",
      cloud_target_id: "target-a",
      cloud_candidate_release_digest: sourceDigest,
      cloud_candidate_source_revision: "commit-2",
      cloud_reviewed_plan_digest: "sha256:plan",
    })));
    expect(vi.mocked(readinessApi.prepareReview).mock.calls[0]?.[0]?.existingCloudUpdatePreview).toMatchObject({candidateReleaseDigest:sourceDigest});
    expect(readinessApi.prepareReview).toHaveBeenCalledWith(expect.objectContaining({ scenario: "landing-page-business-suite", profileId: "profile-a", candidateId: "candidate-prepared", candidateCommit: "commit-2", artifactDigest: "appimage-manifest", destinationRevisionId: "destination-revision-1", targets: ["linux-x64"], policyVersion: 3 }));
  });
});
