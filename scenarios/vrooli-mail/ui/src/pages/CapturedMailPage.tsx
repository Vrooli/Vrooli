import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Account } from "@vrooli/proto-types/vrooli-mail/v1/accounts/accounts_pb";
import type { Cursor, Message, MessageSummary } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { accountsClient } from "../api/drafts";
import { messagesClient } from "../api/messages";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { createUnifiedStreams, nextUnifiedPage, type UnifiedStreams } from "../lib/unifiedMail";
import { AccountSyncPanel } from "./AccountSyncPanel";
import { MessageAttachments } from "./MessageAttachments";
import { MessageBody } from "./MessageBody";
import { useReplyDraft } from "./useReplyDraft";
import "./follow-ups.css";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

type LoadState = "idle" | "loading" | "ready" | "error";
const ALL = "*";
const scopeKey = "vrooli-mail.captured-scope";
const viewKey = "vrooli-mail.captured-view";
function initialView(): string { try { const saved = localStorage.getItem(viewKey); return saved === "SENT" || saved === "ALL" ? saved : "INBOX"; } catch { return "INBOX"; } }
async function semanticPage(account: string, query: string, cursor?: Cursor) {
  const result = await messagesClient.semanticSearch({ accountId: account, query, limit: 20, cursor });
  if (result.rankScope !== "capture_page" || result.captureCoverage !== "unknown" || result.hits.some((hit) => !hit.message || hit.message.accountId !== account || !Number.isFinite(hit.score)) || (cursor && result.next && cursor.messageId === result.next.messageId && cursor.capturedUnixMs === result.next.capturedUnixMs)) throw new Error("invalid semantic page");
  return { messages: result.hits.map((hit) => hit.message as MessageSummary), next: result.next };
}
export function CapturedMailPage() {
  const { t } = useTranslation();
  const reply = useReplyDraft();
  const forward = useReplyDraft("forward");
  const [accounts, setAccounts] = useState<Account[]>([]); const [account, setAccount] = useState(""); const [accountError, setAccountError] = useState("");
  const [view, setView] = useState(initialView);
  const [searchMode, setSearchMode] = useState<"literal" | "semantic">("literal");
  const [queryInput, setQueryInput] = useState(""); const [query, setQuery] = useState("");
  const [queryError, setQueryError] = useState(false);
  const [items, setItems] = useState<MessageSummary[]>([]); const [cursor, setCursor] = useState<Cursor>(); const [listState, setListState] = useState<LoadState>("idle"); const [retry, setRetry] = useState(0);
  const [selected, setSelected] = useState<Message>(); const [messageState, setMessageState] = useState<LoadState>("idle");
  const [thread, setThread] = useState<MessageSummary[]>([]); const [threadCursor, setThreadCursor] = useState<Cursor>(); const [threadState, setThreadState] = useState<LoadState>("idle");
  const [organization, setOrganization] = useState<Record<string, "busy" | "done" | "uncertain" | "denied">>({});
  const organizing = useRef(new Set<string>());
  const scopeVersion = useRef(0); const messageVersion = useRef(0); const threadVersion = useRef(0);
  const detailRef = useRef<HTMLDivElement>(null);
  const streams = useRef<UnifiedStreams>([]); const [unifiedMore, setUnifiedMore] = useState(false); const [failedAccounts, setFailedAccounts] = useState<string[]>([]);
  useEffect(() => {
    if (!selected || !window.matchMedia("(max-width: 700px)").matches) return;
    const detail = detailRef.current;
    detail?.scrollIntoView?.({ block: "start" });
    detail?.focus({ preventScroll: true });
  }, [selected]);
  useEffect(() => { let active = true; accountsClient.listAccounts({}).then((r) => { if (active) { setAccounts(r.accounts); setAccountError(r.incomplete ? t(strings.capturedMail.incomplete) : ""); setAccount((old) => { if (old) return old; let saved = ""; try { saved = localStorage.getItem(scopeKey) ?? ""; } catch { /* Preference storage is optional. */ } return saved === ALL || r.accounts.some((a) => a.id === saved) ? saved : ALL; }); } }).catch(() => { if (active) setAccountError(t(strings.capturedMail.accountsError)); }); return () => { active = false; }; }, [t]);
  useEffect(() => {
    let active = true; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setCursor(undefined); setUnifiedMore(false); setFailedAccounts([]); setSelected(undefined); setMessageState("idle"); setThread([]); setThreadCursor(undefined); setThreadState("idle");
    if (!account) { setListState("idle"); return () => { active = false; }; }
    if (searchMode === "semantic" && query && account === ALL) { setListState("idle"); return () => { active = false; }; }
    setListState("loading");
    if (searchMode === "semantic" && query) {
      void semanticPage(account, query).then((r) => { if (active) { setItems(r.messages); setCursor(r.next); setListState("ready"); } }).catch(() => { if (active) setListState("error"); });
    } else if (account === ALL) {
      const current = createUnifiedStreams(accounts.map((a) => a.id)); streams.current = current;
      void nextUnifiedPage(current, 25, view === "ALL" ? "" : view, query).then((r) => { if (active) { setItems(r.messages); setUnifiedMore(r.more); setFailedAccounts(r.failed); setListState("ready"); } });
    } else messagesClient.listMessages({ accountId: account, limit: 25, labelId: view === "ALL" ? "" : view, query }).then((r) => { if (r.messages.some((m) => m.accountId !== account)) throw new Error("invalid account page"); if (active) { setItems(r.messages); setCursor(r.next); setListState("ready"); } }).catch(() => { if (active) setListState("error"); });
    return () => { active = false; };
  }, [account, accounts, retry, view, query, searchMode]);
  const more = async () => {
    if ((account === ALL ? !unifiedMore : !cursor) || listState === "loading") return;
    const current = scopeVersion.current; setListState("loading");
    try { if (searchMode === "semantic" && query) { const r = await semanticPage(account, query, cursor); if (current === scopeVersion.current) { setItems((old) => [...old, ...r.messages]); setCursor(r.next); setListState("ready"); } } else if (account === ALL) { const r = await nextUnifiedPage(streams.current, 25, view === "ALL" ? "" : view, query); if (current === scopeVersion.current) { setItems((old) => [...old, ...r.messages]); setUnifiedMore(r.more); setFailedAccounts(r.failed); setListState("ready"); } } else { const r = await messagesClient.listMessages({ accountId: account, limit: 25, cursor, labelId: view === "ALL" ? "" : view, query }); if (r.messages.some((m) => m.accountId !== account)) throw new Error("invalid account page"); if (current === scopeVersion.current) { setItems((old) => [...old, ...r.messages]); setCursor(r.next); setListState("ready"); } } }
    catch { if (current === scopeVersion.current) setListState("error"); }
  };
  const open = async (sourceAccount: string, id: string, keepThread = false) => {
    const scope = scopeVersion.current; const request = ++messageVersion.current; reply.clearError(); forward.clearError(); setSelected(undefined); setMessageState("loading");
    if (!keepThread) { threadVersion.current++; setThread([]); setThreadCursor(undefined); setThreadState("idle"); }
    try { const r = await messagesClient.getMessage({ accountId: sourceAccount, messageId: id }); if (!r.message || r.message.summary?.accountId !== sourceAccount || r.message.summary.messageId !== id) throw new Error("invalid message"); if (scope === scopeVersion.current && request === messageVersion.current) { setSelected(r.message); setMessageState("ready"); } }
    catch { if (scope === scopeVersion.current && request === messageVersion.current) setMessageState("error"); }
  };
  const loadThread = async (next?: Cursor) => {
    const id = selected?.summary?.threadId; const sourceAccount = selected?.summary?.accountId; if (!id || !sourceAccount || threadState === "loading") return;
    const scope = scopeVersion.current; const request = ++threadVersion.current; setThreadState("loading");
    try { const r = await messagesClient.listMessages({ accountId: sourceAccount, threadId: id, limit: 25, cursor: next }); if (r.messages.some((m) => m.accountId !== sourceAccount || m.threadId !== id)) throw new Error("invalid thread"); if (scope === scopeVersion.current && request === threadVersion.current) { setThread((old) => next ? [...old, ...r.messages] : r.messages); setThreadCursor(r.next); setThreadState("ready"); } }
    catch { if (scope === scopeVersion.current && request === threadVersion.current) setThreadState("error"); }
  };
  const prepareReply = async () => {
    const source = selected?.summary;
    if (!source?.accountId || !source.messageId) return;
    const version = scopeVersion.current; const message = messageVersion.current;
    await reply.prepare(source.accountId, source.messageId, () => version === scopeVersion.current && message === messageVersion.current);
  };
  const prepareForward = async () => {
    const source = selected?.summary;
    if (!source?.accountId || !source.messageId) return;
    const version = scopeVersion.current; const message = messageVersion.current;
    await forward.prepare(source.accountId, source.messageId, () => version === scopeVersion.current && message === messageVersion.current);
  };
  const organize = async (action: string) => {
    const source = selected?.summary;
    if (!source?.accountId || !source.messageId) return;
    const key = JSON.stringify([source.accountId, source.messageId]);
    if (organizing.current.has(key)) return;
    organizing.current.add(key);
    setOrganization((old) => ({ ...old, [key]: "busy" }));
    try {
      const result = await messagesClient.organizeMessage({ accountId: source.accountId, messageId: source.messageId, action });
      if (result.messageId !== source.messageId || !result.captureRefreshRequired) throw new Error("invalid organization receipt");
      setOrganization((old) => ({ ...old, [key]: "done" }));
    } catch (error) {
      const denied = error instanceof ConnectError && error.code === Code.PermissionDenied;
      setOrganization((old) => ({ ...old, [key]: denied ? "denied" : "uncertain" }));
    } finally { organizing.current.delete(key); }
  };
  const selectedOrganization = selected?.summary ? organization[JSON.stringify([selected.summary.accountId, selected.summary.messageId])] : undefined;
  const changeAccount = (value: string) => { if (value === account) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setAccount(value); try { localStorage.setItem(scopeKey, value); } catch { /* Preference storage is optional. */ } };
  const changeMode = (value: string) => { if ((value !== "literal" && value !== "semantic") || value === searchMode) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setSearchMode(value); };
  const changeView = (value: string) => { if (!["INBOX", "SENT", "ALL"].includes(value)) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setView(value); try { localStorage.setItem(viewKey, value); } catch { /* Preference storage is optional. */ } };
  const search = (event: FormEvent<HTMLFormElement>) => { event.preventDefault(); const next = queryInput.trim(); if (new TextEncoder().encode(next).length > 256) { setQueryError(true); return; } setQueryError(false); if (next === query) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setQuery(next); };
  const matchLabel = (source: string) => {
    switch (source) {
      case "snippet": return t(strings.mailSearchSource.snippet);
      case "header:subject": return t(strings.mailSearchSource.subject);
      case "header:from": return t(strings.mailSearchSource.from);
      case "header:to": return t(strings.mailSearchSource.to);
      case "header:cc": return t(strings.mailSearchSource.cc);
      case "plain_text": return t(strings.mailSearchSource.body);
      default: return "";
    }
  };
  const accountLabel = (id: string) => { const a = accounts.find((item) => item.id === id); return a?.displayName && a.address ? `${a.displayName} · ${a.address}` : a?.address || a?.displayName || id; };
  return <section className="follow-workspace" aria-labelledby="captured-mail-title">
    <header className="follow-header"><div><p className="follow-eyebrow">{t(strings.capturedMail.title)}</p><h1 id="captured-mail-title">{t(strings.capturedMail.title)}</h1><p>{t(strings.capturedMail.intro)}</p></div><Link to="/">{t(strings.capturedMail.back)}</Link></header>
    {accountError && <p role="status">{accountError}</p>}
    <label className="follow-account">{t(strings.capturedMail.mailbox)}<RclSelect options={[{ value: "", label: String(t(strings.capturedMail.choose)) }, { value: String(ALL), label: String(t(strings.capturedMail.allAccounts)) }, ...accounts.map((a) => ({ value: String(a.id), label: String(a.displayName || a.address || a.id) }))]} value={account} onValueChange={(selectedValue) => changeAccount(selectedValue)}></RclSelect></label>
    <label className="follow-account">{t(strings.capturedMail.view)}<RclSelect options={[{ value: "INBOX", label: String(t(strings.capturedMail.inbox)) }, { value: "SENT", label: String(t(strings.capturedMail.sent)) }, { value: "ALL", label: String(t(strings.capturedMail.allMail)) }]} value={view} disabled={searchMode === "semantic" && !!query} onValueChange={(selectedValue) => changeView(selectedValue)}></RclSelect></label>
    <label className="follow-account">{t(strings.mailSemantic.mode)}<RclSelect options={[{ value: "literal", label: String(t(strings.mailSemantic.literal)) }, { value: "semantic", label: String(t(strings.mailSemantic.meaning)) }]} value={searchMode} onValueChange={(selectedValue) => changeMode(selectedValue)}></RclSelect></label>
    <form className="mail-search" onSubmit={search}><label>{t(strings.capturedMail.searchLabel)}<RclInput value={queryInput} maxLength={256} onChange={(e) => setQueryInput(e.target.value)} /></label><RclButton type="submit">{t(strings.capturedMail.searchAction)}</RclButton></form>{queryError && <p role="alert">{t(strings.capturedMail.searchTooLong)}</p>}
    {account && <p className="follow-warning">{t(strings.capturedMail.coverage)}</p>}
    {query && searchMode === "literal" && <p className="follow-warning">{t(strings.capturedMail.searchCoverage)}</p>}
    {searchMode === "semantic" && query && <p className="follow-warning">{t(account === ALL ? strings.mailSemantic.chooseAccount : strings.mailSemantic.coverage)}</p>}
    {failedAccounts.length > 0 && <p role="status" className="follow-warning">{t(strings.capturedMail.partial)} {failedAccounts.map(accountLabel).join(", ")}</p>}
    {account && <details className="mail-sync-container"><summary>{t(strings.mailSync.title)}</summary><p>{t(strings.mailSync.stepNote)}</p>{accounts.filter((a) => account === ALL || a.id === account).map((a) => <AccountSyncPanel key={a.id} accountId={a.id} label={accountLabel(a.id)} onUpdated={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }} />)}</details>}
    <div className="follow-layout"><aside className="follow-list" aria-label={t(strings.capturedMail.title)}>
      {listState === "loading" && <p role="status">{t(strings.capturedMail.loading)}</p>}{listState === "error" && <><p role="alert">{t(searchMode === "semantic" && query ? strings.mailSemantic.error : strings.capturedMail.error)}</p><RclButton type="button" onClick={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }}>{t(strings.capturedMail.retry)}</RclButton></>}{listState === "ready" && items.length === 0 && failedAccounts.length === 0 && !(account === ALL ? unifiedMore : cursor) && <p>{t(strings.capturedMail.empty)}</p>}
      {failedAccounts.length > 0 && <RclButton type="button" onClick={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }}>{t(strings.capturedMail.retry)}</RclButton>}
      {items.map((m) => <RclButton type="button" key={`${m.accountId}:${m.messageId}`} aria-pressed={selected?.summary?.messageId === m.messageId && selected.summary.accountId === m.accountId} onClick={() => void open(m.accountId, m.messageId)}><strong>{m.subject || m.messageId}</strong><span>{accountLabel(m.accountId)}</span><span>{m.sender}</span><span>{m.snippet}</span>{query && m.matchSource && matchLabel(m.matchSource) && <span>{t(strings.mailSearchSource.matched)}: {matchLabel(m.matchSource)}</span>}</RclButton>)}
      {(account === ALL ? unifiedMore : !!cursor) && <RclButton type="button" disabled={listState === "loading"} onClick={() => void more()}>{t(strings.capturedMail.more)}</RclButton>}
    </aside><div ref={detailRef} className="follow-detail" tabIndex={-1} aria-label={t(strings.capturedMail.subject)}>
      {messageState === "idle" && <p>{t(strings.capturedMail.select)}</p>}{messageState === "loading" && <p role="status">{t(strings.capturedMail.messageLoading)}</p>}{messageState === "error" && <p role="alert">{t(strings.capturedMail.messageError)}</p>}
      {selected?.summary && <><p className="follow-eyebrow">{t(strings.capturedMail.subject)}</p><h2>{selected.summary.subject || selected.summary.messageId}</h2><p>{t(strings.capturedMail.from)}: {selected.summary.sender}</p><div className="follow-message"><MessageBody payload={selected.payload} htmlText={selected.htmlText} decodedText={selected.plainText} decodedAvailable={selected.plainTextAvailable} unavailable={t(strings.capturedMail.noPlain)} /></div><RclButton type="button" disabled={!selected.summary.threadId || threadState === "loading"} onClick={() => void loadThread()}>{t(strings.capturedMail.showThread)}</RclButton>{!(selected.summary.labelIds ?? []).some((label) => label === "SENT" || label === "DRAFT") && <><RclButton type="button" disabled={reply.busy || forward.busy} onClick={() => void prepareReply()}>{t(strings.draftReply.action)}</RclButton><p>{t(strings.draftReply.warning)}</p>{reply.error && <p role="alert">{t(strings.draftReply.error)}</p>}</>}</>}
      {selected?.summary && <section className="mail-organize" aria-labelledby="mail-organize-title"><h3 id="mail-organize-title">{t(strings.mailOrganize.title)}</h3><p>{t(strings.mailOrganize.note)}</p><div className="mail-organize-actions">
        {([ ["archive", strings.mailOrganize.archive], ["unarchive", strings.mailOrganize.unarchive], ["mark_read", strings.mailOrganize.markRead], ["mark_unread", strings.mailOrganize.markUnread], ["star", strings.mailOrganize.star], ["unstar", strings.mailOrganize.unstar] ] as const).map(([action, label]) => <RclButton type="button" key={action} disabled={selectedOrganization === "busy"} onClick={() => void organize(action)}>{t(label)}</RclButton>)}
      </div>{selectedOrganization === "busy" && <p role="status">{t(strings.mailOrganize.working)}</p>}{selectedOrganization === "done" && <p role="status">{t(strings.mailOrganize.done)}</p>}{selectedOrganization === "uncertain" && <p role="alert">{t(strings.mailOrganize.uncertain)}</p>}{selectedOrganization === "denied" && <p role="alert">{t(strings.mailOrganize.denied)}</p>}</section>}
      {selected?.summary && <><RclButton type="button" disabled={forward.busy || reply.busy} onClick={() => void prepareForward()}>{t(strings.draftForward.action)}</RclButton><p>{t(strings.draftForward.warning)}</p>{forward.error && <p role="alert">{t(strings.draftForward.error)}</p>}<MessageAttachments key={`${selected.summary.accountId}:${selected.summary.messageId}`} account={selected.summary.accountId} message={selected.summary.messageId} payload={selected.payload} /></>}
      {threadState !== "idle" && <section aria-labelledby="captured-thread-title"><h3 id="captured-thread-title">{t(strings.capturedMail.thread)}</h3>{threadState === "loading" && <p role="status">{t(strings.capturedMail.threadLoading)}</p>}{threadState === "error" && <p role="alert">{t(strings.capturedMail.threadError)}</p>}{threadState === "ready" && thread.length === 0 && <p>{t(strings.capturedMail.threadEmpty)}</p>}{thread.map((m) => <RclButton type="button" className="follow-candidate" key={m.messageId} onClick={() => void open(m.accountId, m.messageId, true)}><strong>{m.sender || m.messageId}</strong><span>{m.subject}</span><span>{m.snippet}</span></RclButton>)}{threadCursor && <RclButton type="button" disabled={threadState === "loading" || !selected} onClick={() => void loadThread(threadCursor)}>{t(strings.capturedMail.moreThread)}</RclButton>}</section>}
    </div></div>
  </section>;
}
