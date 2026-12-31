import {
  ArrowRight,
  CalendarDays,
  Clapperboard,
  Clock3,
  Heart,
  Import,
  Layers,
  MessageCircle,
  PenLine,
  ThumbsUp,
} from "lucide-react";
import { Thumb, fmt, time } from "./shared";

export function sortNew(x, y) {
  return (y.d + (y.t || "")).localeCompare(x.d + (x.t || "")) || y.id - x.id;
}

export function profileIdentity(a) {
  const net = a.p,
    ig = net === "Instagram",
    yt = net === "YouTube",
    li = net === "LinkedIn",
    site = net === "Website",
    person = a.label || a.h;
  return { net, ig, yt, li, site, person };
}

export function Logo({ ig, who }) {
  return (
    <span className={"identity " + (ig ? "ring" : "")} aria-hidden>
      <span>
        <em>{Array.from(who.replace(/^@/, "")).slice(0, 2).join("")}</em>
      </span>
    </span>
  );
}

export function ProfilePost({ p, a, detail }) {
  const { net, ig, yt, li, site, person } = profileIdentity(a);
  let incoming = p.st === "Scheduled",
    draft = !incoming && p.st !== "Published",
    badge = incoming
      ? fmt(p.d, { month: "short", day: "numeric" })
      : draft
        ? p.st
        : null;
  return (
    <button
      className={"socialItem " + (incoming ? "incoming" : "")}
      onClick={() => detail(p)}
      aria-label={
        p.name +
        " · " +
        (incoming
          ? "Scheduled " + fmt(p.d) + " " + time(p.t)
          : p.external
            ? "Imported from " + net
            : p.st)
      }
    >
      {!ig && !yt && !site && (
        <div className="row author">
          <Logo who={person} />
          <div>
            <b>{person}</b>
            <small>
              {net === "X" ? a.h + " · " : ""}
              {fmt(p.d)}
              {p.t ? " · " + time(p.t) : ""}
            </small>
          </div>
        </div>
      )}
      {!ig && !yt && !site && <p>{p.copy}</p>}
      <div
        className={"visual" + (!p.mediaURL && !p.released ? " textOnly" : "")}
      >
        <Thumb {...p} />
        {(ig || yt || site) && !p.mediaURL && !p.released && (
          <div className="textArt">
            <span>{p.copy}</span>
          </div>
        )}
        {badge && (
          <span className={"badge " + (draft ? "draft" : "")}>
            {incoming ? <Clock3 /> : <PenLine />}
            <span>{badge}</span>
          </span>
        )}
        {!badge && p.external && (
          <span className="native">
            <Import />
            <span>Imported</span>
          </span>
        )}
        {(p.format === "Reel" ||
          p.format === "Carousel" ||
          (!yt && p.art === 2)) && (
          <span className="fmt">
            {p.format === "Carousel" ? <Layers /> : <Clapperboard />}
          </span>
        )}
        {ig && (
          <span className="igOver">
            {incoming ? (
              <>
                <Clock3 />
                {time(p.t)}
              </>
            ) : p.likes != null ? (
              <>
                <Heart />
                {p.likes}
                <MessageCircle />
                {p.comments}
              </>
            ) : (
              p.name
            )}
          </span>
        )}
      </div>
      {(yt || site) && (
        <div className="below">
          <strong>{p.name}</strong>
          <small>
            {fmt(p.d)} · {incoming ? "Scheduled" : p.st}
          </small>
        </div>
      )}
      {!ig && !yt && !site && (
        <div className="foot">
          {p.st === "Published" ? (
            <>
              {li ? <ThumbsUp /> : <Heart />}
              {p.likes ?? "—"}
              <MessageCircle />
              {p.comments ?? "—"}
              <span className="end">View post</span>
              <ArrowRight />
            </>
          ) : (
            <>
              <CalendarDays />
              {p.st} · {time(p.t)}
            </>
          )}
        </div>
      )}
    </button>
  );
}

export function Movie({ p }) {
  return <Thumb {...p} big />;
}
export function PostMedia({ p }) {
  return <Thumb {...p} big />;
}
