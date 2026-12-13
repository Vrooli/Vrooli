import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, expect, it, vi } from "vitest";
import type { Draft } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { ReviewRequestPanel } from "./ReviewRequestPanel";
import { strings } from "../consts/strings";

const mocks = vi.hoisted(() => ({ requestReview: vi.fn(), reconcileReview: vi.fn() }));
vi.mock("../api/proposals", () => ({ proposalsClient: mocks }));
vi.mock("../api/hubDecisionUrl", () => ({ useHubDecisionUrl: (id?: string) => id ? { status: "ready", url: `https://hub.example.test/asks/${id}` } : { status: "idle" } }));
afterEach(() => { cleanup(); localStorage.clear(); vi.clearAllMocks(); });
const draft = { id: "draft", revision: 3n, discarded: false, content: { sender: "sender@example.test", to: ["recipient@example.test"], cc: [], bcc: [], subject: "Hello", textBody: "Body", htmlBody: "" } } as unknown as Draft;

it("keeps the same reference after a lost response and recovers without submitting again", async () => {
  mocks.requestReview.mockRejectedValue(new Error("timeout"));
  mocks.reconcileReview.mockResolvedValue({ askId: "hub-ask", usable: true });
  const user = userEvent.setup();
  const view = render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  await user.type(screen.getByLabelText("Why is this email needed?"), "Relevant context");
  await user.type(screen.getByLabelText("Verification details"), "Address not checked");
  await user.type(screen.getByLabelText("Follow-up owner"), "Owner");
  await user.type(screen.getByLabelText(strings.followUpRun.label), "run-123");
  await user.type(screen.getByLabelText("What happens on reply?"), "Read it");
  await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
  const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
  await user.click(screen.getByRole("button", { name: "Request review" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("may have reached Notification Hub");
  const sent = mocks.requestReview.mock.calls[0]?.[0];
  expect(sent).toEqual(expect.objectContaining({ accountId: "account", draftId: "draft", draftRevision: 3n, verificationStatus: "unverified", why: "Relevant context", notifyAccountOwner: true, followUpAgentRunId: "run-123" }));
  view.unmount();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  expect(screen.getByText(sent.proposalId)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Request review" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Check review status" }));
  await waitFor(() => expect(mocks.reconcileReview).toHaveBeenCalledWith({ accountId: "account", proposalId: sent.proposalId }));
  expect(await screen.findByText(/A decision is still required/)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "hubLink.open" })).toHaveAttribute("href", "https://hub.example.test/asks/hub-ask");
  expect(mocks.requestReview).toHaveBeenCalledTimes(1);
});

it("prevents review while the editor has unsaved changes", () => {
  render(<ReviewRequestPanel account="account" draft={draft} dirty busy={false} />);
  expect(screen.getByRole("button", { name: "Request review" })).toBeDisabled();
  expect(screen.getByText("Save your changes before requesting review.")).toBeInTheDocument();
});

it("allows the account-owner alert to be omitted from review terms", async () => {
  mocks.requestReview.mockResolvedValue({ askId: "ask", usable: true });
  const user = userEvent.setup();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  await user.type(screen.getByLabelText("Why is this email needed?"), "Context");
  await user.type(screen.getByLabelText("Verification details"), "Not checked");
  await user.type(screen.getByLabelText("Follow-up owner"), "Team");
  await user.type(screen.getByLabelText("What happens on reply?"), "Review");
  await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
  const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
  await user.click(screen.getByLabelText(strings.replyNotice.choice));
  await user.click(screen.getByRole("button", { name: "Request review" }));
  await waitFor(() => expect(mocks.requestReview).toHaveBeenCalledWith(expect.objectContaining({ notifyAccountOwner: false })));
});

it("includes selected files as review-only evidence", async () => {
  mocks.requestReview.mockResolvedValue({ askId: "ask", usable: true });
  const digest = vi.spyOn(crypto.subtle, "digest").mockResolvedValue(new Uint8Array(32).buffer);
  try {
    const user = userEvent.setup();
    render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
    await user.type(screen.getByLabelText("Why is this email needed?"), "Context");
    await user.type(screen.getByLabelText("Verification details"), "Not checked");
    await user.type(screen.getByLabelText("Follow-up owner"), "Owner");
    await user.type(screen.getByLabelText("What happens on reply?"), "Read it");
    await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
    const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
    const file = new File(["evidence"], "reference.txt", { type: "text/plain" });
    Object.defineProperty(file, "arrayBuffer", { value: async () => new TextEncoder().encode("evidence").buffer });
    const filesButton = screen.getByRole("button", { name: strings.reviewFiles.label });
    const fileInput = filesButton.closest("[data-rcl-file-upload]")?.querySelector<HTMLInputElement>('input[type="file"]');
    if (!fileInput) throw new Error("FileUpload input was not rendered");
    await user.upload(fileInput, file);
    expect(screen.getByText("reference.txt")).toBeInTheDocument();
    expect(screen.getByText(strings.reviewFiles.explanation)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Request review" }));
    await waitFor(() => expect(mocks.requestReview).toHaveBeenCalled());
    const selected = mocks.requestReview.mock.calls[0]?.[0].reviewFiles[0];
    expect(selected).toEqual(expect.objectContaining({ name: "reference.txt", ref: "review-1", sha256: "0".repeat(64), mediaType: "text/plain" }));
    expect(Array.from(selected.content as Uint8Array)).toEqual(Array.from(new TextEncoder().encode("evidence")));
  } finally { digest.mockRestore(); }
});

it("does not overwrite an unreadable review reference", () => {
  localStorage.setItem("vrooli-mail.review.account.draft", "{broken");
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  expect(screen.getByRole("alert")).toHaveTextContent("cannot be read");
  expect(screen.getByRole("button", { name: "Request review" })).toBeDisabled();
  expect(localStorage.getItem("vrooli-mail.review.account.draft")).toBe("{broken");
  expect(mocks.requestReview).not.toHaveBeenCalled();
});

it("discovers a reference created after the editor opened before submitting", async () => {
  const user = userEvent.setup();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  await user.type(screen.getByLabelText("Why is this email needed?"), "Context");
  await user.type(screen.getByLabelText("Verification details"), "Not checked");
  await user.type(screen.getByLabelText("Follow-up owner"), "Owner");
  await user.type(screen.getByLabelText("What happens on reply?"), "Read it");
  await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
  const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
  localStorage.setItem("vrooli-mail.review.account.draft", JSON.stringify({ proposalId: "other-view", revision: "3" }));
  await user.click(screen.getByRole("button", { name: "Request review" }));
  expect(screen.getByText("other-view")).toBeInTheDocument();
  expect(mocks.requestReview).not.toHaveBeenCalled();
});

it("lets the operator correct a definitively rejected request without losing the entered context", async () => {
  mocks.requestReview.mockRejectedValue(new ConnectError("invalid", Code.InvalidArgument));
  const user = userEvent.setup();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  await user.type(screen.getByLabelText("Why is this email needed?"), "Context stays here");
  await user.type(screen.getByLabelText("Verification details"), "Not checked");
  await user.type(screen.getByLabelText("Follow-up owner"), "Owner");
  await user.type(screen.getByLabelText("What happens on reply?"), "Read it");
  await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
  const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
  await user.click(screen.getByRole("button", { name: "Request review" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("invalid");
  expect(screen.getByLabelText("Why is this email needed?")).toHaveValue("Context stays here");
  expect(screen.getByRole("button", { name: "Request review" })).toBeEnabled();
  expect(localStorage.getItem("vrooli-mail.review.account.draft")).toBeNull();
});

it("preserves an earlier reference when starting review of a changed revision", async () => {
  const old = { proposalId: "old-reference", revision: "2" };
  localStorage.setItem("vrooli-mail.review.account.draft", JSON.stringify(old));
  const user = userEvent.setup();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  expect(screen.getByText(/does not cover the current version/)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Review current revision" }));
  expect(JSON.parse(localStorage.getItem("vrooli-mail.review.account.draft.revision.2") ?? "null")).toEqual(old);
  expect(screen.getByRole("button", { name: "Request review" })).toBeEnabled();
});

it("retries only the identical request and keeps uncertainty if the retry is rejected", async () => {
  mocks.requestReview.mockRejectedValueOnce(new Error("lost response")).mockRejectedValueOnce(new ConnectError("denied", Code.PermissionDenied));
  const user = userEvent.setup();
  render(<ReviewRequestPanel account="account" draft={draft} dirty={false} busy={false} />);
  await user.type(screen.getByLabelText("Why is this email needed?"), "Context");
  await user.type(screen.getByLabelText("Verification details"), "Not checked");
  await user.type(screen.getByLabelText("Follow-up owner"), "Owner");
  await user.type(screen.getByLabelText("What happens on reply?"), "Read it");
  await user.type(screen.getByLabelText("What happens without a reply?"), "Wait");
  const future = new Date(Date.now() + 86400000); const local = new Date(future.getTime() - future.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  fireEvent.change(screen.getByLabelText("Decision deadline"), { target: { value: local } });
  await user.click(screen.getByRole("button", { name: "Request review" }));
  await user.click(await screen.findByRole("button", { name: "Retry same review request" }));
  await waitFor(() => expect(mocks.requestReview).toHaveBeenCalledTimes(2));
  expect(mocks.requestReview.mock.calls[1]?.[0]).toEqual(mocks.requestReview.mock.calls[0]?.[0]);
  expect(await screen.findByRole("alert")).toHaveTextContent("may have reached Notification Hub");
  expect(localStorage.getItem("vrooli-mail.review.account.draft")).not.toBeNull();
});
