import { useRef, useState, type FormEvent } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Draft } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { proposalsClient } from "../api/proposals";
import { SendApprovedPanel } from "./SendApprovedPanel";
import { useHubDecisionUrl } from "../api/hubDecisionUrl";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { AttachmentPreview, useAttachmentPreview } from "./attachmentPreview";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { FileUpload } from "@vrooli/react-component-library/FileUpload/0";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

type Reference = { proposalId: string; revision: string; askId?: string; usable?: boolean };
const storageKey = (account: string, draft: string) => `vrooli-mail.review.${account}.${draft}`;
function readReference(account: string, draft: string): { reference?: Reference; problem: boolean } {
  try {
    const raw = localStorage.getItem(storageKey(account, draft));
    if (raw === null) return { problem: false };
    const value: unknown = JSON.parse(raw);
    if (value && typeof value === "object" && "proposalId" in value && typeof value.proposalId === "string" && value.proposalId.trim() && "revision" in value && typeof value.revision === "string" && /^\d+$/.test(value.revision)) return { reference: value as Reference, problem: false };
  } catch { /* An inaccessible or malformed slot is not evidence of absence. */ }
  return { problem: true };
}
function readHistory(account: string, draft: string): Reference[] {
  try {
    const prefix = `${storageKey(account, draft)}.revision.`;
    return Object.keys(localStorage).filter((key) => key.startsWith(prefix)).flatMap((key) => {
      const value: unknown = JSON.parse(localStorage.getItem(key) ?? "null");
      return value && typeof value === "object" && "proposalId" in value && typeof value.proposalId === "string" && "revision" in value && typeof value.revision === "string" ? [value as Reference] : [];
    });
  } catch { return []; }
}

export function ReviewRequestPanel({ account, draft, dirty, busy }: { account: string; draft: Draft; dirty: boolean; busy: boolean }) {
  const { t } = useTranslation();
  const [initialSlot] = useState(() => readReference(account, draft.id));
  const [reference, setReference] = useState(initialSlot.reference);
  const hub = useHubDecisionUrl(reference?.askId);
  const [storageProblem, setStorageProblem] = useState(initialSlot.problem);
  const [history, setHistory] = useState(() => readHistory(account, draft.id));
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [verification, setVerification] = useState("unverified");
  const outgoing = useAttachmentPreview(account, draft.content?.attachmentRefs ?? []);
  const [reviewFiles, setReviewFiles] = useState<File[]>([]);
  const pendingRequest = useRef<Parameters<typeof proposalsClient.requestReview>[0]>();
  const submitting = useRef(false);
  const preparing = useRef(false);
  const saveReference = (next: Reference) => { localStorage.setItem(storageKey(account, draft.id), JSON.stringify(next)); setReference(next); };
  const submit = async (input: Parameters<typeof proposalsClient.requestReview>[0], next: Reference, firstAttempt: boolean) => {
    if (submitting.current) return;
    submitting.current = true;
    setWorking(true); setError("");
    try {
      const result = await proposalsClient.requestReview(input);
      saveReference({ ...next, askId: result.askId, usable: result.usable });
      pendingRequest.current = undefined;
    } catch (cause) {
      const code = ConnectError.from(cause).code;
      // A rejection of a later attempt does not resolve an earlier lost reply.
      if (firstAttempt && (code === Code.InvalidArgument || code === Code.PermissionDenied)) {
        try {
          localStorage.removeItem(storageKey(account, draft.id));
          setReference(undefined); pendingRequest.current = undefined;
          setError(code === Code.PermissionDenied ? "Review access was denied. Check your account permissions and try again." : "Review details or the saved message are invalid. Correct them and try again.");
        } catch { setError("The request was rejected, but its reference could not be cleared from browser storage."); }
      } else setError("The review request may have reached Notification Hub. Check its status using the same reference before taking further action.");
    } finally { submitting.current = false; setWorking(false); }
  };
  const request = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (reference || storageProblem || submitting.current || preparing.current || !account || dirty || busy || draft.discarded || working || !outgoing.items) return;
    const data = new FormData(event.currentTarget);
    const deadline = Math.floor(new Date(String(data.get("deadline"))).getTime() / 1000);
    const checked = verification === "unverified" ? 0 : Math.floor(new Date(String(data.get("checked"))).getTime() / 1000);
    if (!Number.isFinite(deadline) || deadline <= Date.now() / 1000 || deadline > Date.now() / 1000 + 30 * 86400 || (verification !== "unverified" && (!Number.isFinite(checked) || checked <= 0))) { setError("Choose a future review deadline within 30 days and, if applicable, a valid verification date."); return; }
    if (reviewFiles.length > 16 || reviewFiles.reduce((total, file) => total + file.size, 0) > 64 * 1024 * 1024 || reviewFiles.some((file) => !file.name.trim() || file.name.length > 256)) { setError(t(strings.reviewFiles.limit)); return; }
    let files: { name: string; ref: string; sha256: string; content: Uint8Array; mediaType: string }[];
    preparing.current = true;
    try {
      files = await Promise.all(reviewFiles.map(async (file, index) => {
        const content = new Uint8Array(await file.arrayBuffer());
        const hash = await crypto.subtle.digest("SHA-256", content);
        const sha256 = Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, "0")).join("");
        return { name: file.name, ref: `review-${index + 1}`, sha256, content, mediaType: file.type || "application/octet-stream" };
      }));
    } catch { setError(t(strings.reviewFiles.readError)); return; }
    finally { preparing.current = false; }
    // Another view may have started a review after this editor was opened.
    const existing = readReference(account, draft.id);
    if (existing.problem) { setStorageProblem(true); return; }
    if (existing.reference) { setReference(existing.reference); setError("A review reference already exists for this draft. Check it before requesting another review."); return; }
    const next = { proposalId: crypto.randomUUID(), revision: draft.revision.toString() };
    try { saveReference(next); } catch { setError("This browser could not save the review reference. Enable browser storage before requesting review."); return; }
    const input = { accountId: account, draftId: draft.id, draftRevision: draft.revision, proposalId: next.proposalId, question: String(data.get("question")), why: String(data.get("why")), verificationStatus: verification, verificationDetails: String(data.get("verificationDetails")), verificationCheckedAtUnix: BigInt(checked), followUpOwner: String(data.get("followUpOwner")), followUpAgentRunId: String(data.get("followUpAgentRunId") || ""), onReply: String(data.get("onReply")), onSilence: String(data.get("onSilence")), notifyAccountOwner: data.get("notifyAccountOwner") === "on", deadlineUnix: BigInt(deadline), reviewFiles: files };
    pendingRequest.current = input;
    await submit(input, next, true);
  };
  const reconcile = async () => {
    if (!reference || working) return;
    setWorking(true); setError("");
    try { const result = await proposalsClient.reconcileReview({ accountId: account, proposalId: reference.proposalId }); saveReference({ ...reference, askId: result.askId, usable: result.usable }); }
    catch { setError("The review status is still unknown. Keep this reference and check again; no new request was created."); }
    finally { setWorking(false); }
  };
  const reconcileEarlier = async (item: Reference) => {
    if (working) return;
    setWorking(true); setError("");
    try {
      const result = await proposalsClient.reconcileReview({ accountId: account, proposalId: item.proposalId });
      localStorage.setItem(`${storageKey(account, draft.id)}.revision.${item.revision}`, JSON.stringify({ ...item, askId: result.askId, usable: result.usable }));
      setHistory(readHistory(account, draft.id));
    } catch { setError("The earlier review status is still unknown. Keep its reference and check again."); }
    finally { setWorking(false); }
  };
  const reviewChangedDraft = () => {
    if (!reference || reference.revision === draft.revision.toString() || working || dirty || busy) return;
    try {
      // Preserve the earlier reference, including an uncertain one, before
      // allowing a different saved revision to acquire its own proposal.
      localStorage.setItem(`${storageKey(account, draft.id)}.revision.${reference.revision}`, JSON.stringify(reference));
      localStorage.removeItem(storageKey(account, draft.id));
      setHistory(readHistory(account, draft.id)); setReference(undefined); pendingRequest.current = undefined; setError("");
    } catch { setError("The previous review reference could not be preserved. Check browser storage and try again."); }
  };
  if (!account || draft.discarded) return null;
  return <section className="draft-review" aria-labelledby="review-title">
    <p className="draft-eyebrow">Decision review</p><h3 id="review-title">Review before sending</h3>
    <p>Request a decision on the saved message and its context. This request does not send email.</p>
    {history.length > 0 && <details><summary>Earlier review references</summary>{history.map((item) => <div key={item.proposalId}><p>Revision {item.revision}: <code>{item.proposalId}</code>{item.askId && <> · Hub request: <code>{item.askId}</code></>}</p><RclButton type="button" disabled={working} onClick={() => void reconcileEarlier(item)}>Check earlier review status</RclButton></div>)}</details>}
    {dirty && <p role="status">Save your changes before requesting review.</p>}
    {storageProblem && <p role="alert" className="draft-error">The saved review reference cannot be read. Restore browser storage or recover the existing request before starting another review.</p>}
    {error && <p role="alert" className="draft-error">{error}</p>}
    {reference && !working ? <div className="draft-review-status">
      <p>{reference.askId ? (reference.usable ? "Review request submitted to Notification Hub. A decision is still required there." : "The review request needs attention in Notification Hub.") : "Review request status is unknown."}</p>
      {reference.revision !== draft.revision.toString() && <p>The saved draft has changed since revision {reference.revision}. This review does not cover the current version.</p>}
      <p>Review reference: <code>{reference.proposalId}</code>{reference.askId && <> · Hub request: <code>{reference.askId}</code></>}</p>
      {hub.status === "ready" && hub.url && <p><a href={hub.url} target="_blank" rel="noopener noreferrer">{t(strings.hubLink.open)}</a></p>}
      {reference.askId && hub.status === "error" && <p>{t(strings.hubLink.unavailable)}</p>}
      <RclButton type="button" disabled={working} onClick={() => void reconcile()}>Check review status</RclButton>
      {!reference.askId && pendingRequest.current && reference.revision === draft.revision.toString() && <RclButton type="button" disabled={dirty || busy || working} onClick={() => { if (pendingRequest.current) void submit(pendingRequest.current, reference, false); }}>Retry same review request</RclButton>}
      {reference.revision !== draft.revision.toString() && <RclButton type="button" disabled={dirty || busy} onClick={reviewChangedDraft}>Review current revision</RclButton>}
      {reference.askId && reference.usable && <SendApprovedPanel key={reference.proposalId} account={account} draft={draft} proposal={reference.proposalId} reviewedRevision={reference.revision} dirty={dirty} busy={busy} />}
    </div> : <form onSubmit={(event) => void request(event)}>
      <details className="draft-review-preview"><summary>Preview saved message · revision {draft.revision.toString()}</summary><dl><dt>From</dt><dd>{draft.content?.sender || "(empty)"}</dd><dt>To</dt><dd>{draft.content?.to.join(", ") || "(empty)"}</dd><dt>Cc</dt><dd>{draft.content?.cc.join(", ") || "(none)"}</dd><dt>Bcc</dt><dd>{draft.content?.bcc.join(", ") || "(none)"}</dd><dt>Subject</dt><dd>{draft.content?.subject || "(empty)"}</dd><dt>Message</dt><dd><pre>{draft.content?.textBody || "(empty)"}</pre></dd><dt>HTML source</dt><dd><pre>{draft.content?.htmlBody || "(none)"}</pre></dd></dl></details>
      <p>{t(strings.outgoingFiles.label)}</p>{outgoing.items ? <AttachmentPreview items={outgoing.items} contentIDs={draft.content?.attachmentContentIds} /> : <p role={outgoing.error ? "alert" : "status"}>{t(outgoing.error ? strings.outgoingFiles.unavailable : strings.outgoingFiles.loading)}</p>}
      <fieldset disabled={working || busy || dirty || storageProblem}>
        <label>Decision question<RclInput name="question" required defaultValue="Should this email be sent?" /></label>
        <label>Why is this email needed?<RclTextarea name="why" required rows={3} /></label>
        <label>Recipient verification<RclSelect options={[{ value: "unverified", label: "Not verified" }, { value: "partial", label: "Partially verified" }, { value: "verified", label: "Verified" }]} value={verification} onValueChange={(selectedValue) => setVerification(selectedValue)}></RclSelect></label>
        <label>Verification details<RclTextarea name="verificationDetails" required rows={2} placeholder="What is known, and what remains uncertain?" /></label>
        {verification !== "unverified" && <label>Verification checked at<RclInput name="checked" type="datetime-local" required /></label>}
        <label>Follow-up owner<RclInput name="followUpOwner" required /></label>
        <label>{t(strings.followUpRun.label)}<RclInput name="followUpAgentRunId" maxLength={256} pattern="[A-Za-z0-9_-]+" /></label><p>{t(strings.followUpRun.explanation)}</p>
        <label>What happens on reply?<RclTextarea name="onReply" required rows={2} /></label>
        <label>What happens without a reply?<RclTextarea name="onSilence" required rows={2} /></label>
        <RclCheckbox name="notifyAccountOwner" defaultChecked label={t(strings.replyNotice.choice)} />
        <p>{t(strings.replyNotice.explanation)}</p>
        <label>Decision deadline<RclInput name="deadline" type="datetime-local" required /></label>
      </fieldset>
      <FileUpload multiple disabled={working || busy || dirty || storageProblem} onFiles={(files) => setReviewFiles(Array.from(files))}>{t(strings.reviewFiles.label)}</FileUpload>
      {reviewFiles.length > 0 && <p role="status" className="text-sm text-app-muted-foreground">{reviewFiles.map((file) => file.name).join(", ")}</p>}
      <p>{t(strings.reviewFiles.explanation)}</p>
      <RclButton type="submit" className="draft-primary" disabled={working || busy || dirty || storageProblem || !outgoing.items}>Request review</RclButton>
    </form>}
  </section>;
}
