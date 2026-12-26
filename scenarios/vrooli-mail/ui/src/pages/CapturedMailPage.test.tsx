import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { CapturedMailPage } from "./CapturedMailPage";

const mocks = vi.hoisted(() => ({ accounts: vi.fn(), status: vi.fn(), list: vi.fn(), get: vi.fn(), reply: vi.fn(), forward: vi.fn(), organize: vi.fn(), semantic: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { listAccounts: mocks.accounts, getSyncStatus: mocks.status }, draftsClient: { createReplyDraft: mocks.reply, createForwardDraft: mocks.forward } }));
vi.mock("../api/messages", () => ({ messagesClient: { listMessages: mocks.list, getMessage: mocks.get, organizeMessage: mocks.organize, semanticSearch: mocks.semantic } }));
beforeEach(async () => { await setLocale("en"); sessionStorage.clear(); mocks.status.mockResolvedValue({ phase: "not_started", capturedCount: 0n, updatedUnixMs: 0n, reconcilingFullScan: false }); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });
const summary = { accountId: "a", messageId: "one", threadId: "thread", subject: "Hello", sender: "Reader", snippet: "Snippet" };
const renderPage = () => render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><CapturedMailPage /></MemoryRouter>);

function LocationProbe() { const location = useLocation(); return <output data-testid="destination">{JSON.stringify({ path: location.pathname, state: location.state })}</output>; }
it("focuses the selected message on a narrow viewport", async () => {
  const original = window.matchMedia; const media = vi.spyOn(window, "matchMedia").mockImplementation((query) => ({ ...original(query), matches: query.includes("700px") }));
  try {
    mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] }); mocks.list.mockResolvedValue({ messages: [summary], next: undefined });
    mocks.get.mockResolvedValue({ message: { summary, payload: { mimeType: "text/plain", headers: [], parts: [] } } });
    const user = userEvent.setup(); renderPage(); await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a"); await user.click(await screen.findByRole("button", { name: /Hello/ }));
    await waitFor(() => expect(screen.getByLabelText(en.capturedMail.subject)).toHaveFocus());
  } finally { media.mockRestore(); }
});
it("prepares a reply once per stable ID and opens the matching account draft", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.list.mockResolvedValue({ messages: [summary], next: undefined });
  mocks.get.mockResolvedValue({ message: { summary, payload: { mimeType: "text/plain", filename: "", bodyBase64url: "SGVsbG8", headers: [], parts: [] } } });
  mocks.reply.mockRejectedValueOnce(new Error("lost response")).mockImplementationOnce(({ accountId, id }) => Promise.resolve({ draft: { id, accountId } }));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><CapturedMailPage /><LocationProbe /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a"); await user.click(await screen.findByRole("button", { name: /Hello/ }));
  await user.click(await screen.findByRole("button", { name: en.draftReply.action })); expect(await screen.findByRole("alert")).toHaveTextContent(en.draftReply.error);
  await user.click(screen.getByRole("button", { name: en.draftReply.action }));
  await waitFor(() => expect(mocks.reply).toHaveBeenCalledTimes(2));
  const first = mocks.reply.mock.calls[0]?.[0]; const second = mocks.reply.mock.calls[1]?.[0];
  expect(first).toEqual(expect.objectContaining({ accountId: "a", messageId: "one" })); expect(second).toEqual(first);
  await waitFor(() => expect(screen.getByTestId("destination")).toHaveTextContent(`"path":"/drafts"`));
  expect(screen.getByTestId("destination")).toHaveTextContent(`"draftId":"${first.id}"`);
});
it("does not offer reply for a captured sent message", async () => {
  const sent = { ...summary, labelIds: ["SENT"] };
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] }); mocks.list.mockResolvedValue({ messages: [sent], next: undefined });
  mocks.get.mockResolvedValue({ message: { summary: sent, payload: { mimeType: "text/plain", headers: [], parts: [] } } });
  const user = userEvent.setup(); renderPage(); await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a"); await user.click(await screen.findByRole("button", { name: /Hello/ }));
  await screen.findByRole("button", { name: en.capturedMail.showThread }); expect(screen.queryByRole("button", { name: en.draftReply.action })).not.toBeInTheDocument(); expect(mocks.reply).not.toHaveBeenCalled();
});
it("prepares an unsent forward and reuses its ID after a lost receipt", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }] });
  mocks.list.mockResolvedValue({ messages: [summary], next: undefined });
  mocks.get.mockResolvedValue({ message: { summary, payload: { mimeType: "text/plain", headers: [], parts: [] } } });
  mocks.forward.mockRejectedValueOnce(new Error("lost response")).mockImplementationOnce(({accountId,id}) => Promise.resolve({draft:{accountId,id}}));
  const user = userEvent.setup(); render(<MemoryRouter future={{v7_startTransition:true,v7_relativeSplatPath:true}}><CapturedMailPage /><LocationProbe /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox),"a");
  await user.click(await screen.findByRole("button",{name:/Hello/}));
  await user.click(await screen.findByRole("button",{name:en.draftForward.action}));
  expect(await screen.findByRole("alert")).toHaveTextContent(en.draftForward.error);
  await user.click(screen.getByRole("button",{name:en.draftForward.action}));
  await waitFor(() => expect(mocks.forward).toHaveBeenCalledTimes(2));
  const first=mocks.forward.mock.calls[0]?.[0]; const second=mocks.forward.mock.calls[1]?.[0];
  expect(first).toEqual(expect.objectContaining({accountId:"a",messageId:"one"})); expect(second).toEqual(first);
  await waitFor(() => expect(screen.getByTestId("destination")).toHaveTextContent('"path":"/drafts"'));
});
it("does not navigate on a late reply receipt after switching mailboxes", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "a", displayName: "Work" }, { id: "b", displayName: "Other" }] });
  mocks.list.mockImplementation(({ accountId }) => Promise.resolve({ messages: accountId === "a" ? [summary] : [], next: undefined }));
  mocks.get.mockResolvedValue({ message: { summary, payload: { mimeType: "text/plain", headers: [], parts: [] } } });
  let complete!: (value: unknown) => void; let request!: { accountId: string; id: string };
  mocks.reply.mockImplementation((input) => { request = input; return new Promise((resolve) => { complete = resolve; }); });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><CapturedMailPage /><LocationProbe /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox), "a"); await user.click(await screen.findByRole("button", { name: /Hello/ })); await user.click(await screen.findByRole("button", { name: en.draftReply.action }));
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox), "b"); complete({ draft: { id: request.id, accountId: request.accountId } });
  await waitFor(() => expect(screen.getByText(en.capturedMail.empty)).toBeInTheDocument()); expect(screen.getByTestId("destination")).toHaveTextContent(`"path":"/"`);
});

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

it("shows the labelled HTML-derived text without rendering markup", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]});
  mocks.list.mockResolvedValue({messages:[summary],next:undefined});
  mocks.get.mockResolvedValue({message:{summary,htmlText:'Hello <img src="https://example.invalid/pixel">',payload:{mimeType:"text/html",filename:"",headers:[],parts:[]}}});
  const user=userEvent.setup(); const {container}=renderPage();
  await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox),"a");
  await user.click(await screen.findByRole("button",{name:/Hello/}));
  expect(await screen.findByText(en.capturedMail.htmlFallback)).toBeInTheDocument();
  expect(screen.getByText(/Hello <img/, {selector:"pre"})).toBeInTheDocument();
  expect(container.querySelector('img[src="https://example.invalid/pixel"]')).toBeNull();
});

it("shows the server-decoded plain text for an international message", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]}); mocks.list.mockResolvedValue({messages:[summary],next:undefined});
  mocks.get.mockResolvedValue({message:{summary,plainText:"café",plainTextAvailable:true,payload:{mimeType:"text/plain; charset=windows-1252",filename:"",bodyBase64url:"Y2Fm6Q",headers:[],parts:[]}}});
  const user=userEvent.setup(); renderPage(); await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox),"a"); await user.click(await screen.findByRole("button",{name:/Hello/}));
  expect(await screen.findByText("café",{selector:"pre"})).toBeInTheDocument();
  expect(screen.queryByText(en.capturedMail.htmlFallback)).not.toBeInTheDocument();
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

it("organizes the message in its own mailbox and explains capture refresh", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"},{id:"b",displayName:"Personal"}]});
  mocks.list.mockImplementation(({accountId}) => Promise.resolve({messages:accountId === "b" ? [{...summary,accountId:"b"}] : [],next:undefined}));
  mocks.get.mockResolvedValue({message:{summary:{...summary,accountId:"b"},payload:{mimeType:"text/plain",headers:[],parts:[]}}});
  mocks.organize.mockResolvedValue({messageId:"one",labelIds:[],captureRefreshRequired:true});
  const user=userEvent.setup(); renderPage();
  await screen.findByRole("option",{name:"Personal"});
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox),"b");
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox),"*");
  await user.click(await screen.findByRole("button",{name:/Hello/}));
  await user.click(await screen.findByRole("button",{name:en.mailOrganize.archive}));
  await waitFor(() => expect(mocks.organize).toHaveBeenCalledWith({accountId:"b",messageId:"one",action:"archive"}));
  expect(await screen.findByText(en.mailOrganize.done)).toBeInTheDocument();
});
it("warns about an unknown outcome without repeating the operation", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]});
  mocks.list.mockResolvedValue({messages:[summary],next:undefined});
  mocks.get.mockResolvedValue({message:{summary,payload:{mimeType:"text/plain",headers:[],parts:[]}}});
  mocks.organize.mockRejectedValue(new Error("lost response"));
  const user=userEvent.setup(); renderPage(); await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox),"a");
  await user.click(await screen.findByRole("button",{name:/Hello/}));
  await user.click(await screen.findByRole("button",{name:en.mailOrganize.star}));
  expect(await screen.findByRole("alert")).toHaveTextContent(en.mailOrganize.uncertain);
  expect(mocks.organize).toHaveBeenCalledTimes(1);
});

it("identifies the captured source of a search match", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]});
  mocks.list.mockImplementation(({query}) => Promise.resolve({messages:query ? [{...summary,matchSource:"plain_text"}] : [],next:undefined}));
  const user=userEvent.setup();renderPage();
  await screen.findByRole("option",{name:"Work"});
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox),"a");
  await user.type(screen.getByLabelText(en.capturedMail.searchLabel),"Phoenix");
  await user.click(screen.getByRole("button",{name:en.capturedMail.searchAction}));
  expect(await screen.findByText(`${en.mailSearchSource.matched}: ${en.mailSearchSource.body}`)).toBeInTheDocument();
});

it("requires one mailbox and labels page-local meaning search", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]});mocks.list.mockResolvedValue({messages:[],next:undefined});
  mocks.semantic.mockResolvedValue({hits:[{message:summary,score:0.9}],rankScope:"capture_page",captureCoverage:"unknown",next:undefined});
  const user=userEvent.setup();renderPage();await screen.findByRole("option",{name:"Work"});
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox),"*");
  await user.selectOptions(screen.getByLabelText(en.mailSemantic.mode),"semantic");
  await user.type(screen.getByLabelText(en.capturedMail.searchLabel),"a relevant proposal");
  await user.click(screen.getByRole("button",{name:en.capturedMail.searchAction}));
  expect(await screen.findByText(en.mailSemantic.chooseAccount)).toBeInTheDocument();expect(mocks.semantic).not.toHaveBeenCalled();
  await user.selectOptions(screen.getByLabelText(en.capturedMail.mailbox),"a");
  await waitFor(() => expect(mocks.semantic).toHaveBeenCalledWith({accountId:"a",query:"a relevant proposal",limit:20,cursor:undefined}));
  expect(await screen.findByText(en.mailSemantic.coverage)).toBeInTheDocument();expect(await screen.findByRole("button",{name:/Hello/})).toBeInTheDocument();
  expect(screen.getByLabelText(en.capturedMail.view)).toBeDisabled();
});
it("rejects a semantic result for a different mailbox", async () => {
  mocks.accounts.mockResolvedValue({accounts:[{id:"a",displayName:"Work"}]});mocks.list.mockResolvedValue({messages:[],next:undefined});
  mocks.semantic.mockResolvedValue({hits:[{message:{...summary,accountId:"b"},score:0.9}],rankScope:"capture_page",captureCoverage:"unknown"});
  const user=userEvent.setup();renderPage();await user.selectOptions(await screen.findByLabelText(en.capturedMail.mailbox),"a");
  await user.selectOptions(screen.getByLabelText(en.mailSemantic.mode),"semantic");await user.type(screen.getByLabelText(en.capturedMail.searchLabel),"find a note");
  await user.click(screen.getByRole("button",{name:en.capturedMail.searchAction}));expect(await screen.findByRole("alert")).toHaveTextContent(en.mailSemantic.error);
  expect(screen.queryByRole("button",{name:/Hello/})).not.toBeInTheDocument();
});
