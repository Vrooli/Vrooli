import { useContext, useEffect, useState } from "react";
import { publisher } from "../../api/channelManager";
import { B } from "../shared";
import { StudioLink } from "../studio";
import { ReleaseWorkspace, useChange } from "./session";
import "./publishing.css";

export function ReleaseReview({ receipt }) {
  const p = receipt.preview;
  if (!p) return <p>Legacy record. Check the original account before any new work.</p>;
  return <>
    <div>
      <small>{p.platformId} · {p.visibility} · {p.route} · {p.lane}</small>
      <strong>{p.destination}</strong>
      <small>{receipt.scheduledAt} · {p.timeZone}</small>
      <small>Expires {p.expiresAt}</small>
    </div>
    <h4>{p.title}</h4>
    <p className="cm-copy">{p.body}</p>
    {p.firstComment && <p>First comment · {p.firstComment}</p>}
    {p.disclosure && <p>Disclosure · {p.disclosure}</p>}
    {p.media.map(item => <div className="cm-proof" key={item.assetId}>
      <strong>{item.role || p.formatKind} · {item.mediaType} {item.language}</strong>
      <small>{item.altText}</small>
      <small>Asset Studio · {item.assetId} · version {item.releaseVersion}</small>
      <code>SHA-256 {item.contentSha256}</code>
      <StudioLink name="Asset Studio" media={item} />
    </div>)}
    <details>
      <summary>Review evidence</summary>
      <div className="cm-proof">
        {receipt.approvedAt && <small>Approved · {receipt.approvedAt}</small>}
        <small>Publisher · {p.identityId} · {p.identityRevision}</small>
        <small>Draft · {receipt.draftId} · {receipt.draftRevisionId}</small>
        <code>{receipt.packageDigest}</code>
        {receipt.attemptId && <small>Attempt · {receipt.attemptId}</small>}
        {receipt.observations.map(o => <small key={o.id}>{o.observedAt} · {o.source.replaceAll("_", " ")} · {o.deliveryStatus.replaceAll("_", " ")} · {o.id}</small>)}
      </div>
    </details>
    {p.origin === "content-desk" && <StudioLink name="Content Desk" draftId={receipt.draftId} />}
  </>;
}

function RecordReport({ receipt, busy, record }) {
  const comment = receipt.preview.firstComment;
  return <form onSubmit={(event) => {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    record({
      ...data,
      publishedAt: new Date(data.publishedAt + "Z").toISOString(),
      releaseId: receipt.id,
      attemptId: receipt.attemptId,
      firstCommentStatus: data.firstCommentStatus || "not_requested",
    });
  }}>
    <label>Platform post ID<input name="platformPostId" required /></label>
    <label>Public post URL<input type="url" name="publishedUrl" required pattern="https://.+" /></label>
    <label>Actual publication time (UTC)
      <input name="publishedAt" required type="datetime-local" step="1" />
    </label>
    {comment && <>
      <label>First comment
        <select required name="firstCommentStatus" defaultValue="">
          <option value="">Select result</option>
          <option value="succeeded">Posted</option>
          <option value="failed">Failed</option>
        </select>
      </label>
      <label>First comment evidence<input name="firstCommentEvidence" required /></label>
    </>}
    <B type="submit" cls="primary" disabled={busy}>Record my report</B>
  </form>;
}

export function ReleaseControls({ releaseId, lazy = false }) {
  const workspace = useContext(ReleaseWorkspace);
  const [receipt, setReceipt] = useState(null);
  const [issued, setIssued] = useState("");
  const [copied, setCopied] = useState(false);
  const { busy, error, run, setError } = useChange();
  useEffect(() => {
    if (lazy) return;
    let active = true;
    publisher.getRelease({releaseId}).then(
      (result) => { if (active) setReceipt(result); },
      (err) => { if (active) setError(err.rawMessage || err.message); },
    );
    return () => { active = false; };
  }, [releaseId, lazy, setError]);
  const refresh = async () => {
    setIssued("");
    setReceipt(await publisher.getRelease({releaseId}));
    await workspace?.refresh();
  };
  function change(fn, begin = false) {
    return run(async () => {
      workspace?.revision();
      setIssued("");
      try {
        const result = await fn({releaseId, packageDigest: receipt.packageDigest});
        setReceipt(result);
        await workspace?.refresh();
        if (begin && result.preview.route === "manual") setIssued(result.attemptId);
      } catch (e) {
        // A transport failure may follow a commit. Hide all write controls
        // until the original record has been read back.
        setReceipt(null);
        throw e;
      }
    });
  }
  const next = receipt?.nextAction;
  const manual = receipt?.preview?.route === "manual";
  return <section className="cm-release" aria-busy={busy}>
    {receipt && <>
      <h3>{({wait:"Scheduled handoff", begin:"Handoff window open", reconcile:"Check the original post",
        review_new_window:"Handoff expired", cancelled:"Reservation cancelled",
        inspect_legacy:"Historical release"})[next] || "Publication evidence"}</h3>
      <ReleaseReview receipt={receipt} />
      {next === "begin" && <B cls="primary" disabled={busy} onClick={() => change(publisher.beginRelease, true)}>
        {manual ? "Begin manual handoff" : "Start approved publication"}
      </B>}
      {["begin", "wait", "review_new_window"].includes(next) &&
        <B cls="line" disabled={busy} onClick={() => change(publisher.cancelRelease)}>Cancel reservation</B>}
      {next === "reconcile" && manual && <>
        {issued && issued === receipt.attemptId ? <>
          <p>Handoff started. Publish once as the reviewed account, then return with the public URL.</p>
          <B cls="line" disabled={copied} onClick={() => run(async () => {
            await navigator.clipboard.writeText(receipt.preview.body);
            setCopied(true);
          })}>{copied ? "Caption copied" : "Copy exact caption"}</B>
        </> : <p role="alert">A handoff already started. Check the account history and public profile. Do not post again. Leave this on hold if there is no evidence.</p>}
        <RecordReport receipt={receipt} busy={busy} record={(data) => change(() => publisher.reportPublication(data))} />
      </>}
      {next === "reconcile" && !manual && <p role="alert">Publication is unconfirmed. Check the original attempt without sending it again.</p>}
      {receipt.publishedUrl && <>
        <strong>{receipt.outcomeSource === "verified_provider_receipt" ? "Verified by provider" : "Owner report · independent verification pending"}</strong>
        <a href={receipt.publishedUrl} target="_blank" rel="noreferrer">{receipt.publishedUrl}</a>
        <small>{receipt.publishedAt} · First comment {receipt.firstCommentStatus.replaceAll("_", " ")}</small>
      </>}
      {(next === "check_report" || next === "reconcile") &&
        <B cls="line" disabled={busy} onClick={() => change(publisher.reconcileRelease)}>Check provider evidence</B>}
      {receipt.deliveryError && <p role="alert">{receipt.deliveryError}</p>}
      {next === "deliver" && <B cls="primary" disabled={busy} onClick={() => run(async () => {
        await publisher.deliverReleaseOutcome({releaseId});
        await refresh();
      })}>Send this result to Content Desk</B>}
      {receipt.deliveryStatus === "delivered" && <small>Content Desk acknowledged this result.</small>}
    </>}
    {error && <p role="alert">{error}</p>}
    <B cls="link" disabled={busy} onClick={() => run(refresh)}>{receipt || error ? "Refresh release" : "Inspect release"}</B>
  </section>;
}
