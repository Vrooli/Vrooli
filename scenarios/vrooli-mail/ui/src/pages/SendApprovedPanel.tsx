import { useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Draft } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { proposalsClient } from "../api/proposals";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { AttachmentPreview, useAttachmentPreview } from "./attachmentPreview";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

type Receipt = { commandId: string; state: "pending" | "blocked" | "sent"; providerMessageId?: string; providerThreadId?: string };
const keyFor = (account: string, proposal: string) => `vrooli-mail.delivery.${account}.${proposal}`;
function readReceipt(account: string, proposal: string): { receipt?: Receipt; problem: boolean } {
  try {
    const raw = localStorage.getItem(keyFor(account, proposal));
    if (raw === null) return { problem: false };
    const data: unknown = JSON.parse(raw);
    if (data && typeof data === "object" && "commandId" in data && typeof data.commandId === "string" && data.commandId.trim() && "state" in data && (data.state === "pending" || data.state === "blocked" || (data.state === "sent" && "providerMessageId" in data && typeof data.providerMessageId === "string" && data.providerMessageId.trim()))) return { receipt: data as Receipt, problem: false };
  } catch { /* An unreadable reference is not evidence that no send occurred. */ }
  return { problem: true };
}

export function SendApprovedPanel({ account, draft, proposal, reviewedRevision, dirty, busy }: { account: string; draft: Draft; proposal: string; reviewedRevision: string; dirty: boolean; busy: boolean }) {
  const { t } = useTranslation();
  const [initial] = useState(() => readReceipt(account, proposal));
  const [receipt, setReceipt] = useState(initial.receipt); const [problem, setProblem] = useState(initial.problem);
  const [working, setWorking] = useState(false); const [error, setError] = useState(""); const inFlight = useRef(false);
  const [confirmSend, setConfirmSend] = useState(false);
  const changed = dirty || draft.discarded || draft.revision.toString() !== reviewedRevision;
  const attachments = draft.content?.attachmentRefs ?? [];
  const preview = useAttachmentPreview(account, attachments);
  const attachmentsUnavailable = !preview.items;
  const save = (value: Receipt) => { localStorage.setItem(keyFor(account, proposal), JSON.stringify(value)); setReceipt(value); };
  const submit = async (commandId: string) => {
    if (inFlight.current || changed || busy || attachmentsUnavailable) return;
    const next: Receipt = { commandId, state: "pending" };
    try { save(next); } catch { setProblem(true); return; }
    inFlight.current = true; setWorking(true); setError("");
    try {
      const result = await proposalsClient.sendApproved({ accountId: account, proposalId: proposal, commandId });
      if (!result.providerMessageId) throw new Error("missing receipt");
      save({ ...next, state: "sent", providerMessageId: result.providerMessageId, providerThreadId: result.providerThreadId });
    } catch (cause) {
      // PermissionDenied is pre-submit; Aborted means the server released the
      // claim after proving the provider request was not dispatched.
      const code = ConnectError.from(cause).code;
      if (code === Code.PermissionDenied || code === Code.Aborted) {
        try { save({ ...next, state: "blocked" }); } catch { setError(t(strings.sendApproved.unknown)); }
      } else setError(t(strings.sendApproved.unknown));
    } finally { inFlight.current = false; setWorking(false); }
  };
  const send = async () => {
    if (receipt || problem || changed || busy || inFlight.current || attachmentsUnavailable) return;
    const current = readReceipt(account, proposal);
    if (current.problem) { setProblem(true); return; }
    if (current.receipt) { setReceipt(current.receipt); return; }
    setConfirmSend(true);
  };
  const reconcile = async () => {
    if (!receipt || receipt.state === "sent" || inFlight.current) return;
    inFlight.current = true; setWorking(true); setError("");
    try {
      const result = await proposalsClient.reconcileSend({ accountId: account, commandId: receipt.commandId });
      if (!result.providerMessageId) throw new Error("missing receipt");
      save({ ...receipt, state: "sent", providerMessageId: result.providerMessageId, providerThreadId: result.providerThreadId });
    } catch { setError(t(strings.sendApproved.unknown)); }
    finally { inFlight.current = false; setWorking(false); }
  };
  return <section className="draft-send" aria-labelledby="send-title">
    <h4 id="send-title">{t(strings.sendApproved.title)}</h4><p>{t(strings.sendApproved.instruction)}</p>
    <details className="draft-review-preview"><summary>{t(strings.sendApproved.preview)}</summary><dl>
      <dt>{t(strings.sendApproved.from)}</dt><dd>{draft.content?.sender}</dd><dt>{t(strings.sendApproved.to)}</dt><dd>{draft.content?.to.join(", ")}</dd><dt>{t(strings.sendApproved.cc)}</dt><dd>{draft.content?.cc.join(", ") || t(strings.sendApproved.none)}</dd><dt>{t(strings.sendApproved.bcc)}</dt><dd>{draft.content?.bcc.join(", ") || t(strings.sendApproved.none)}</dd><dt>{t(strings.sendApproved.subject)}</dt><dd>{draft.content?.subject}</dd><dt>{t(strings.sendApproved.message)}</dt><dd><pre>{draft.content?.textBody}</pre></dd><dt>{t(strings.sendApproved.html)}</dt><dd><pre>{draft.content?.htmlBody || t(strings.sendApproved.none)}</pre></dd><dt>{t(strings.sendApproved.attachments)}</dt><dd>{preview.items ? <AttachmentPreview items={preview.items} contentIDs={draft.content?.attachmentContentIds} /> : t(preview.error ? strings.outgoingFiles.unavailable : strings.outgoingFiles.loading)}</dd>
    </dl></details>
    {changed && <p>{t(strings.sendApproved.disabled)}</p>}{preview.error && <p role="alert">{t(strings.outgoingFiles.unavailable)}</p>}
    {problem && <p role="alert">{t(strings.sendApproved.storage)}</p>}{error && <p role="alert">{error}</p>}
    {receipt ? <div><p>{receipt.state === "sent" ? t(strings.sendApproved.sent) : receipt.state === "blocked" ? t(strings.sendApproved.blocked) : t(strings.sendApproved.unknown)}</p><p>{t(strings.sendApproved.reference)}: <code>{receipt.commandId}</code>{receipt.providerMessageId && <> · {t(strings.sendApproved.providerMessage)}: <code>{receipt.providerMessageId}</code></>}{receipt.providerThreadId && <> · {t(strings.sendApproved.thread)}: <code>{receipt.providerThreadId}</code></>}</p>{receipt.state === "pending" && <RclButton type="button" disabled={working} onClick={() => void reconcile()}>{working ? t(strings.sendApproved.checking) : t(strings.sendApproved.check)}</RclButton>}{receipt.state === "blocked" && <RclButton type="button" disabled={working || busy || changed || problem || attachmentsUnavailable} onClick={() => void submit(receipt.commandId)}>{t(strings.sendApproved.retry)}</RclButton>}</div> : <RclButton type="button" className="draft-primary" disabled={changed || busy || working || problem || attachmentsUnavailable} onClick={() => void send()}>{t(strings.sendApproved.send)}</RclButton>}
    <AlertDialog open={confirmSend} title={t(strings.sendApproved.send)} description={t(strings.sendApproved.confirm)} destructive onCancel={() => setConfirmSend(false)} onConfirm={() => { setConfirmSend(false); void submit(crypto.randomUUID()); }} confirmLabel={t(strings.sendApproved.send)} />
  </section>;
}
