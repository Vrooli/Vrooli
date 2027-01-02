import { useContext, useState } from "react";
import { publisher } from "../../api/channelManager";
import { B } from "../shared";
import { slotChoices } from "../clock";
import { ReleaseReview } from "./ReleaseControls";
import { PublisherBinding } from "./PublisherBinding";
import { ReleaseWorkspace, useChange } from "./session";

export function Reserve({ post, account, zone, draftPreview }) {
  const workspace = useContext(ReleaseWorkspace);
  const slots = slotChoices(post, zone);
  const [offset, choose] = useState(slots.length === 1 ? slots[0].offset : "");
  const [review, setReview] = useState(null);
  const [minutes, setMinutes] = useState(60);
  const { busy, error, run } = useChange();
  if (!account.identityId) return <PublisherBinding account={account} index={post.a} />;
  const slot = slots.find(s => s.offset === offset);
  async function preview() {
    const request = {
      postId: BigInt(post.id), workspaceRevision: BigInt(workspace.revision()),
      identityId: account.identityId, lane: "launch",
      scheduledAt: slot.scheduledAt,
      expiresAt: new Date(slot.instant + minutes * 60000).toISOString(),
    };
    const result = await publisher.prepareWorkspaceRelease(request);
    setReview({request, result});
  }
  async function admit() {
    const { request, result } = review;
    if (request.workspaceRevision !== BigInt(workspace.revision())) {
      setReview(null);
      throw new Error("Your workspace changed. Review this post again.");
    }
    const idempotencyKey = "workspace-" + result.packageDigest;
    try {
      await publisher.admitWorkspaceRelease({...request, idempotencyKey, packageDigest: result.packageDigest});
    } catch (e) {
      // Recover a lost response with the reviewed key before proposing a change.
      const existing = await publisher.getRelease({idempotencyKey}).catch(() => null);
      if (existing?.packageDigest !== result.packageDigest) throw e;
    }
    await workspace.refresh();
  }
  return <>
    {!review && draftPreview}
    <section className="cm-release" aria-busy={busy}>
    {review ? <>
      <h3>Approve this exact handoff</h3>
      <ReleaseReview receipt={review.result} />
      <p>Reserves this post and time. You’ll publish manually.</p>
      <div className="actions">
        <B cls="primary" disabled={busy} onClick={() => run(admit)}>Approve &amp; schedule</B>
        <B cls="line" disabled={busy} onClick={() => setReview(null)}>Change plan</B>
      </div>
    </> : <>
      <h3>Manual handoff</h3>
      <small>{account.h} · {post.d} · {post.t} · {zone}</small>
      {slots.length > 1 && <label>This time occurs twice
        <select value={offset} onChange={e => choose(e.target.value)}>
          <option value="">Choose UTC offset</option>
          {slots.map(s => <option key={s.offset} value={s.offset}>UTC{s.offset}</option>)}
        </select>
      </label>}
      <label>Handoff window
        <select value={minutes} onChange={e => setMinutes(Number(e.target.value))}>
          {[15, 30, 60, 120].map(n => <option value={n} key={n}>{n} minutes</option>)}
        </select>
      </label>
      <B cls="primary" disabled={busy || !slot} onClick={() => run(preview)}>Review handoff</B>
    </>}
    {error && <p role="alert">{error}</p>}
  </section></>;
}
