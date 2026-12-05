import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import type { Account } from "@vrooli/proto-types/vrooli-mail/v1/accounts/accounts_pb";
import type { FollowUpEntry } from "@vrooli/proto-types/vrooli-mail/v1/proposals/proposals_pb";
import type { Cursor, Message, MessageSummary } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { accountsClient } from "../api/drafts";
import { proposalsClient } from "../api/proposals";
import { messagesClient } from "../api/messages";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { plainText } from "../lib/mailContent";
import "./follow-ups.css";

export function FollowUpsPage() {
  const { t } = useTranslation();
  const [accounts, setAccounts] = useState<Account[]>([]); const [account, setAccount] = useState(""); const [accountError, setAccountError] = useState("");
  const [entries, setEntries] = useState<FollowUpEntry[]>([]); const [after, setAfter] = useState(""); const [listState, setListState] = useState<"idle" | "loading" | "ready" | "error">("idle");
  const [retry, setRetry] = useState(0);
  const [selected, setSelected] = useState<FollowUpEntry>();
  const [candidates, setCandidates] = useState<MessageSummary[]>([]); const [cursor, setCursor] = useState<Cursor>(); const [candidateState, setCandidateState] = useState<"idle" | "loading" | "ready" | "error">("idle");
  const [detail, setDetail] = useState<Message>(); const [detailError, setDetailError] = useState(false);
  const generation = useRef(0); const listGeneration = useRef(0); const detailGeneration = useRef(0);
  useEffect(() => { let active = true; accountsClient.listAccounts({}).then((r) => { if (active) { setAccounts(r.accounts); setAccountError(r.incomplete ? t(strings.followUps.incomplete) : ""); } }).catch(() => { if (active) setAccountError(t(strings.followUps.accountsError)); }); return () => { active = false; }; }, [t]);
  useEffect(() => {
    let active = true; setEntries([]); setAfter(""); setSelected(undefined); setCandidates([]); setCursor(undefined); setCandidateState("idle"); setDetail(undefined);
    if (!account) { setListState("idle"); return () => { active = false; }; }
    setListState("loading");
    proposalsClient.listFollowUps({ accountId: account, limit: 25 }).then((r) => { if (active) { setEntries(r.entries); setAfter(r.nextCommandId); setListState("ready"); } }).catch(() => { if (active) setListState("error"); });
    return () => { active = false; };
  }, [account, retry]);
  const more = async () => {
    if (!after || listState === "loading") return;
    const current = listGeneration.current; setListState("loading");
    try { const r = await proposalsClient.listFollowUps({ accountId: account, limit: 25, afterCommandId: after }); if (listGeneration.current === current) { setEntries((old) => [...old, ...r.entries]); setAfter(r.nextCommandId); setListState("ready"); } }
    catch { if (listGeneration.current === current) setListState("error"); }
  };
  const check = async (next?: Cursor) => {
    const f = selected?.followUp; if (!f || !f.providerThreadId || !f.internetMessageId || candidateState === "loading") return;
    const current = generation.current; detailGeneration.current++; setCandidateState("loading"); setDetail(undefined); setDetailError(false);
    try { const r = await messagesClient.listMessages({ accountId: account, threadId: f.providerThreadId, referencesMessageId: f.internetMessageId, limit: 25, cursor: next }); if (generation.current === current) { setCandidates((old) => next ? [...old, ...r.messages] : r.messages); setCursor(r.next); setCandidateState("ready"); } }
    catch { if (generation.current === current) setCandidateState("error"); }
  };
  const openMessage = async (id: string) => {
    const current = generation.current; const request = ++detailGeneration.current; setDetail(undefined); setDetailError(false);
    try { const r = await messagesClient.getMessage({ accountId: account, messageId: id }); if (!r.message) throw new Error("missing message"); if (generation.current === current && detailGeneration.current === request) setDetail(r.message); }
    catch { if (generation.current === current && detailGeneration.current === request) setDetailError(true); }
  };
  const choose = (entry: FollowUpEntry) => { generation.current++; detailGeneration.current++; setSelected(entry); setCandidates([]); setCursor(undefined); setCandidateState("idle"); setDetail(undefined); setDetailError(false); };
  return <section className="follow-workspace" aria-labelledby="follow-title">
    <header className="follow-header"><div><p className="follow-eyebrow">{t(strings.followUps.title)}</p><h1 id="follow-title">{t(strings.followUps.subtitle)}</h1><p>{t(strings.followUps.intro)}</p></div><Link to="/drafts">{t(strings.followUps.back)}</Link></header>
    {accountError && <p role="status">{accountError}</p>}
    <label className="follow-account">{t(strings.followUps.mailbox)}<select value={account} onChange={(e) => { generation.current++; listGeneration.current++; detailGeneration.current++; setSelected(undefined); setEntries([]); setCandidates([]); setDetail(undefined); setAccount(e.target.value); }}><option value="">{t(strings.followUps.choose)}</option>{accounts.map((a) => <option key={a.id} value={a.id}>{a.displayName || a.address || a.id}</option>)}</select></label>
    <div className="follow-layout"><aside className="follow-list" aria-label={t(strings.followUps.title)}>
      {listState === "loading" && <p role="status">{t(strings.followUps.loading)}</p>}{listState === "error" && <><p role="alert">{t(strings.followUps.loadError)}</p><button type="button" onClick={() => { generation.current++; listGeneration.current++; detailGeneration.current++; setRetry((n) => n + 1); }}>{t(strings.followUps.retry)}</button></>}
      {listState === "ready" && entries.length === 0 && <p>{t(strings.followUps.empty)}</p>}
      {entries.map((entry) => <button key={entry.commandId} type="button" aria-pressed={entry.commandId === selected?.commandId} onClick={() => choose(entry)}><strong>{entry.followUp?.owner}</strong><span>{t(strings.followUps.thread)} · {entry.followUp?.providerThreadId}</span></button>)}
      {after && <button type="button" disabled={listState === "loading"} onClick={() => void more()}>{t(strings.followUps.more)}</button>}
    </aside><div className="follow-detail">{selected?.followUp ? <>
      <p className="follow-eyebrow">{t(strings.followUps.plan)}</p><h2>{selected.followUp.owner}</h2>
      <dl><div><dt>{t(strings.followUps.onReply)}</dt><dd>{selected.followUp.onReply}</dd></div><div><dt>{t(strings.followUps.onSilence)}</dt><dd>{selected.followUp.onSilence}</dd></div><div><dt>{t(strings.followUps.thread)}</dt><dd>{selected.followUp.providerThreadId}</dd></div></dl>
      <button type="button" disabled={candidateState === "loading" || !selected.followUp.internetMessageId} onClick={() => void check()}>{t(strings.followUps.checkReplies)}</button>
      {candidateState !== "idle" && <section aria-labelledby="candidate-heading"><h3 id="candidate-heading">{t(strings.followUps.candidates)}</h3><p className="follow-warning">{t(strings.followUps.warning)}</p>{candidateState === "loading" && <p role="status">{t(strings.followUps.checking)}</p>}{candidateState === "error" && <p role="alert">{t(strings.followUps.messageError)}</p>}{candidateState === "ready" && candidates.length === 0 && <p>{t(strings.followUps.noMatches)}</p>}{candidates.map((m) => <button className="follow-candidate" key={m.messageId} type="button" onClick={() => void openMessage(m.messageId)}><strong>{m.sender || m.messageId}</strong><span>{m.subject}</span><span>{m.snippet}</span></button>)}{cursor && <button type="button" disabled={candidateState === "loading"} onClick={() => void check(cursor)}>{t(strings.followUps.moreMessages)}</button>}</section>}
      {detailError && <p role="alert">{t(strings.followUps.detailError)}</p>}{detail && <section className="follow-message" aria-labelledby="captured-heading"><button type="button" onClick={() => setDetail(undefined)}>{t(strings.followUps.close)}</button><h3 id="captured-heading">{t(strings.followUps.captured)}</h3><p>{detail.summary?.sender} · {detail.summary?.subject}</p><pre>{plainText(detail.payload) ?? t(strings.followUps.noPlain)}</pre></section>}
    </> : <p>{t(strings.followUps.choosePlan)}</p>}</div></div>
  </section>;
}
