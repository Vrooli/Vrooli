import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { Draft } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { SendApprovedPanel } from "./SendApprovedPanel";

const mocks = vi.hoisted(() => ({ sendApproved: vi.fn(), reconcileSend: vi.fn(), describe: vi.fn() }));
vi.mock("../api/proposals", () => ({ proposalsClient: mocks }));
vi.mock("../api/drafts", () => ({ draftsClient: { describeAttachments: mocks.describe } }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { cleanup(); localStorage.clear(); vi.restoreAllMocks(); vi.resetAllMocks(); });
const draft = { id: "draft", revision: 3n, discarded: false, content: { sender: "sender@example.test", to: ["to@example.test"], cc: [], bcc: [], subject: "Hello", textBody: "Body", htmlBody: "", attachmentRefs: [] } } as unknown as Draft;
const panel = (dirty = false) => <SendApprovedPanel account="account" draft={draft} proposal="proposal" reviewedRevision="3" dirty={dirty} busy={false} />;

it("requires attachment metadata before allowing a reviewed send", async () => {
  const withFile = { ...draft, content: { ...draft.content, attachmentRefs: ["ref"] } } as Draft;
  mocks.describe.mockRejectedValue(new Error("unavailable"));
  const view = render(<SendApprovedPanel account="account" draft={withFile} proposal="proposal" reviewedRevision="3" dirty={false} busy={false} />);
  expect(await screen.findByRole("alert")).toHaveTextContent(en.outgoingFiles.unavailable);
  expect(screen.getByRole("button", { name: en.sendApproved.send })).toBeDisabled();
  view.unmount();
  mocks.describe.mockResolvedValue({ attachments: [{ ref: "ref", filename: "offer.txt", mediaType: "text/plain", sizeBytes: 9n, sha256: "a".repeat(64) }] });
  render(<SendApprovedPanel account="account" draft={withFile} proposal="proposal" reviewedRevision="3" dirty={false} busy={false} />);
  await waitFor(() => expect(screen.getByRole("button", { name: en.sendApproved.send })).toBeEnabled());
  expect(screen.getByText("offer.txt")).toBeInTheDocument();
  expect(mocks.sendApproved).not.toHaveBeenCalled();
});

it("retains one command after a lost send response and only reconciles after reload", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  mocks.sendApproved.mockRejectedValue(new Error("timeout"));
  mocks.reconcileSend.mockResolvedValue({ providerMessageId: "message", providerThreadId: "thread" });
  const user = userEvent.setup(); const view = render(panel());
  await user.click(screen.getByRole("button", { name: "Send if approved" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("may have been submitted");
  const sent = mocks.sendApproved.mock.calls[0]?.[0];
  expect(sent).toEqual(expect.objectContaining({ accountId: "account", proposalId: "proposal", commandId: expect.any(String) }));
  view.unmount(); render(panel());
  expect(screen.queryByRole("button", { name: "Send if approved" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Check delivery status" }));
  await waitFor(() => expect(mocks.reconcileSend).toHaveBeenCalledWith({ accountId: "account", commandId: sent.commandId }));
  expect(await screen.findByText(en.sendApproved.sent)).toBeInTheDocument();
  expect(mocks.sendApproved).toHaveBeenCalledTimes(1);
});

it("requires explicit confirmation and prevents submission with unsaved edits", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  const user = userEvent.setup(); const view = render(panel(true));
  expect(screen.getByRole("button", { name: "Send if approved" })).toBeDisabled();
  view.rerender(panel()); await user.click(screen.getByRole("button", { name: "Send if approved" }));
  expect(confirm).toHaveBeenCalledOnce(); expect(mocks.sendApproved).not.toHaveBeenCalled();
});

it("fails closed when the delivery reference cannot be parsed", () => {
  localStorage.setItem("vrooli-mail.delivery.account.proposal", "{broken"); render(panel());
  expect(screen.getByRole("button", { name: "Send if approved" })).toBeDisabled();
  expect(screen.getByRole("alert")).toHaveTextContent("cannot be stored or read");
});

it("records a provider receipt and prevents repeat submission", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  const providerThread = "thread";
  mocks.sendApproved.mockResolvedValue({ providerMessageId: "message", providerThreadId: providerThread });
  const user = userEvent.setup(); render(panel());
  await user.click(screen.getByRole("button", { name: "Send if approved" }));
  expect(await screen.findByText(en.sendApproved.sent)).toBeInTheDocument();
  expect(screen.getByText(providerThread)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Send if approved" })).not.toBeInTheDocument();
  expect(mocks.sendApproved).toHaveBeenCalledTimes(1);
});

it("reuses the command after a definite permission denial", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  mocks.sendApproved.mockRejectedValueOnce(new ConnectError("approval unavailable", Code.PermissionDenied)).mockResolvedValueOnce({ providerMessageId: "message", providerThreadId: "thread" });
  const user = userEvent.setup(); const view = render(panel());
  await user.click(screen.getByRole("button", { name: "Send if approved" }));
  await screen.findByRole("button", { name: "Try sending again" });
  const original = mocks.sendApproved.mock.calls[0]?.[0];
  view.unmount(); render(panel());
  await user.click(screen.getByRole("button", { name: "Try sending again" }));
  await waitFor(() => expect(mocks.sendApproved).toHaveBeenCalledTimes(2));
  expect(mocks.sendApproved.mock.calls[1]?.[0]).toEqual(original);
  expect(await screen.findByText(en.sendApproved.sent)).toBeInTheDocument();
});

it("reuses the command after the provider request is proven not dispatched", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  mocks.sendApproved.mockRejectedValueOnce(new ConnectError("message was not submitted", Code.Aborted)).mockResolvedValueOnce({ providerMessageId: "message", providerThreadId: "thread" });
  const user = userEvent.setup(); const view = render(panel());
  await user.click(screen.getByRole("button", { name: "Send if approved" }));
  await screen.findByRole("button", { name: "Try sending again" });
  const original = mocks.sendApproved.mock.calls[0]?.[0];
  expect(await screen.findByText("The message was not submitted. After resolving the issue, you can retry the same command.")).toBeInTheDocument();
  view.unmount(); render(panel());
  await user.click(screen.getByRole("button", { name: "Try sending again" }));
  await waitFor(() => expect(mocks.sendApproved).toHaveBeenCalledTimes(2));
  expect(mocks.sendApproved.mock.calls[1]?.[0]).toEqual(original);
  expect(await screen.findByText(en.sendApproved.sent)).toBeInTheDocument();
});
