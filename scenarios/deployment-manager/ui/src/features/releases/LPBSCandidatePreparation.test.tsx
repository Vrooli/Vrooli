import { qualifiedPackageFixture } from "./qualifiedPackage.fixture";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { readinessApi } from "../../api/readiness";
import { buildCloudCandidateRelease, createCandidateIntent, getCandidatePreparationContext, getCandidateQualification, listCloudCandidateReleases, startCandidateQualification, type Release } from "../../lib/api";
import { LPBSCandidatePreparation } from "./LPBSCandidatePreparation";

vi.mock("../../api/readiness", () => ({ readinessApi: { getReviewScope: vi.fn(), prepareReview: vi.fn(), approveReview: vi.fn() } }));
vi.mock("../../lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/api")>();
  return { ...actual, buildCloudCandidateRelease: vi.fn(), createCandidateIntent: vi.fn(), getCandidatePreparationContext: vi.fn(), getCandidateQualification: vi.fn(), listCloudCandidateReleases: vi.fn(), startCandidateQualification: vi.fn() };
});

const sourceDigest = "a".repeat(64);
const buildFacts = { declared_features:"true", declared_meters:"true", declared_enforcement:"true", packaged_platform:"true", persistent_storage:"true" };
const declarations = { customer_facing:"true", storefront_release:"true", commercial_release:"true", paid_release:"true", subscription_release:"true" };

const release: Release & {destination_revision: NonNullable<Release["destination_revision"]>} = {
  id: "release-lpbs", profile_id: "profile-lpbs", git_commit_hash: "commit-lpbs", release_version: "1.0.0", channel: "stable", status: "published",
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", candidate_id: "old-candidate", artifact_digest: "old-manifest",
  destination_revision_id: "destination-lpbs", authorization_epoch: 7,
  candidate: { candidate_id: "old-candidate", source_revision: "commit-lpbs", profile_revision: "old-profile-revision", build_inputs: { builder: "electron-builder-v1", linux_signer_ref: "gpg:old" }, dependency_lock_digest: "sha256:lock", policy_digest: "old-policy", capability_declaration: { support_owner: "team:support", incident_owner: "team:incident", customer_contact: "mailto:support@example.test", release_authority: "team:release", rollback_authority: "team:rollback", degraded_mode_authority: "runbook:degraded" }, artifacts: [{ target: { id: "linux-x64", platform: "linux", os: "linux", architecture: "x64", format: "appimage" }, immutable_ref: "old", digest: "old", size_bytes: 1, signature_digest: "old", signer_ref: "gpg:old" }] },
  destination_revision: { destination_revision_id: "destination-lpbs", kind: "lpbs", destination_id: "lpbs-prod", configuration_digest: "sha256:destination", channel: "stable" },
};

describe("LPBSCandidatePreparation", () => {
  afterEach(() => { cleanup(); sessionStorage.clear(); });

  it("materializes the exact clean S2C source, tracks the terminal Test Genie receipt, then prepares readiness", async () => {
    const checked=qualifiedPackageFixture({scenario:"landing-page-business-suite",profile:release.profile_id,candidate:"candidate-new",manifest:"artifact-manifest-new",source:sourceDigest,commit:"commit-updated",destination:"destination-lpbs",epoch:7,signer:"gpg:current-key"});
    vi.mocked(getCandidatePreparationContext).mockResolvedValue({ profile_id: "profile-lpbs", scenario: "landing-page-business-suite", profile_version: 4, profile_revision: "deployment-manager-profile:profile-lpbs:v4", policy_version: 3, policy_digest: "sha256:current-policy", linux_signer_ref: "gpg:current-key", signer_ref:"gpg:current-key", target: {id:"linux-x64", platform:"linux",os:"linux",architecture:"x64",format:"appimage"} });
    vi.mocked(listCloudCandidateReleases).mockImplementation(async (commit) => ({ source_commit: commit, source_dirty: false, candidates: [{ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",release_digest: sourceDigest, source_commit: commit, complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64), goos:"linux",goarch:"amd64" }] }));
    vi.mocked(createCandidateIntent).mockResolvedValue({ candidate_intent: { candidate_intent_id: "intent-new", created_at: "2026-01-01T00:00:00Z" }, candidate: { candidate_id: "candidate-new", artifact_manifest_digest: "artifact-manifest-new", created_at: "2026-01-01T00:00:00Z", candidate: { source_revision: "commit-updated", profile_revision: "deployment-manager-profile:profile-lpbs:v4", dependency_lock_digest: "sha256:lock", policy_digest: "sha256:current-policy", artifacts: [checked.artifact] } } });
    vi.mocked(startCandidateQualification).mockResolvedValue({ candidate_id: "candidate-new", candidate_intent_id: "intent-new", receipt: { receipt_id: "receipt-1", state: "RECEIPT_STATE_QUEUED", revision: 1 } });
    vi.mocked(getCandidateQualification).mockResolvedValue({ receipt: { ...checked.receipt, receipt_id: "receipt-1", state: "RECEIPT_STATE_SUCCEEDED", revision: 8, detail: "journey qualification passed" } });
    vi.mocked(readinessApi.getReviewScope).mockResolvedValue({ facts:buildFacts, declarations:{} } as never);
    vi.mocked(readinessApi.prepareReview).mockResolvedValue({ reviewKey: "review-lpbs", status: "agent_review", identity: { candidateId: "candidate-new", artifactDigest: "artifact-manifest-new" }, findings: [{ criterionId: "lpbs-journey-qualification", status: "passed", detail: "terminal Test Genie receipt" }] } as never);

    renderWithProviders(<LPBSCandidatePreparation release={release} />);
    fireEvent.change(await screen.findByLabelText("Candidate source commit"), { target: { value: "commit-updated" } });
    fireEvent.change(await screen.findByLabelText("Exact clean S2C release"), { target: { value: sourceDigest } });
    fireEvent.click(screen.getByLabelText(/Use immutable LPBS destination/));
    fireEvent.click(screen.getByRole("button", { name: "Build exact candidate" }));
    expect(await screen.findByText("artifact-manifest-new")).toBeInTheDocument();
    expect(createCandidateIntent).toHaveBeenCalledWith(expect.objectContaining({ sourceReleaseDigest: sourceDigest, candidateCommit: "commit-updated", expectedSignerRef: "gpg:current-key", destinationRevisionId: "destination-lpbs", authorizationEpoch: 7n, policyVersion: 3, policyDigest: "sha256:current-policy", profileRevision: "deployment-manager-profile:profile-lpbs:v4" }));

    fireEvent.click(screen.getByRole("button", { name: "Run Test Genie customer journey qualification" }));
    await screen.findByText(/journey qualification · Succeeded/i);
    expect(screen.getByText("journey qualification passed")).toBeInTheDocument();
    const prepare = screen.getByRole("button", { name: "Prepare readiness review from this candidate" });
    expect(prepare).toBeDisabled();
    fireEvent.change(await screen.findByLabelText("Audience"),{target:{value:"storefront"}});
    expect(prepare).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Payment model"),{target:{value:"subscription"}});
    fireEvent.click(prepare);
    await screen.findByText(/Readiness review · Agent review/);
    expect(startCandidateQualification).toHaveBeenCalledWith("candidate-new", "intent-new");
    expect(readinessApi.prepareReview).toHaveBeenCalledWith(expect.objectContaining({ facts:{ ...buildFacts,...declarations }, candidateId: "candidate-new", artifactDigest: "artifact-manifest-new", candidateCommit: "commit-updated", destinationRevisionId: "destination-lpbs", authorizationEpoch: 7n, targets: ["linux-x64"] }));
    expect(getCandidateQualification).toHaveBeenCalledWith("receipt-1");
  });

  it("uses DM's authenticated S2C build wrapper when no source release exists", async () => {
    let listed = 0;
    vi.mocked(getCandidatePreparationContext).mockResolvedValue({ profile_id: "profile-lpbs", scenario: "landing-page-business-suite", profile_version: 4, profile_revision: "deployment-manager-profile:profile-lpbs:v4", policy_version: 3, policy_digest: "sha256:current-policy", linux_signer_ref: "gpg:current-key", signer_ref:"gpg:current-key", target: {id:"linux-x64", platform:"linux",os:"linux",architecture:"x64",format:"appimage"} });
    vi.mocked(listCloudCandidateReleases).mockImplementation(async (commit) => {
      listed += 1;
      return { source_commit: commit, source_dirty: false, candidates: listed === 1 ? [{scenario_id:"web-console",source_snapshot:"pinned-git-commit",release_digest:"c".repeat(64),source_commit:commit,complete:true,built_at:"2026-01-01T00:00:00Z",bundle_sha256:"a".repeat(64),goos:"linux",goarch:"amd64"}] : [{ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",release_digest: sourceDigest, source_commit: commit, complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64), goos: "linux", goarch: "amd64" }] };
    });
    vi.mocked(buildCloudCandidateRelease).mockResolvedValue({ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",release_digest: sourceDigest, source_commit: "commit-lpbs", complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64), goos: "linux", goarch: "amd64" });
    renderWithProviders(<LPBSCandidatePreparation release={release} />);
    fireEvent.click(await screen.findByRole("button", { name: "Build exact S2C source release" }));
    await waitFor(() => expect(buildCloudCandidateRelease).toHaveBeenCalledWith("commit-lpbs", "landing-page-business-suite", "linux", "amd64"));
    await waitFor(() => expect(screen.getByLabelText("Exact clean S2C release")).toHaveValue(sourceDigest));
  });

  it("binds a Cloud candidate intent to the exact Cloud destination revision and epoch", async () => {
    vi.mocked(getCandidatePreparationContext).mockResolvedValue({ profile_id: "profile-lpbs", scenario: "landing-page-business-suite", profile_version: 4, profile_revision: "deployment-manager-profile:profile-lpbs:v4", policy_version: 3, policy_digest: "sha256:current-policy", linux_signer_ref: "gpg:current-key", signer_ref:"gpg:current-key", target: {id:"linux-x64", platform:"linux",os:"linux",architecture:"x64",format:"appimage"} });
    vi.mocked(listCloudCandidateReleases).mockResolvedValue({ source_commit: "commit-lpbs", source_dirty: false, candidates: [{ scenario_id:"landing-page-business-suite",source_snapshot:"pinned-git-commit",release_digest: sourceDigest, source_commit: "commit-lpbs", complete: true, built_at: "2026-01-01T00:00:00Z", bundle_sha256: "b".repeat(64), goos:"linux",goarch:"amd64" }] });
    vi.mocked(createCandidateIntent).mockResolvedValue({ candidate_intent: { candidate_intent_id: "intent-cloud", created_at: "2026-01-01T00:00:00Z" }, candidate: { candidate_id: "candidate-cloud", artifact_manifest_digest: "manifest-cloud", created_at: "2026-01-01T00:00:00Z", candidate: { source_revision: "commit-lpbs", profile_revision: "deployment-manager-profile:profile-lpbs:v4", dependency_lock_digest: "sha256:lock", policy_digest: "sha256:current-policy", artifacts: [] } } });
    const cloudRelease: Release = { ...release, id: "release-cloud", destination_revision_id: "destination-cloud", authorization_epoch: 11, destination_revision: { ...release.destination_revision, destination_revision_id: "destination-cloud", kind: "cloud", destination_id: "deployment-cloud" } };
    renderWithProviders(<LPBSCandidatePreparation release={cloudRelease} />);
    fireEvent.change(await screen.findByLabelText("Exact clean S2C release"), { target: { value: sourceDigest } });
    fireEvent.click(screen.getByLabelText(/Use immutable cloud destination/));
    fireEvent.click(screen.getByRole("button", { name: "Build exact candidate" }));
    await screen.findByText("manifest-cloud");
    expect(createCandidateIntent).toHaveBeenCalledWith(expect.objectContaining({ destinationRevisionId: "destination-cloud", authorizationEpoch: 11n, sourceReleaseDigest: sourceDigest }));
  });
});
