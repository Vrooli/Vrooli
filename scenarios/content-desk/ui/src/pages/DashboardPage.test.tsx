import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "@vrooli/api-base/testing";
import { strings } from "../consts/strings";
import { DashboardPage, editorShapeForPostType } from "./DashboardPage";

const mocks = vi.hoisted(() => ({
  listDrafts: vi.fn(),
  getReleaseReadiness: vi.fn(),
  listReleaseTargets: vi.fn(),
  approveDraft: vi.fn(),
	getDraftCurrentRevision: vi.fn(),
	updateDraftBody: vi.fn(),
	attachReleasedAsset: vi.fn(),
	listDraftAttachments: vi.fn(),
	 submitReleaseDraft: vi.fn(),
	commissionAgentWork: vi.fn(),
  listClaims: vi.fn(),
  listDraftClaims: vi.fn(),
  citeClaim: vi.fn(),
  verifyClaim: vi.fn(),
	getClaimCoverage: vi.fn(),
	listClaimProposals: vi.fn(),
	extractClaimProposals: vi.fn(),
	decideClaimProposal: vi.fn(),
  listReviewRuns: vi.fn(),
	listPublishRecords: vi.fn(),
	listRemediations: vi.fn(),
	createRemediation: vi.fn(),
	resolveRemediation: vi.fn(),
}));

vi.mock("../api/artifacts", () => ({ artifactsClient: { getReleaseReadiness: mocks.getReleaseReadiness, listReleaseTargets: mocks.listReleaseTargets, listDrafts: mocks.listDrafts, approveDraft: mocks.approveDraft, getDraftCurrentRevision: mocks.getDraftCurrentRevision, updateDraftBody: mocks.updateDraftBody, submitReleaseDraft: mocks.submitReleaseDraft, attachReleasedAsset: mocks.attachReleasedAsset, listDraftAttachments: mocks.listDraftAttachments, commissionAgentWork: mocks.commissionAgentWork } }));
vi.mock("../api/claims", () => ({ claimsClient: { listClaims: mocks.listClaims, listDraftClaims: mocks.listDraftClaims, citeClaim: mocks.citeClaim, verifyClaim: mocks.verifyClaim, getClaimCoverage: mocks.getClaimCoverage, listClaimProposals: mocks.listClaimProposals, extractClaimProposals: mocks.extractClaimProposals, decideClaimProposal: mocks.decideClaimProposal } }));
vi.mock("../api/review", () => ({ reviewClient: { listReviewRuns: mocks.listReviewRuns } }));
vi.mock("../api/ledger", () => ({ ledgerClient: { listPublishRecords: mocks.listPublishRecords, listRemediations: mocks.listRemediations, createRemediation: mocks.createRemediation, resolveRemediation: mocks.resolveRemediation } }));

describe("DashboardPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.history.replaceState({}, "", "/");
    mocks.listDrafts.mockResolvedValue({ drafts: [] });
    mocks.approveDraft.mockResolvedValue({});
	mocks.getDraftCurrentRevision.mockResolvedValue({ currentRevision: { revisionId: "rev-default", body: "" } });
    mocks.updateDraftBody.mockResolvedValue({});
		mocks.attachReleasedAsset.mockResolvedValue({ attachment: { id: "attachment-1" } });
		mocks.listDraftAttachments.mockResolvedValue({ attachments: [] });
		mocks.submitReleaseDraft.mockResolvedValue({ releaseId: "release-1", actionId: "action-1", releaseStatus: "queued" });
		mocks.commissionAgentWork.mockResolvedValue({ commissionId: "commission-1", taskId: "task-1", runId: "run-1", status: "RUN_STATUS_QUEUED" });
    mocks.listClaims.mockResolvedValue({ claims: [] });
    mocks.listDraftClaims.mockResolvedValue({ claims: [] });
    mocks.citeClaim.mockResolvedValue({});
    mocks.verifyClaim.mockResolvedValue({});
		mocks.getClaimCoverage.mockResolvedValue({ supportedSpans: [], uncoveredSpans: [] });
		mocks.listClaimProposals.mockResolvedValue({ proposals: [] });
		mocks.extractClaimProposals.mockResolvedValue({ proposals: [] });
		mocks.decideClaimProposal.mockResolvedValue({ proposal: {} });
    mocks.listReviewRuns.mockResolvedValue({ reviewRuns: [] });
		mocks.listPublishRecords.mockResolvedValue({ publishRecords: [] });
		mocks.listRemediations.mockResolvedValue({ remediations: [] });
		mocks.createRemediation.mockResolvedValue({ remediation: { id: "remediation-1" } });
		mocks.resolveRemediation.mockResolvedValue({ remediation: { id: "remediation-1", status: "resolved" } });
  });

  it("resumes the exact draft id from a Review route query", async () => {
    window.history.replaceState({}, "", "/review?draft=draft-query-target");
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-query-target", status: "reviewed", campaignId: "", body: "Exact review body" }] });
    renderWithProviders(<DashboardPage />, { withoutRouter: true });

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    expect(await screen.findByLabelText("Draft body")).toHaveValue("Exact review body");
  });

  it("accepts Review's selected draft ID directly rather than depending on browser URL state", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [
      { id: "draft-other", status: "reviewed", campaignId: "", body: "Other body" },
      { id: "draft-selected", status: "reviewed", campaignId: "", body: "Selected exact body" },
    ] });
    renderWithProviders(<DashboardPage initialSelectedDraftId="draft-selected" />, { withoutRouter: true });
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    expect(await screen.findByLabelText("Draft body")).toHaveValue("Selected exact body");
  });

  it("preserves an empty Review selection instead of approving the workbench's first unrelated draft", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-unopened", status: "reviewed", campaignId: "", body: "Not opened in Review" }] });
    renderWithProviders(<DashboardPage preserveEmptySelection />, { withoutRouter: true });
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-unopened");
    expect(screen.queryByLabelText("Draft body")).not.toBeInTheDocument();
    expect(screen.getByText("Select a draft to inspect it.")).toBeInTheDocument();
  });

  // [REQ:CONTENTD-P0-014]
  it("[CONTENTD-P0-014] loads the queue and enables approval only when every displayed gate passes", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-1", status: "reviewed", campaignId: "campaign-1", body: "Approved content" }] });
    mocks.listClaims.mockResolvedValue({ claims: [{ id: "claim-1", statement: "Verified statement", verificationStatus: "verified" }] });
    mocks.listDraftClaims.mockResolvedValue({ claims: [{ id: "claim-1", statement: "Verified statement", verificationStatus: "verified" }] });
    mocks.listReviewRuns.mockResolvedValue({ reviewRuns: [{ id: "review-1", draftId: "draft-1", outcome: "passed" }] });
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));

    await screen.findByText("draft-1");
    expect(screen.getByRole("button", { name: "Approve draft" })).toBeEnabled();
    expect(screen.getByLabelText("Draft body")).toHaveValue("Approved content");
    expect(mocks.listDrafts).toHaveBeenCalledWith({});
  });

  it("submits operator approval and refreshes the ledger queue", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-approve", status: "reviewed", campaignId: "campaign-1", body: "Ready" }] });
    mocks.getDraftCurrentRevision.mockResolvedValue({ currentRevision: { revisionId: "rev-1", body: "Ready" } });
    mocks.listClaims.mockResolvedValue({ claims: [] });
    mocks.listReviewRuns.mockResolvedValue({ reviewRuns: [{ id: "review-approve", draftId: "draft-approve", outcome: "passed" }] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-approve");
    fireEvent.click(screen.getByRole("button", { name: "Approve draft" }));
    await waitFor(() => expect(mocks.approveDraft).toHaveBeenCalledWith({ id: "draft-approve", expectedRevisionId: "rev-1", expectedBody: "Ready", identityId: "", lane: "" }));
  });

  it("[CONTENTD-P1-005] requires a fresh account check, exact wording and destination preview before approval", async () => {
    const draft = { id: "draft-target", status: "reviewed", campaignId: "campaign-1", body: "Ready" };
    const preview = { draftId: draft.id, campaignId: draft.campaignId, draftRevisionId: "revision", title: "", body: "Ready", attachments: [], editorialPackageId: "wording" };
    const state = { workScope: "production", execution: "not_requested", reasons: [], preview };
    const target = { identityId: "publisher", label: "Studio", destination: "owned", lane: "launch", route: "manual", eligibility: "eligible" };
    const exact = { ...preview, ...target, packageDigest: "exact", visibility: "public" };
    mocks.listDrafts.mockResolvedValue({ drafts: [draft] });
    mocks.getReleaseReadiness.mockResolvedValueOnce(state).mockResolvedValueOnce({ ...state, decision: "needs_decision", preview: exact })
      .mockResolvedValueOnce({ ...state, decision: "ready_for_handoff", preview: { ...exact, decisionId: "decision" } });
    mocks.listReleaseTargets.mockResolvedValue({ targets: [target] });
    mocks.approveDraft.mockResolvedValue({ decisionId: "decision", packageDigest: "exact" });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    fireEvent.click(await screen.findByRole("button", { name: strings.pages.placement.inspect }));
    fireEvent.change(await screen.findByLabelText(strings.pages.placement.account), { target: { value: "0" } });
    fireEvent.change(screen.getByLabelText(strings.pages.placement.start), { target: { value: "2050-01-10T08:00" } });
    fireEvent.change(screen.getByLabelText(strings.pages.placement.end), { target: { value: "2050-01-10T09:00" } });
    fireEvent.click(screen.getByRole("button", { name: strings.pages.placement.preview }));
    expect(await screen.findByRole("button", { name: strings.pages.placement.approve })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: strings.pages.placement.expand }));
    fireEvent.click(screen.getByRole("button", { name: strings.pages.placement.approve }));
    await waitFor(() => expect(mocks.approveDraft).toHaveBeenCalledWith({ id: draft.id, expectedRevisionId: "revision", expectedBody: "Ready", expectedPackageDigest: "exact",
      intent: expect.objectContaining({ identityId: "publisher", lane: "launch", destination: "owned", editorialPackageId: "wording", scheduledAt: "2050-01-10T08:00:00Z" }) }));
    expect(mocks.submitReleaseDraft).not.toHaveBeenCalled();
  });

  it("[CONTENTD-P1-006] replays the original submission after a lost acknowledgement", async () => {
    const draft = { id: "draft-release", status: "approved", campaignId: "campaign-1", body: "Ready" };
    const preview = { draftId: draft.id, campaignId: draft.campaignId, draftRevisionId: "revision", title: "", body: "Ready", attachments: [], packageDigest: "exact", identityId: "publisher", decisionId: "decision" };
    const state = { workScope: "production", execution: "unconfirmed", reasons: [], preview, handoffKey: "original-key", receiptRevisionId: "revision", receiptPackageDigest: "exact" };
    mocks.listDrafts.mockResolvedValue({ drafts: [draft] });
    mocks.getReleaseReadiness.mockResolvedValueOnce(state).mockResolvedValueOnce({ ...state, execution: "submitted" });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    fireEvent.click(await screen.findByRole("button", { name: strings.pages.placement.inspect }));
    fireEvent.click(await screen.findByRole("button", { name: strings.pages.placement.expand }));
    fireEvent.click(screen.getByRole("button", { name: strings.pages.placement.retry }));
    await waitFor(() => expect(mocks.submitReleaseDraft).toHaveBeenCalledWith({ id: draft.id, draftRevisionId: "revision", decisionId: "decision", packageDigest: "exact", idempotencyKey: "original-key" }));
    expect(await screen.findByText(strings.pages.placement.receipt)).toBeInTheDocument();
  });

  it("[CONTENTD-P1-013] records and resolves a contamination remediation", async () => {
		mocks.listRemediations.mockResolvedValue({ remediations: [{ id: "remediation-open", publishRecordId: "publish-1", kind: "retract", note: "stale claim", status: "open" }] });
		renderWithProviders(<DashboardPage />);
		fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
		await screen.findByText("stale claim");
		fireEvent.click(screen.getByRole("button", { name: "Resolve remediation" }));
		await waitFor(() => expect(mocks.resolveRemediation).toHaveBeenCalledWith({ id: "remediation-open" }));
		fireEvent.change(screen.getByLabelText("Remediation publish record"), { target: { value: "publish-2" } });
		fireEvent.change(screen.getByLabelText("Remediation note"), { target: { value: "correction link" } });
		fireEvent.click(screen.getByRole("button", { name: "Record remediation" }));
		await waitFor(() => expect(mocks.createRemediation).toHaveBeenCalledWith({ publishRecordId: "publish-2", kind: "correct_in_place", note: "correction link" }));
	});

  it("[CONTENTD-P1-012] presents supported and uncovered spans in accessible text", async () => {
		mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-coverage", status: "drafting", campaignId: "campaign-1", body: "Claim text" }] });
		mocks.getClaimCoverage.mockResolvedValue({ supportedSpans: [{ start: 0, end: 5, claimId: "claim-1", supported: true }], uncoveredSpans: [{ start: 5, end: 10, supported: false }] });
		renderWithProviders(<DashboardPage />);
		fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
		await screen.findByText(/1 supported span; 1 uncovered span/i);
		expect(screen.getByText(/Review uncovered assertions before approval/i)).toBeInTheDocument();
		expect(mocks.getClaimCoverage).toHaveBeenCalledWith({ draftId: "draft-coverage", body: "Claim text" });
	});

  it("saves an editable operator revision through the artifact API", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-edit", status: "drafting", campaignId: "campaign-1", body: "Before" }] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-edit");
    fireEvent.change(screen.getByLabelText("Draft body"), { target: { value: "After" } });
    fireEvent.click(screen.getByRole("button", { name: "Save revision" }));
    await waitFor(() => expect(mocks.updateDraftBody).toHaveBeenCalledWith({ id: "draft-edit", body: "After" }));
  });

	it("[CONTENTD-P1-007] presents extracted text as review-only proposals", async () => {
		mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-extract", status: "drafting", campaignId: "campaign-1", body: "Vrooli has a typed API." }] });
		mocks.extractClaimProposals.mockResolvedValue({ proposals: [{ id: "proposal-1", statement: "Vrooli has a typed API.", status: "proposed" }] });
		mocks.listClaimProposals.mockResolvedValue({ proposals: [{ id: "proposal-1", statement: "Vrooli has a typed API.", status: "accepted" }] });
		renderWithProviders(<DashboardPage />);
		fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
		await screen.findByText("draft-extract");
		fireEvent.click(screen.getByRole("button", { name: "Extract claim proposals" }));
		fireEvent.click(await screen.findByRole("button", { name: "Accept proposal" }));
		await waitFor(() => expect(mocks.decideClaimProposal).toHaveBeenCalledWith({ id: "proposal-1", status: "accepted" }));
	});

	it("[CONTENTD-P1-009] attaches a released Asset Studio reference with accessible metadata", async () => {
		mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-asset", status: "drafting", campaignId: "campaign-1", body: "Image draft" }] });
		renderWithProviders(<DashboardPage />);
		fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
		await screen.findByText("draft-asset");
		mocks.getDraftCurrentRevision.mockResolvedValueOnce({ currentRevision: { revisionId: "rev-asset", bodySha256: "hash", body: "Image draft" } });
    fireEvent.click(screen.getByRole("button", {name:strings.pages.content.manageAssetReferences}));
    fireEvent.change(await screen.findByLabelText(strings.pages.content.assetId), { target: { value: "asset-1" } });
		fireEvent.change(screen.getByLabelText(strings.pages.content.assetAltText), { target: { value: "A descriptive image" } });
		fireEvent.click(screen.getByRole("button", { name: strings.pages.content.attachReleasedAsset }));
		await waitFor(() => expect(mocks.attachReleasedAsset).toHaveBeenCalledWith({ guard: { draftId: "draft-asset", revisionId: "rev-asset", bodySha256: "hash", idempotencyKey: expect.any(String) }, draftId: "draft-asset", assetId: "asset-1", role: "hero", aspectRatio: "16:9", altText: "A descriptive image", position: 0 }));
	});

  // [REQ:CONTENTD-P1-010]
  it("[CONTENTD-P1-010] selects thread and long-form guidance from the draft post type", async () => {
    expect(editorShapeForPostType("thread")).toBe("thread");
    expect(editorShapeForPostType("long-form")).toBe("long-form");
    expect(editorShapeForPostType("dev-log")).toBe("standard");
    mocks.listDrafts.mockResolvedValue({ drafts: [
      { id: "draft-thread", status: "drafting", campaignId: "campaign-1", postTypeId: "thread", body: "First post\n\nSecond post" },
      { id: "draft-long", status: "drafting", campaignId: "campaign-1", postTypeId: "long-form", body: "Essay" },
    ] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await waitFor(() => expect(screen.getByRole("region", { name: "Thread authoring guidance" })).toHaveTextContent("Post 1: 10/280 characters"));
    fireEvent.click(screen.getByRole("button", { name: /draft-long/i }));
    expect(await screen.findByRole("region", { name: "Long-form authoring guidance" })).toHaveTextContent("Reserve a banner image slot");
  });

  it("attaches a shared claim to the selected draft's exact body span", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-cite", status: "drafting", campaignId: "campaign-1", body: "Claim text" }] });
    mocks.listClaims.mockResolvedValue({ claims: [{ id: "claim-cite", statement: "Claim text", verificationStatus: "asserted" }] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-cite");
    fireEvent.change(screen.getByLabelText("Claim to cite"), { target: { value: "claim-cite" } });
    fireEvent.change(screen.getByLabelText("Claim span end"), { target: { value: "10" } });
    fireEvent.click(screen.getByRole("button", { name: "Attach claim" }));
    await waitFor(() => expect(mocks.citeClaim).toHaveBeenCalledWith({ draftId: "draft-cite", claimId: "claim-cite", spanStart: 0, spanEnd: 10, body: "Claim text" }));
  });

  it("runs verification for an unverified cited claim", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-verify", status: "reviewed", campaignId: "campaign-1", body: "Claim" }] });
    mocks.listDraftClaims.mockResolvedValue({ claims: [{ id: "claim-verify", statement: "Claim", verificationStatus: "asserted" }] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByRole("button", { name: "Verify claim" });
    fireEvent.click(screen.getByRole("button", { name: "Verify claim" }));
    await waitFor(() => expect(mocks.verifyClaim).toHaveBeenCalledWith({ id: "claim-verify" }));
  });

  it("explains every approval blocker for an incomplete draft", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-2", status: "editing", campaignId: "campaign-2" }] });
    mocks.listClaims.mockResolvedValue({ claims: [{ id: "claim-2", statement: "Needs review", verificationStatus: "stale" }] });
    mocks.listDraftClaims.mockResolvedValue({ claims: [{ id: "claim-2", statement: "Needs review", verificationStatus: "stale" }] });
    mocks.listReviewRuns.mockResolvedValue({ reviewRuns: [{ id: "review-2", draftId: "draft-2", outcome: "failed" }] });
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));

    await screen.findByText("Claim claim-2 is stale.");
    expect(screen.getByText("Draft must complete review before approval.")).toBeInTheDocument();
    expect(screen.getByText("A review run has blocking verdicts.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve draft" })).toBeDisabled();
  });

  it("renders empty queue and inspector states after a successful refresh", async () => {
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));

    await screen.findByText("No drafts are queued.");
    expect(screen.getByText("Select a draft to inspect it.")).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Select claim" })).toBeInTheDocument();
		expect(screen.getByText("No publish records yet.")).toBeInTheDocument();
  });

	it("shows published history in the desk inspector", async () => {
		mocks.listPublishRecords.mockResolvedValue({ publishRecords: [{ id: "record-1", draftId: "draft-published", publishedUrl: "https://example.test/post", platformPostId: "post-1" }] });
		renderWithProviders(<DashboardPage />);
		fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
		await screen.findByRole("link", { name: "post-1" });
		expect(screen.getByRole("link", { name: "post-1" })).toHaveAttribute("href", "https://example.test/post");
	});

  it("surfaces a load failure", async () => {
    mocks.listDrafts.mockRejectedValue(new Error("desk unavailable"));
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));

    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("desk unavailable"));
  });

  it("surfaces an operator approval refusal instead of silently publishing", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-refused", status: "reviewed", campaignId: "campaign-1", body: "Ready" }] });
    mocks.getDraftCurrentRevision.mockResolvedValue({ currentRevision: { revisionId: "rev-refused", body: "Ready" } });
    mocks.listReviewRuns.mockResolvedValue({ reviewRuns: [{ id: "review-refused", draftId: "draft-refused", outcome: "passed" }] });
    mocks.approveDraft.mockRejectedValue(new Error("operator approval required"));
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-refused");
    fireEvent.click(screen.getByRole("button", { name: "Approve draft" }));

    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("operator approval required"));
  });

  it("refuses approval when the selected body no longer matches the current revision", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-stale-approval", status: "reviewed", body: "Displayed wording" }] });
    mocks.getDraftCurrentRevision.mockResolvedValue({ currentRevision: { revisionId: "rev-new", body: "Changed wording" } });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-stale-approval");
    fireEvent.click(screen.getByRole("button", { name: "Approve draft" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Draft content changed");
    expect(mocks.approveDraft).not.toHaveBeenCalled();
  });

  it("retains a visible error when attaching or verifying evidence fails", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-evidence-error", status: "drafting", campaignId: "campaign-1", body: "Claim text" }] });
    mocks.listClaims.mockResolvedValue({ claims: [{ id: "claim-error", statement: "Claim text", verificationStatus: "asserted" }] });
    mocks.listDraftClaims.mockResolvedValue({ claims: [{ id: "claim-error", statement: "Claim text", verificationStatus: "asserted" }] });
    mocks.citeClaim.mockRejectedValue(new Error("citation span is invalid"));
    mocks.verifyClaim.mockRejectedValue(new Error("check runner unavailable"));
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-evidence-error");
    fireEvent.change(screen.getByLabelText("Claim to cite"), { target: { value: "claim-error" } });
    fireEvent.change(screen.getByLabelText("Claim span end"), { target: { value: "10" } });
    fireEvent.click(screen.getByRole("button", { name: "Attach claim" }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("citation span is invalid"));

    fireEvent.click(screen.getByRole("button", { name: "Verify claim" }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("check runner unavailable"));
  });

  it("surfaces a failed revision save and keeps the draft selected", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-save-error", status: "drafting", campaignId: "campaign-1", body: "Before" }] });
    mocks.updateDraftBody.mockRejectedValue(new Error("revision conflict"));
    renderWithProviders(<DashboardPage />);

    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-save-error");
    fireEvent.change(screen.getByLabelText("Draft body"), { target: { value: "After" } });
    fireEvent.click(screen.getByRole("button", { name: "Save revision" }));

    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("revision conflict"));
    expect(screen.getByLabelText("Draft body")).toHaveValue("After");
  });

  it("[CONTENTD-P1-011] commissions only a governed, editable workbench suggestion", async () => {
    mocks.listDrafts.mockResolvedValue({ drafts: [{ id: "draft-agent", status: "drafting", campaignId: "campaign-1", body: "Draft" }] });
    renderWithProviders(<DashboardPage />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh desk" }));
    await screen.findByText("draft-agent");
    fireEvent.click(screen.getByRole("button", { name: "Find evidence" }));
    await waitFor(() => expect(mocks.commissionAgentWork).toHaveBeenCalledWith({ draftId: "draft-agent", action: "evidence-hunt" }));
    expect(screen.getByText(/run-1 was commissioned for evidence-hunt/i)).toBeInTheDocument();
  });
});
