import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setLocale } from "../i18n";
import { FollowUpsPage } from "./FollowUpsPage";

const mocks = vi.hoisted(() => ({ accounts: vi.fn(), followUps: vi.fn(), messages: vi.fn(), message: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { listAccounts: mocks.accounts } }));
vi.mock("../api/proposals", () => ({ proposalsClient: { listFollowUps: mocks.followUps } }));
vi.mock("../api/messages", () => ({ messagesClient: { listMessages: mocks.messages, getMessage: mocks.message } }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });
const plan = (id: string, owner: string) => ({ commandId: id, followUp: { owner, onReply: "Read the response", onSilence: "Review later", providerThreadId: `thread-${id}`, internetMessageId: `<${id}@example.test>` } });

it("shows the saved plan and inspects a matching captured message", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }], incomplete: true });
  mocks.followUps.mockResolvedValue({ entries: [plan("one", "Team")], nextCommandId: "" });
  mocks.messages.mockResolvedValue({ messages: [{ messageId: "reply", sender: "Reader", subject: "Re: subject", snippet: "Hello" }], next: undefined });
  mocks.message.mockResolvedValue({ message: { summary: { sender: "Reader", subject: "Re: subject" }, payload: { mimeType: "text/plain", filename: "", bodyBase64url: "SGVsbG8", headers: [], parts: [] } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><FollowUpsPage /></MemoryRouter>);
  expect(await screen.findByText(/Some mailboxes could not be checked/)).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText("Mailbox"), "a");
  await user.click(await screen.findByRole("button", { name: /Team/ }));
  expect(screen.getByText("Read the response")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Check for possible replies" }));
  await user.click(await screen.findByRole("button", { name: /Reader/ }));
  expect(await screen.findByText("Hello", { selector: "pre" })).toBeInTheDocument();
  expect(mocks.messages).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", threadId: "thread-one", referencesMessageId: "<one@example.test>" }));
  expect(mocks.message).toHaveBeenCalledWith({ accountId: "a", messageId: "reply" });
});

it("does not display a late response from a different follow-up plan", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.followUps.mockResolvedValue({ entries: [plan("one", "First"), plan("two", "Second")], nextCommandId: "" });
  let resolve!: (value: unknown) => void;
  mocks.messages.mockReturnValue(new Promise((done) => { resolve = done; }));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><FollowUpsPage /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText("Mailbox"), "a");
  await user.click(await screen.findByRole("button", { name: /First/ }));
  await user.click(screen.getByRole("button", { name: "Check for possible replies" }));
  await user.click(screen.getByRole("button", { name: /Second/ }));
  resolve({ messages: [{ messageId: "old", sender: "Wrong plan" }], next: undefined });
  await waitFor(() => expect(screen.queryByText("Wrong plan")).not.toBeInTheDocument());
  expect(screen.getByRole("heading", { name: "Second" })).toBeInTheDocument();
});
