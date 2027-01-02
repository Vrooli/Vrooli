import { ReleaseControls } from "./publication/ReleaseControls";
import { Reserve } from "./publication/Reserve";
import { instant } from "./clock";
import {
  B,
  Net,
  fmt,
  ArrowRight,
  time,
  dayAt,
  ChevronRight,
  Hint,
  Link2,
  CircleCheck,
  clock,
  ArrowUpRight,
  FileCheck2,
  PenLine,
} from "./shared";
import { Movie, PostMedia } from "./profile";
import { SRow } from "./preferences";
import { Face } from "./ConversationFace";
export function postReview({
  acc,
  s,
  prefs,
  msgs,
  update,
  done,
  showProfile,
  open,
  edit,
  stack,
  reply,
  get,
}) {
  function problem(p) {
    const a = acc(p);
    if (s.paused) return "Resume handoffs in Planner before approval.";
    if (!a || a.mode !== "Ready")
      return "Finish account setup or resume handoffs in Accounts before scheduling. You can still save a draft.";
    if (p.released && !prefs.apps["Asset Studio"])
      return "Reconnect Asset Studio to verify this media release.";
    if (s.broken && p.link && p.link === s.url)
      return "The destination is unavailable. Fix the campaign link first.";
    const now = clock(prefs.zone);
    if (p.t && !Number.isFinite(instant(p, prefs.zone)))
      return "Choose a valid local time outside the daylight saving gap.";
    if (!p.d || p.d < now.day || (p.d === now.day && p.t <= now.time))
      return "Pick a future time in " + prefs.zone + ".";
    if (!p.t) return "Add a time.";
    if (
      p.fromReply &&
      (/@|https?:|[0-9]{7}/i.test(p.copy) ||
        msgs.some((m) =>
          p.copy.toLowerCase().includes(m.n.split(" ")[0].toLowerCase()),
        ))
    )
      return "Remove personal details or links from this public answer.";
    if (p.disclosure && !p.copy.includes(p.disclosure))
      return "Include the media disclosure in your caption.";
    if (!p.copy.trim() || !p.name.trim()) return "Add a title and caption.";
    if (p.link && !/^https:\/\/[^\s.]+\.[^\s]+$/.test(p.link))
      return "Enter a complete HTTPS link.";
    if (a.p === "X" && p.copy.length + (p.link ? 24 : 0) > 280)
      return "Keep the caption and link within 280 characters.";
    if (a.p === "Instagram" && p.art === 4)
      return "Choose a cover or video for Instagram.";
    if (a.p === "YouTube" && p.art !== 2) return "Select a video for YouTube.";
    if (p.art !== 4 && !p.alt?.trim())
      return "Describe the media for readers who can’t see it.";
  }
  function freshLink(raw) {
    if (!raw) return "";
    const url = new URL(raw);
    for (const key of ["utm_source", "utm_medium", "utm_campaign", "utm_content"]) url.searchParams.delete(key);
    return url.href;
  }
  function Preview({ p }) {
    let ig = acc(p).p === "Instagram";
    return (
      <div className={"preview " + (ig ? "igPreview" : "")}>
        <div className="row">
          <Net p={acc(p).p} />
          <div>
            <strong>{acc(p).h}</strong>
            <small>
              {acc(p).p} · {fmt(p.d)}
              {p.approx ? "" : " at " + time(p.t) + " " + prefs.zone}
            </small>
          </div>
        </div>
        <p>{p.copy}</p>
        {p.link && (
          <div className="url">
            {acc(p).p === "Instagram"
              ? "Bio link · Check before posting — " + p.link
              : p.link}
          </div>
        )}
        {acc(p).p === "YouTube" ? <Movie p={p} /> : <PostMedia p={p} />}
      </div>
    );
  }
  function bodyPost(p) {
    let st = p.st,
      live = st === "Published",
      unknown = st === "Uncertain",
      locked = live || unknown || !!p.releaseId,
      ready = st === "Scheduled",
      why = problem(p),
      missingAsset = p.released && !prefs.apps["Asset Studio"];
    function change(st, label) {
      update(p, { st }, label);
      done(label);
    }
    return (
      <>
        <div className="row">
          <span className={"status " + st}>{st}</span>
          <small>
            Version {p.rev} · {p.name}
          </small>
        </div>
        {unknown && !p.releaseId && (
          <Hint warn>
            Look on {acc(p).p} for the original post. Leave this on hold if you can’t verify it. Do not publish again.
          </Hint>
        )}
        {live && (
          <div className="publishedInfo">
            <div className="row">
              <CircleCheck />
              <div>
                <b>
                  {p.external
                    ? "Imported from " + acc(p).p
                    : "Publication recorded"}
                </b>
                <small>{p.receipt || "Receipt unavailable"}</small>
              </div>
            </div>
            {p.external && (
              <small>
                Original preserved. Reusing this post creates a separate draft.
              </small>
            )}
          </div>
        )}
        {live && p.link && p.link === s.url && s.broken && (
          <Hint warn>
            Readers can’t open this link. Prepare a correction and review it
            before publishing.
          </Hint>
        )}
        {p.releaseId ? <ReleaseControls key={p.releaseId} releaseId={p.releaseId} /> :
          !locked && !why && acc(p).identityId ? null : <Preview p={p} />}
        <div className="row jump">
          <B cls="link" onClick={() => showProfile(p.a)}>
            <Net p={acc(p).p} />
            View account
          </B>
          {live && (
            <B cls="link end" onClick={() => open("public", p.a, p.id)}>
              Public view <ArrowUpRight />
            </B>
          )}
        </div>
        {p.released && !locked && (
          <SRow
            icon={FileCheck2}
            label={p.released}
            detail={
              missingAsset
                ? "Verification paused · Reconnect Asset Studio"
                : "Release verified · Asset Studio"
            }
            next={() => open("integrate", "Asset Studio")}
          />
        )}
        {!locked && ready && <Hint>Older reminder. Review the exact handoff before scheduling.</Hint>}
        {!locked && why && <Hint warn>{why}</Hint>}
        {!locked && !why && <Reserve key={p.id + "-" + p.rev} post={p} account={acc(p)} zone={prefs.zone} draftPreview={<Preview p={p} />} />}
        <div className="actions">
          {unknown && !p.releaseId && (
            <B cls="line" onClick={() => open("handoff", p.id)}>I found the original post</B>
          )}
          {live && (
            <B
              cls="primary"
              onClick={() =>
                edit({
                  ...p,
                  id: Date.now(),
                  external: false,
                  releaseId: undefined,
                  outcomeSource: undefined,
                  approx: false,
                  permalink: "",
                  rev: 1,
                  past: [],
                  t: p.t || "10:00",
                  d: dayAt(4),
                  st: "Draft",
                  receipt: null,
                  name: (s.broken ? "Correction · " : "Follow-up · ") + p.name,
                  copy: s.broken
                    ? "Our link changed. Here’s the updated destination."
                    : p.copy,
                  link: s.broken ? "" : freshLink(p.link),
                })
              }
            >
              {s.broken ? "Draft correction" : "Reuse post"}
              <ArrowRight />
            </B>
          )}
          {!locked && (
            <B cls="line" onClick={() => edit(p)}>
              <PenLine />
              {ready ? "Edit or reschedule" : "Edit draft"}
            </B>
          )}
          {ready && !locked && (
            <B
              cls="link"
              onClick={() =>
                change("Canceled", "Reminder canceled · Post retained")
              }
            >
              Cancel schedule
            </B>
          )}
        </div>
        {live && (
          <>
            <div className="heading">
              <h3>Performance</h3>
              <B cls="link" onClick={() => open("measure", p.id)}>
                Add observation
              </B>
            </div>
            {p.likes != null ? (
              <div className="row stats">
                <b>{p.likes} likes</b>
                <b>{p.comments || 0} comments</b>
                <small>Last import</small>
              </div>
            ) : (
              <small>No synced readings</small>
            )}
            {s.checks
              .filter((x) => x.id === p.id)
              .map((x, i) => (
                <p key={i}>
                  {x.key} · {x.value} · {x.ref}
                </p>
              ))}
            {msgs
              .filter(
                (m) => m.from === p.id && !stack.some((x) => x[0] === "reply"),
              )
              .map((m) => (
                <button className="origin" key={m.id} onClick={() => reply(m)}>
                  <Face {...{ m, acc, get }} />
                  <span className="grow">{m.q}</span>
                  <ChevronRight />
                </button>
              ))}
          </>
        )}
        <details>
          <summary>Sources & revision history</summary>
          <p>
            Version {p.rev} · {p.source || "Written here"}
          </p>
          {p.past?.map((x, i) => (
            <p key={i}>{x}</p>
          ))}
          {!locked && (
            <B cls="link" onClick={() => edit(p)}>
              Edit in a studio <ArrowRight />
            </B>
          )}
        </details>
        {p.link && (
          <B cls="link" onClick={() => open("change")}>
            <Link2 />
            Check campaign link
          </B>
        )}
      </>
    );
  }
  return { bodyPost, problem, Preview };
}
