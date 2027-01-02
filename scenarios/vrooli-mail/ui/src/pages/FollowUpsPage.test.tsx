import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { FollowUpsPage } from "./FollowUpsPage";

const mocks = vi.hoisted(() => ({ accounts: vi.fn(), followUps: vi.fn(), messages: vi.fn(), message: vi.fn(), reply: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { listAccounts: mocks.accounts }, draftsClient: { createReplyDraft: mocks.reply } }));
vi.mock("../api/proposals", () => ({ proposalsClient: { listFollowUps: mocks.followUps } }));
vi.mock("../api/messages", () => ({ messagesClient: { listMessages: mocks.messages, getMessage: mocks.message } }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { cleanup(); vi.resetAllMocks(); sessionStorage.clear(); });
const plan = (id: string, owner: string) => ({ commandId: id, followUp: { owner, onReply: "Read the response", onSilence: "Review later", providerThreadId: `thread-${id}`, internetMessageId: `<${id}@example.test>` } });

it("shows the saved plan and inspects a matching captured message", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }], incomplete: true });
  mocks.followUps.mockResolvedValue({ entries: [{ ...plan("one", "Team"), replyEvidenceAvailable: true, possibleReplyCount: 2n }], nextCommandId: "" });
  mocks.messages.mockResolvedValue({ messages: [{ accountId: "a", threadId: "thread-one", messageId: "reply", sender: "Reader", subject: "Re: subject", snippet: "Hello" }], next: undefined });
  mocks.message.mockResolvedValue({ message: { summary: { accountId: "a", messageId: "reply", threadId: "thread-one", labelIds: [], sender: "Reader", subject: "Re: subject" }, payload: { mimeType: "text/plain", filename: "", bodyBase64url: "SGVsbG8", headers: [], parts: [{filename:"notes.pdf", attachmentId:"file", headers:[], parts:[]}] } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><FollowUpsPage /></MemoryRouter>);
  expect(await screen.findByText(/Some mailboxes could not be checked/)).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.followUps.mailbox)), "a");
  const replyCount = `${i18n.t(strings.replyEvidence.possibleReplies)}: 2`;
  expect(await screen.findByText(replyCount)).toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: /Team/ }));
  expect(screen.getByText(plan("one", "Team").followUp.onReply)).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.followUps.checkReplies) }));
  await user.click(await screen.findByRole("button", { name: /Reader/ }));
  expect(await screen.findByText(atob("SGVsbG8="), { selector: "pre" })).toBeInTheDocument();
  expect(screen.getByRole("button", {name:/notes\.pdf/})).toBeInTheDocument();
  expect(mocks.messages).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", threadId: "thread-one", referencesMessageId: "<one@example.test>" }));
  expect(mocks.message).toHaveBeenCalledWith({ accountId: "a", messageId: "reply" });
});

it("does not navigate when a reply draft completes after switching accounts", async () => {
  mocks.accounts.mockResolvedValue({ accounts:[{id:"a",displayName:"Work"},{id:"b",displayName:"Other"}] });
  mocks.followUps.mockImplementation(({accountId}) => Promise.resolve({entries:accountId === "a" ? [plan("one","Team")] : [],nextCommandId:""}));
  mocks.messages.mockResolvedValue({messages:[{accountId:"a",threadId:"thread-one",messageId:"reply",sender:"Reader"}]});
  mocks.message.mockResolvedValue({message:{summary:{accountId:"a",threadId:"thread-one",messageId:"reply",labelIds:[],sender:"Reader"},payload:{mimeType:"text/plain",filename:"",headers:[],parts:[]}}});
  let resolve!: (value: unknown) => void;
  mocks.reply.mockImplementation(({accountId,id}) => new Promise((done) => {resolve = () => done({draft:{accountId,id}});}));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/follow-ups"]} future={{v7_startTransition:true,v7_relativeSplatPath:true}}><Routes><Route path="/follow-ups" element={<FollowUpsPage />} /><Route path="/drafts" element={<DraftDestination />} /></Routes></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(i18n.t(strings.followUps.mailbox)),"a");
  await user.click(await screen.findByRole("button",{name:/Team/}));
  await user.click(screen.getByRole("button",{name:i18n.t(strings.followUps.checkReplies)}));
  await user.click(await screen.findByRole("button",{name:/Reader/}));
  await user.click(await screen.findByRole("button",{name:i18n.t(strings.draftReply.action)}));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.followUps.mailbox)),"b");
  resolve(undefined);
  await waitFor(() => expect(screen.queryByText(/Draft handoff:/)).not.toBeInTheDocument());
  expect(screen.getByLabelText(i18n.t(strings.followUps.mailbox))).toHaveValue("b");
});

function DraftDestination() { const location = useLocation(); return <p>Draft handoff: {JSON.stringify(location.state)}</p>; }
it("opens an unsent reply draft from a possible reply and retries the same ID", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.followUps.mockResolvedValue({ entries: [plan("one", "Team")], nextCommandId: "" });
  mocks.messages.mockResolvedValue({ messages: [{ accountId:"a", threadId:"thread-one", messageId:"reply", sender:"Reader" }] });
  mocks.message.mockResolvedValue({ message: { summary: { accountId:"a", messageId:"reply", threadId:"thread-one", labelIds:[], sender:"Reader" }, payload: { mimeType:"text/plain", filename:"", bodyBase64url:"SGVsbG8", headers:[], parts:[] } } });
  mocks.reply.mockRejectedValueOnce(new Error("lost receipt")).mockImplementationOnce(({accountId,id}) => Promise.resolve({draft:{accountId,id}}));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/follow-ups"]} future={{v7_startTransition:true,v7_relativeSplatPath:true}}><Routes><Route path="/follow-ups" element={<FollowUpsPage />} /><Route path="/drafts" element={<DraftDestination />} /></Routes></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(i18n.t(strings.followUps.mailbox)),"a");
  await user.click(await screen.findByRole("button",{name:/Team/}));
  await user.click(screen.getByRole("button",{name:i18n.t(strings.followUps.checkReplies)}));
  await user.click(await screen.findByRole("button",{name:/Reader/}));
  await user.click(await screen.findByRole("button",{name:i18n.t(strings.draftReply.action)}));
  expect(await screen.findByRole("alert")).toHaveTextContent("same draft ID");
  await user.click(screen.getByRole("button",{name:i18n.t(strings.draftReply.action)}));
  expect(await screen.findByText(/Draft handoff:/)).toHaveTextContent('"accountId":"a"');
  expect(mocks.reply).toHaveBeenCalledTimes(2);
  expect(mocks.reply.mock.calls[0]![0]).toEqual(mocks.reply.mock.calls[1]![0]);
  expect(mocks.reply.mock.calls[0]![0]).toMatchObject({accountId:"a",messageId:"reply"});
});

it("rejects a reply detail from a different mailbox", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id:"a", displayName:"Work" }] });
  mocks.followUps.mockResolvedValue({ entries:[plan("one","Team")], nextCommandId:"" });
  mocks.messages.mockResolvedValue({ messages:[{accountId:"a",threadId:"thread-one",messageId:"reply",sender:"Reader"}] });
  mocks.message.mockResolvedValue({message:{summary:{accountId:"other",messageId:"reply",threadId:"thread-one"}}});
  const user=userEvent.setup(); render(<MemoryRouter future={{v7_startTransition:true,v7_relativeSplatPath:true}}><FollowUpsPage /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(i18n.t(strings.followUps.mailbox)),"a");
  await user.click(await screen.findByRole("button",{name:/Team/}));
  await user.click(screen.getByRole("button",{name:i18n.t(strings.followUps.checkReplies)}));
  await user.click(await screen.findByRole("button",{name:/Reader/}));
  expect(await screen.findByRole("alert")).toBeInTheDocument();
  expect(screen.queryByRole("button",{name:i18n.t(strings.draftReply.action)})).not.toBeInTheDocument();
});

it("does not claim no matches when another captured page remains", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.followUps.mockResolvedValue({ entries: [plan("one", "Team")], nextCommandId: "" });
  mocks.messages.mockResolvedValue({ messages: [], next: { messageId: "next", capturedUnixMs: 1n } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><FollowUpsPage /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(i18n.t(strings.followUps.mailbox)), "a");
  await user.click(await screen.findByRole("button", { name: /Team/ }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.followUps.checkReplies) }));
  expect(await screen.findByRole("button", { name: i18n.t(strings.followUps.moreMessages) })).toBeInTheDocument();
  expect(screen.queryByText(i18n.t(strings.followUps.noMatches))).not.toBeInTheDocument();
});

it("does not display a late response from a different follow-up plan", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.followUps.mockResolvedValue({ entries: [plan("one", "First"), plan("two", "Second")], nextCommandId: "" });
  let resolve!: (value: unknown) => void;
  mocks.messages.mockReturnValue(new Promise((done) => { resolve = done; }));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><FollowUpsPage /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(i18n.t(strings.followUps.mailbox)), "a");
  await user.click(await screen.findByRole("button", { name: /First/ }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.followUps.checkReplies) }));
  await user.click(screen.getByRole("button", { name: /Second/ }));
  resolve({ messages: [{ messageId: "old", sender: "Wrong plan" }], next: undefined });
  const staleSender = "Wrong plan";
  await waitFor(() => expect(screen.queryByText(staleSender)).not.toBeInTheDocument());
  expect(screen.getByRole("heading", { name: "Second" })).toBeInTheDocument();
});
