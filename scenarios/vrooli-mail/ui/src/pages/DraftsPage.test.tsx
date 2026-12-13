import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { DraftsPage } from "./DraftsPage";
import { strings } from "../consts/strings";

const mocks = vi.hoisted(() => ({ list: vi.fn(), create: vi.fn(), save: vi.fn(), get: vi.fn(), assign: vi.fn(), accounts: vi.fn(), upload: vi.fn(), describe: vi.fn() }));
vi.mock("../api/drafts", () => ({ draftsClient: { listDrafts: mocks.list, createDraft: mocks.create, saveDraft: mocks.save, getDraft: mocks.get, assignDraft: mocks.assign, uploadAttachment: mocks.upload, describeAttachments: mocks.describe }, accountsClient: { listAccounts: mocks.accounts } }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
it("loads discarded drafts when the accessible filter is checked", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined });
  const user = userEvent.setup();
  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const checkbox = await screen.findByRole("checkbox", { name: "Include discarded" });
  expect(checkbox).not.toBeChecked();
  await user.click(checkbox);
  await waitFor(() => expect(mocks.list).toHaveBeenLastCalledWith({ accountId: "", includeDiscarded: true }));
  expect(checkbox).toBeChecked();
});
it("opens a reply handoff only after loading the matching account draft", async () => {
  const draft = { id: "reply", accountId: "account", revision: 1n, discarded: false, content: { sender: "owner@example.test", to: ["reply@example.test"], cc: [], bcc: [], subject: "Re: Hello", textBody: "", htmlBody: "", attachmentRefs: [], threadId: "thread", inReplyTo: "<original@example.test>", references: ["<original@example.test>"] } };
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "account", displayName: "Work" }] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.get.mockResolvedValue({ draft });
  render(<MemoryRouter initialEntries={[{ pathname: "/drafts", state: { replyDraft: { accountId: "account", draftId: "reply" } } }]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  await waitFor(() => expect(mocks.get).toHaveBeenCalledWith({ accountId: "account", id: "reply" }));
  expect(await screen.findByDisplayValue("Re: Hello")).toBeInTheDocument(); expect(screen.getByLabelText("Mailbox")).toHaveValue("account");
});
it("focuses the opened reply editor on a narrow viewport", async () => {
  const original = window.matchMedia; const media = vi.spyOn(window, "matchMedia").mockImplementation((query) => ({ ...original(query), matches: query.includes("700px") }));
  try {
    const draft = { id: "reply", accountId: "account", revision: 1n, discarded: false, content: { sender: "owner@example.test", to: [], cc: [], bcc: [], subject: "Re: Hello", textBody: "", htmlBody: "", attachmentRefs: [] } };
    mocks.accounts.mockResolvedValue({ accounts: [{ id: "account", displayName: "Work" }] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.get.mockResolvedValue({ draft });
    render(<MemoryRouter initialEntries={[{ pathname: "/drafts", state: { replyDraft: { accountId: "account", draftId: "reply" } } }]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
    await waitFor(() => expect(screen.getByRole("main", { name: "Draft editor" })).toHaveFocus());
  } finally { media.mockRestore(); }
});
it("refuses a reply handoff if the server returns a different account", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "account", displayName: "Work" }] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.get.mockResolvedValue({ draft: { id: "reply", accountId: "other" } });
  render(<MemoryRouter initialEntries={[{ pathname: "/drafts", state: { replyDraft: { accountId: "account", draftId: "reply" } } }]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.draftReply.openError);
  expect(screen.queryByDisplayValue("Re: Hello")).not.toBeInTheDocument();
});
it("preserves reply context when an existing draft is edited", async () => {
  const draft = { id: "reply", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [], threadId: "thread", inReplyTo: "<original@example.test>", references: ["<original@example.test>"] } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft }); mocks.save.mockResolvedValue({ draft: { ...draft, revision: 2n } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing draft button"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  expect(await screen.findByText(/<original@example.test>/)).toBeInTheDocument();
  await user.type(await screen.findByRole("textbox", { name: "Message" }), "Reply"); await user.click(screen.getByRole("button", { name: "Save draft" }));
  await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ content: expect.objectContaining({ threadId: "thread", inReplyTo: "<original@example.test>", references: ["<original@example.test>"] }) })));
});
it("preserves inline content IDs when editing and aligns them when removing a file", async () => {
  const draft = { id:"inline", accountId:"account",revision:1n,discarded:false,content:{sender:"owner@example.test",to:[],cc:[],bcc:[],subject:"Forward",textBody:"",htmlBody:'<img src="cid:logo@example.test">',attachmentRefs:["inline-ref","file-ref"],attachmentContentIds:["logo@example.test",""]} };
  mocks.accounts.mockResolvedValue({accounts:[{id:"account",displayName:"Work"}]}); mocks.list.mockResolvedValue({drafts:[],next:undefined}); mocks.get.mockResolvedValue({draft});
  mocks.describe.mockImplementation(({refs}) => Promise.resolve({attachments:refs.map((ref:string) => ({ref,filename:ref,mediaType:"image/png",sizeBytes:1n,sha256:"a".repeat(64)}))}));
  mocks.save.mockImplementation(({content}) => Promise.resolve({draft:{...draft,revision:2n,content}}));
  const user=userEvent.setup(); render(<MemoryRouter initialEntries={[{pathname:"/drafts",state:{replyDraft:{accountId:"account",draftId:"inline"}}}]} future={{v7_startTransition:true,v7_relativeSplatPath:true}}><DraftsPage /></MemoryRouter>);
  await screen.findByDisplayValue("Forward");
  await user.click(await screen.findByRole("button",{name:/file-ref/}));
  await user.click(screen.getByRole("button",{name:"Save draft"}));
  await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({content:expect.objectContaining({attachmentRefs:["inline-ref"],attachmentContentIds:["logo@example.test"]})})));
});
it("does not replace a newer draft with different reply context", async () => {
  const original = { id: "reply-conflict", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [], threadId: "first", inReplyTo: "<first@example.test>", references: ["<first@example.test>"] } };
  const current = { ...original, revision: 2n, content: { ...original.content, threadId: "second", inReplyTo: "<second@example.test>" } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft: original }); mocks.get.mockResolvedValue({ draft: current }); mocks.save.mockRejectedValueOnce(new Error("conflict"));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing draft button"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  await user.type(await screen.findByRole("textbox", { name: "Message" }), "Reply"); await user.click(screen.getByRole("button", { name: "Save draft" }));
  await user.click(await screen.findByRole("button", { name: "Compare saved version" }));
  expect(await screen.findByRole("button", { name: "Replace saved version with my edits" })).toBeDisabled();
});
it("adds an outgoing file to the next saved draft revision", async () => {
  const draft = { id: "draft-file", accountId: "account", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "account", displayName: "Work" }] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft });
  mocks.upload.mockRejectedValueOnce(new Error("temporary upload failure")).mockResolvedValueOnce({ ref: "ref-1" }); mocks.describe.mockResolvedValue({ attachments: [{ ref: "ref-1", filename: "offer.txt", mediaType: "text/plain", sizeBytes: 9n, sha256: "a".repeat(64) }] });
  mocks.save.mockResolvedValue({ draft: { ...draft, revision: 2n, content: { ...draft.content, attachmentRefs: ["ref-1"] } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  await user.selectOptions(await screen.findByLabelText("Mailbox"), "account");
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing draft button"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  const file = new File(["synthetic"], "offer.txt", { type: "text/plain" }); Object.defineProperty(file, "arrayBuffer", { value: async () => new TextEncoder().encode("synthetic").buffer });
  const addFilesButton = await screen.findByRole("button", { name: strings.outgoingFiles.add });
  const fileInput = addFilesButton.closest("[data-rcl-file-upload]")?.querySelector<HTMLInputElement>('input[type="file"]');
  if (!fileInput) throw new Error("FileUpload input was not rendered");
  await user.upload(fileInput, file);
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.outgoingFiles.uploadError);
  await user.upload(fileInput, file);
  await waitFor(() => expect(mocks.upload).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(mocks.upload).toHaveBeenCalled());
  expect(await screen.findByText("offer.txt")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ accountId: "account", content: expect.objectContaining({ attachmentRefs: ["ref-1"] }) })));
});
it("saves a local draft and preserves edits when saving fails", async () => {
  const draft = { id: "draft-1", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft }); mocks.save.mockRejectedValueOnce(new Error("offline"));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [newDraft] = screen.getAllByRole("button", { name: "New draft" });
  if (!newDraft) throw new Error("New draft action missing");
  await waitFor(() => expect(newDraft).toBeEnabled());
  await user.click(newDraft);
  const message = await screen.findByRole("textbox", { name: "Message" }); await user.type(message, "Hello");
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("current edits are still here"); expect(message).toHaveValue("Hello");
  expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ id: "draft-1", revision: 1n, content: expect.objectContaining({ textBody: "Hello" }) }));
  mocks.save.mockResolvedValue({ draft: { ...draft, revision: 2n, content: { ...draft.content, textBody: "Hello" } } });
  await user.click(screen.getByRole("button", { name: "Save draft" })); await waitFor(() => expect(screen.getByText("Saved locally.")).toBeInTheDocument());
});

it("preserves edits when a save receipt contains a concurrent editor's revision", async () => {
  const draft = { id: "draft-race", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft });
  mocks.save.mockResolvedValue({ draft: { ...draft, revision: 3n, content: { ...draft.content, textBody: "Another editor's text" } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing new draft");
  await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  const editor = await screen.findByRole("textbox", { name: "Message" }); await user.type(editor, "Keep my edits");
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("current edits are still here");
  expect(editor).toHaveValue("Keep my edits");
  expect(screen.getByRole("button", { name: "Compare saved version" })).toBeEnabled();
});


it("requires saved edits and an explicit mailbox before assignment", async () => {
  const draft = { id: "draft-1", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "account-a", displayName: "Work", address: "work@example.test" }] });
  mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft });
  mocks.save.mockResolvedValue({ draft: { ...draft, revision: 2n, content: { ...draft.content, textBody: "hello" } } });
  mocks.assign.mockResolvedValue({ draft: { ...draft, accountId: "account-a", revision: 3n, content: { ...draft.content, textBody: "hello" } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing new draft"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  const chooser = await screen.findByRole("combobox", { name: "Choose a mailbox for this draft" }); await user.selectOptions(chooser, "account-a");
  await user.type(screen.getByRole("textbox", { name: "Message" }), "hello"); expect(screen.getByRole("button", { name: "Assign mailbox" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "Save draft" })); await waitFor(() => expect(screen.getByRole("button", { name: "Assign mailbox" })).toBeEnabled());
  await user.click(screen.getByRole("button", { name: "Assign mailbox" }));
  await waitFor(() => expect(mocks.assign).toHaveBeenCalledWith({ id: "draft-1", revision: 2n, accountId: "account-a" }));
  expect(await screen.findByText("Draft assigned to the selected mailbox.")).toBeInTheDocument();
});

it("does not present an unavailable draft list as an empty mailbox", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockRejectedValue(new Error("denied"));
  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  expect(await screen.findByRole("alert")).toHaveTextContent("Drafts could not be loaded");
  expect(screen.getByText("Draft list unavailable.")).toBeInTheDocument();
  expect(screen.queryByText("No drafts in this view.")).not.toBeInTheDocument();
  for (const button of screen.getAllByRole("button", { name: "New draft" })) expect(button).toBeDisabled();
});


it("autosaves the latest revision after typing pauses", async () => {
  const draft = { id: "draft-auto", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft });
  mocks.save.mockResolvedValue({ draft: { ...draft, revision: 2n, content: { ...draft.content, textBody: "hello" } } });
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing new draft"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  await user.type(await screen.findByRole("textbox", { name: "Message" }), "hello");
  await waitFor(() => expect(mocks.save).toHaveBeenCalledTimes(1), { timeout: 2500 });
  expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ revision: 1n, content: expect.objectContaining({ textBody: "hello" }) }));
  expect(await screen.findByText("Saved locally.")).toBeInTheDocument();
});

it("does not repeatedly retry an ambiguous autosave failure", async () => {
  const draft = { id: "draft-auto", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft }); mocks.save.mockRejectedValue(new Error("timeout"));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing new draft"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  const editor = await screen.findByRole("textbox", { name: "Message" }); await user.type(editor, "retain me");
  await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("could not be saved"), { timeout: 2500 });
  vi.useFakeTimers(); try { await act(async () => { await vi.advanceTimersByTimeAsync(5000); }); expect(mocks.save).toHaveBeenCalledTimes(1); expect(editor).toHaveValue("retain me"); } finally { vi.useRealTimers(); }
});


it("compares a conflicting saved version before replacing it with current edits", async () => {
  const original = { id: "draft-conflict", accountId: "", revision: 1n, discarded: false, content: { sender: "", to: [], cc: [], bcc: [], subject: "", textBody: "", htmlBody: "", attachmentRefs: [] } };
  const current = { ...original, revision: 2n, content: { ...original.content, textBody: "Other editor's version" } };
  mocks.accounts.mockResolvedValue({ accounts: [] }); mocks.list.mockResolvedValue({ drafts: [], next: undefined }); mocks.create.mockResolvedValue({ draft: original }); mocks.get.mockResolvedValue({ draft: current }); mocks.save.mockRejectedValueOnce(new Error("conflict"));
  const user = userEvent.setup(); render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  const [button] = screen.getAllByRole("button", { name: "New draft" }); if (!button) throw new Error("missing new draft"); await waitFor(() => expect(button).toBeEnabled()); await user.click(button);
  const editor = await screen.findByRole("textbox", { name: "Message" }); await user.type(editor, "My version"); await user.click(screen.getByRole("button", { name: "Save draft" }));
  await user.click(await screen.findByRole("button", { name: "Compare saved version" }));
  expect(await screen.findByText("Other editor's version")).toBeInTheDocument(); expect(editor).toHaveValue("My version");
  expect(screen.getByRole("button", { name: "Save draft" })).toBeDisabled();
  mocks.save.mockResolvedValue({ draft: { ...current, revision: 3n, content: { ...current.content, textBody: "My version" } } });
  await user.click(screen.getByRole("button", { name: "Replace saved version with my edits" }));
  await user.click(screen.getByRole("button", { name: "Continue" }));
  await waitFor(() => expect(mocks.save).toHaveBeenLastCalledWith(expect.objectContaining({ revision: 2n, content: expect.objectContaining({ textBody: "My version" }) })));
  expect(await screen.findByText("Saved locally.")).toBeInTheDocument();
});

it("shows healthy mailboxes and discloses an incomplete account list", async () => {
  mocks.accounts.mockResolvedValue({ accounts: [{ id: "healthy", displayName: "Work", address: "work@example.test" }], incomplete: true });
  mocks.list.mockResolvedValue({ drafts: [], next: undefined });
  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><DraftsPage /></MemoryRouter>);
  expect(await screen.findByText("Some mailboxes are unavailable. The list may be incomplete.")).toBeInTheDocument();
  expect(screen.getByRole("option", { name: "Work" })).toBeInTheDocument();
});
