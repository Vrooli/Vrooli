import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import type { Account } from "@vrooli/proto-types/vrooli-mail/v1/accounts/accounts_pb";
import type { Cursor, Message, MessageSummary } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { accountsClient } from "../api/drafts";
import { messagesClient } from "../api/messages";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { plainText } from "../lib/mailContent";
import { createUnifiedStreams, nextUnifiedPage, type UnifiedStreams } from "../lib/unifiedMail";
import { AccountSyncPanel } from "./AccountSyncPanel";
import "./follow-ups.css";

type LoadState = "idle" | "loading" | "ready" | "error";
const ALL = "*";
const scopeKey = "vrooli-mail.captured-scope";
const viewKey = "vrooli-mail.captured-view";
function initialView(): string { try { const saved = localStorage.getItem(viewKey); return saved === "SENT" || saved === "ALL" ? saved : "INBOX"; } catch { return "INBOX"; } }
export function CapturedMailPage() {
  const { t } = useTranslation();
  const [accounts, setAccounts] = useState<Account[]>([]); const [account, setAccount] = useState(""); const [accountError, setAccountError] = useState("");
  const [view, setView] = useState(initialView);
  const [queryInput, setQueryInput] = useState(""); const [query, setQuery] = useState("");
  const [queryError, setQueryError] = useState(false);
  const [items, setItems] = useState<MessageSummary[]>([]); const [cursor, setCursor] = useState<Cursor>(); const [listState, setListState] = useState<LoadState>("idle"); const [retry, setRetry] = useState(0);
  const [selected, setSelected] = useState<Message>(); const [messageState, setMessageState] = useState<LoadState>("idle");
  const [thread, setThread] = useState<MessageSummary[]>([]); const [threadCursor, setThreadCursor] = useState<Cursor>(); const [threadState, setThreadState] = useState<LoadState>("idle");
  const scopeVersion = useRef(0); const messageVersion = useRef(0); const threadVersion = useRef(0);
  const streams = useRef<UnifiedStreams>([]); const [unifiedMore, setUnifiedMore] = useState(false); const [failedAccounts, setFailedAccounts] = useState<string[]>([]);
  useEffect(() => { let active = true; accountsClient.listAccounts({}).then((r) => { if (active) { setAccounts(r.accounts); setAccountError(r.incomplete ? t(strings.capturedMail.incomplete) : ""); setAccount((old) => { if (old) return old; let saved = ""; try { saved = localStorage.getItem(scopeKey) ?? ""; } catch { /* Preference storage is optional. */ } return saved === ALL || r.accounts.some((a) => a.id === saved) ? saved : ALL; }); } }).catch(() => { if (active) setAccountError(t(strings.capturedMail.accountsError)); }); return () => { active = false; }; }, [t]);
  useEffect(() => {
    let active = true; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setCursor(undefined); setUnifiedMore(false); setFailedAccounts([]); setSelected(undefined); setMessageState("idle"); setThread([]); setThreadCursor(undefined); setThreadState("idle");
    if (!account) { setListState("idle"); return () => { active = false; }; }
    setListState("loading");
    if (account === ALL) {
      const current = createUnifiedStreams(accounts.map((a) => a.id)); streams.current = current;
      void nextUnifiedPage(current, 25, view === "ALL" ? "" : view, query).then((r) => { if (active) { setItems(r.messages); setUnifiedMore(r.more); setFailedAccounts(r.failed); setListState("ready"); } });
    } else messagesClient.listMessages({ accountId: account, limit: 25, labelId: view === "ALL" ? "" : view, query }).then((r) => { if (r.messages.some((m) => m.accountId !== account)) throw new Error("invalid account page"); if (active) { setItems(r.messages); setCursor(r.next); setListState("ready"); } }).catch(() => { if (active) setListState("error"); });
    return () => { active = false; };
  }, [account, accounts, retry, view, query]);
  const more = async () => {
    if ((account === ALL ? !unifiedMore : !cursor) || listState === "loading") return;
    const current = scopeVersion.current; setListState("loading");
    try { if (account === ALL) { const r = await nextUnifiedPage(streams.current, 25, view === "ALL" ? "" : view, query); if (current === scopeVersion.current) { setItems((old) => [...old, ...r.messages]); setUnifiedMore(r.more); setFailedAccounts(r.failed); setListState("ready"); } } else { const r = await messagesClient.listMessages({ accountId: account, limit: 25, cursor, labelId: view === "ALL" ? "" : view, query }); if (r.messages.some((m) => m.accountId !== account)) throw new Error("invalid account page"); if (current === scopeVersion.current) { setItems((old) => [...old, ...r.messages]); setCursor(r.next); setListState("ready"); } } }
    catch { if (current === scopeVersion.current) setListState("error"); }
  };
  const open = async (sourceAccount: string, id: string, keepThread = false) => {
    const scope = scopeVersion.current; const request = ++messageVersion.current; setSelected(undefined); setMessageState("loading");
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
  const changeAccount = (value: string) => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setAccount(value); try { localStorage.setItem(scopeKey, value); } catch { /* Preference storage is optional. */ } };
  const changeView = (value: string) => { if (!["INBOX", "SENT", "ALL"].includes(value)) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setView(value); try { localStorage.setItem(viewKey, value); } catch { /* Preference storage is optional. */ } };
  const search = (event: FormEvent<HTMLFormElement>) => { event.preventDefault(); const next = queryInput.trim(); if (new TextEncoder().encode(next).length > 256) { setQueryError(true); return; } setQueryError(false); if (next === query) return; scopeVersion.current++; messageVersion.current++; threadVersion.current++; setItems([]); setSelected(undefined); setThread([]); setQuery(next); };
  const accountLabel = (id: string) => { const a = accounts.find((item) => item.id === id); return a?.displayName && a.address ? `${a.displayName} · ${a.address}` : a?.address || a?.displayName || id; };
  return <section className="follow-workspace" aria-labelledby="captured-mail-title">
    <header className="follow-header"><div><p className="follow-eyebrow">{t(strings.capturedMail.title)}</p><h1 id="captured-mail-title">{t(strings.capturedMail.title)}</h1><p>{t(strings.capturedMail.intro)}</p></div><Link to="/">{t(strings.capturedMail.back)}</Link></header>
    {accountError && <p role="status">{accountError}</p>}
    <label className="follow-account">{t(strings.capturedMail.mailbox)}<select value={account} onChange={(e) => changeAccount(e.target.value)}><option value="">{t(strings.capturedMail.choose)}</option><option value={ALL}>{t(strings.capturedMail.allAccounts)}</option>{accounts.map((a) => <option key={a.id} value={a.id}>{a.displayName || a.address || a.id}</option>)}</select></label>
    <label className="follow-account">{t(strings.capturedMail.view)}<select value={view} onChange={(e) => changeView(e.target.value)}><option value="INBOX">{t(strings.capturedMail.inbox)}</option><option value="SENT">{t(strings.capturedMail.sent)}</option><option value="ALL">{t(strings.capturedMail.allMail)}</option></select></label>
    <form className="mail-search" onSubmit={search}><label>{t(strings.capturedMail.searchLabel)}<input value={queryInput} maxLength={256} onChange={(e) => setQueryInput(e.target.value)} /></label><button type="submit">{t(strings.capturedMail.searchAction)}</button></form>{queryError && <p role="alert">{t(strings.capturedMail.searchTooLong)}</p>}
    {account && <p className="follow-warning">{t(strings.capturedMail.coverage)}</p>}
    {query && <p className="follow-warning">{t(strings.capturedMail.searchCoverage)}</p>}
    {failedAccounts.length > 0 && <p role="status" className="follow-warning">{t(strings.capturedMail.partial)} {failedAccounts.map(accountLabel).join(", ")}</p>}
    {account && <details className="mail-sync-container"><summary>{t(strings.mailSync.title)}</summary><p>{t(strings.mailSync.stepNote)}</p>{accounts.filter((a) => account === ALL || a.id === account).map((a) => <AccountSyncPanel key={a.id} accountId={a.id} label={accountLabel(a.id)} onUpdated={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }} />)}</details>}
    <div className="follow-layout"><aside className="follow-list" aria-label={t(strings.capturedMail.title)}>
      {listState === "loading" && <p role="status">{t(strings.capturedMail.loading)}</p>}{listState === "error" && <><p role="alert">{t(strings.capturedMail.error)}</p><button type="button" onClick={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }}>{t(strings.capturedMail.retry)}</button></>}{listState === "ready" && items.length === 0 && failedAccounts.length === 0 && !(account === ALL ? unifiedMore : cursor) && <p>{t(strings.capturedMail.empty)}</p>}
      {failedAccounts.length > 0 && <button type="button" onClick={() => { scopeVersion.current++; messageVersion.current++; threadVersion.current++; setRetry((v) => v + 1); }}>{t(strings.capturedMail.retry)}</button>}
      {items.map((m) => <button type="button" key={`${m.accountId}:${m.messageId}`} aria-pressed={selected?.summary?.messageId === m.messageId && selected.summary.accountId === m.accountId} onClick={() => void open(m.accountId, m.messageId)}><strong>{m.subject || m.messageId}</strong><span>{accountLabel(m.accountId)}</span><span>{m.sender}</span><span>{m.snippet}</span></button>)}
      {(account === ALL ? unifiedMore : !!cursor) && <button type="button" disabled={listState === "loading"} onClick={() => void more()}>{t(strings.capturedMail.more)}</button>}
    </aside><div className="follow-detail">
      {messageState === "idle" && <p>{t(strings.capturedMail.select)}</p>}{messageState === "loading" && <p role="status">{t(strings.capturedMail.messageLoading)}</p>}{messageState === "error" && <p role="alert">{t(strings.capturedMail.messageError)}</p>}
      {selected?.summary && <><p className="follow-eyebrow">{t(strings.capturedMail.subject)}</p><h2>{selected.summary.subject || selected.summary.messageId}</h2><p>{t(strings.capturedMail.from)}: {selected.summary.sender}</p><div className="follow-message"><pre>{plainText(selected.payload) ?? t(strings.capturedMail.noPlain)}</pre></div><button type="button" disabled={!selected.summary.threadId || threadState === "loading"} onClick={() => void loadThread()}>{t(strings.capturedMail.showThread)}</button></>}
      {threadState !== "idle" && <section aria-labelledby="captured-thread-title"><h3 id="captured-thread-title">{t(strings.capturedMail.thread)}</h3>{threadState === "loading" && <p role="status">{t(strings.capturedMail.threadLoading)}</p>}{threadState === "error" && <p role="alert">{t(strings.capturedMail.threadError)}</p>}{threadState === "ready" && thread.length === 0 && <p>{t(strings.capturedMail.threadEmpty)}</p>}{thread.map((m) => <button type="button" className="follow-candidate" key={m.messageId} onClick={() => void open(m.accountId, m.messageId, true)}><strong>{m.sender || m.messageId}</strong><span>{m.subject}</span><span>{m.snippet}</span></button>)}{threadCursor && <button type="button" disabled={threadState === "loading" || !selected} onClick={() => void loadThread(threadCursor)}>{t(strings.capturedMail.moreThread)}</button>}</section>}
    </div></div>
  </section>;
}
