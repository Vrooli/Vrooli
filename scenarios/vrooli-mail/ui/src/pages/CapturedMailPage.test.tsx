import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { CapturedMailPage } from "./CapturedMailPage";

const mocks = vi.hoisted(() => ({ accounts: vi.fn(), status: vi.fn(), list: vi.fn(), get: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { listAccounts: mocks.accounts, getSyncStatus: mocks.status } }));
vi.mock("../api/messages", () => ({ messagesClient: { listMessages: mocks.list, getMessage: mocks.get } }));
beforeEach(async () => { await setLocale("en"); mocks.status.mockResolvedValue({ phase: "not_started", capturedCount: 0n, updatedUnixMs: 0n, reconcilingFullScan: false }); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });
const summary = { accountId: "a", messageId: "one", threadId: "thread", subject: "Hello", sender: "Reader", snippet: "Snippet" };
const renderPage = () => render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><CapturedMailPage /></MemoryRouter>);

it("reads captured message content and its account-scoped thread", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }], incomplete: true });
  mocks.list.mockResolvedValue({ messages: [summary], next: undefined });
  mocks.get.mockResolvedValue({ message: { summary, payload: { mimeType: "text/plain", filename: "", bodyBase64url: "SGVsbG8", headers: [], parts: [] } } });
  const user = userEvent.setup(); renderPage();
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a");
  expect(await screen.findByText(/Capture coverage is unknown/)).toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: /Hello/ }));
  expect(await screen.findByText(summary.subject, { selector: "pre" })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Show captured thread" }));
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith({ accountId: "a", threadId: "thread", limit: 25, cursor: undefined }));
  expect(await screen.findByRole("heading", { name: "Captured thread" })).toBeInTheDocument();
});

it("discards a late message response after switching accounts", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }, { id: "b", displayName: "Other" }] });
  mocks.list.mockImplementation(({ accountId }) => Promise.resolve({ messages: accountId === "a" ? [summary] : [], next: undefined }));
  let resolve!: (value: unknown) => void;
  mocks.get.mockReturnValue(new Promise((done) => { resolve = done; }));
  const user = userEvent.setup(); renderPage();
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a");
  await user.click(await screen.findByRole("button", { name: /Hello/ }));
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox), "b");
  const oldSubject = "Old mailbox";
  resolve({ message: { summary: { ...summary, subject: oldSubject }, payload: { mimeType: "text/plain", headers: [], parts: [] } } });
  expect(await screen.findByText(en.capturedMail.empty)).toBeInTheDocument();
  expect(screen.queryByText(oldSubject)).not.toBeInTheDocument();
});

it("defaults to all mailboxes and opens identical provider IDs in the owning account", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }, { id: "b", displayName: "Personal" }] });
  mocks.list.mockImplementation(({ accountId }) => Promise.resolve({ messages: [{ ...summary, accountId, subject: accountId === "a" ? "Work item" : "Personal item", capturedUnixMs: accountId === "a" ? 2n : 1n }], next: undefined }));
  mocks.get.mockImplementation(({ accountId, messageId }) => Promise.resolve({ message: { summary: { ...summary, accountId, messageId }, payload: { mimeType: "text/plain", filename: "", bodyBase64url: "SGVsbG8", headers: [], parts: [] } } }));
  const user = userEvent.setup(); renderPage();
  expect(await screen.findByRole("button", { name: /Work item/ })).toBeInTheDocument();
  expect(screen.getByLabelText(en.capturedMail.mailbox)).toHaveValue("*");
  await user.click(screen.getByRole("button", { name: /Personal item/ }));
  await waitFor(() => expect(mocks.get).toHaveBeenCalledWith({ accountId: "b", messageId: "one" }));
});

it("discloses a mailbox failure in the combined view", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }, { id: "b", displayName: "Personal" }] });
  mocks.list.mockImplementation(({ accountId }) => accountId === "a" ? Promise.resolve({ messages: [{ ...summary, capturedUnixMs: 1n }], next: undefined }) : Promise.reject(new Error("unavailable")));
  renderPage();
  expect(await screen.findByText(/Some mailboxes could not be loaded: Personal/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Hello/ })).toBeInTheDocument();
});

it("restores the user's selected mailbox after reopening", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }, { id: "b", displayName: "Personal" }] });
  mocks.list.mockResolvedValue({ messages: [], next: undefined });
  const user = userEvent.setup(); const view = renderPage();
  await screen.findByRole("option", { name: "Personal" });
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox), "b");
  view.unmount(); renderPage();
  await waitFor(() => expect(screen.getByLabelText(en.capturedMail.mailbox)).toHaveValue("b"));
});

it("uses message-level labels for Inbox and Sent", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.list.mockResolvedValue({ messages: [summary], next: undefined });
  const user = userEvent.setup(); renderPage();
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", labelId: "INBOX" })));
  await user.selectOptions(screen.getByLabelText(en.capturedMail.view), "SENT");
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", labelId: "SENT" })));
  await user.selectOptions(screen.getByLabelText(en.capturedMail.view), "ALL");
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", labelId: "" })));
});

it("submits a literal search within each selected account", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.list.mockResolvedValue({ messages: [], next: undefined });
  const user = userEvent.setup(); renderPage();
  await screen.findByRole("option", { name: "Work" });
  await user.type(screen.getByLabelText(en.capturedMail.searchLabel), "Project Phoenix");
  await user.click(screen.getByRole("button", { name: en.capturedMail.searchAction }));
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", labelId: "INBOX", query: "Project Phoenix" })));
  expect(screen.getByText(en.capturedMail.searchCoverage)).toBeInTheDocument();
});
