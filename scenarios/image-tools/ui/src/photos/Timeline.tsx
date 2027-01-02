import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { Heart, RotateCcw, EyeOff, ImageOff, Play, SlidersHorizontal } from "lucide-react";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { blobUrl } from "../api/client";
import { getCurrentLocale } from "../i18n";
import { layout, returnScroll, tileWidth, visible, type Scale, type Strip } from "./layout";
import { isVideo, photoUrl, titleOf, type Photo } from "./data";

export function Thumb({ photo }: { photo: Photo }) {
  const { guest } = useWorkspace();
  const [retries, set] = useState(0);
  const [decoded, loaded] = useState("");
  const [waiting, retry] = useState(false);
  const src = photo.result_ref && !guest ? blobUrl(photo.result_ref) : photoUrl(photo.library_id, photo.id, true);
  useEffect(() => {
    if (!waiting) return;
    const id = window.setTimeout(
      () => {
        retry(false);
        set((n) => n + 1);
      },
      Math.min(4000, 500 * 2 ** retries),
    );
    return () => clearTimeout(id);
  }, [waiting, retries]);
  if (photo.cover) return <EyeOff size={22} />;
  if (retries > 4) return <ImageOff size={22} />;
  return (
    <>
      {photo.preview && !photo.private && decoded !== src && (
        <img className="photo-mini" src={photo.preview} alt="" draggable={false} />
      )}
      <img
        className="photo-full"
        key={retries}
        onLoad={() => {
          if (photo.preview) loaded(src);
        }}
        alt=""
        draggable={false}
        loading="lazy"
        decoding="async"
        src={retries === 4 ? photoUrl(photo.library_id, photo.id) : src}
        onError={() => retry(true)}
      />
    </>
  );
}

interface Props {
  photos: Photo[];
  flat: boolean;
  scale: Scale;
  changeScale: (scale: Scale) => void;
  selected: Set<string>;
  picking: boolean;
  toggle: (id: string, range?: boolean) => void;
  open: (photo: Photo) => void;
  scroller: RefObject<HTMLDivElement>;
  more?: () => void;
  restore: number;
  focusId?: string;
  putBack?: (key: string) => void;
}

function stamp(key: string, phone: boolean) {
  const date = new Date(key.slice(0, 10) + "T12:00:00Z");
  if (Number.isNaN(+date)) return key;
  const day = date.toLocaleDateString(getCurrentLocale(), { timeZone: "UTC", weekday: phone ? "short" : "long" });
  return day + " " + String(date.getUTCDate());
}

export function Timeline({
  photos,
  flat,
  scale,
  changeScale,
  selected,
  picking,
  toggle,
  open,
  scroller,
  more,
  restore,
  focusId,
  putBack,
}: Props) {
  const { phone, guest } = useWorkspace();
  const w = useWords();
  const order = useMemo(() => new Map([...selected].map((id, i) => [id, i + 1])), [selected]);
  const grid = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [at, move] = useState(restore);
  const [height, setHeight] = useState(window.innerHeight);
  const [font, setFont] = useState(1);
  const hold = useRef<number>();
  const held = useRef(false);
  const drag = useRef(new Set<string>());
  const [playing, setPlaying] = useState("");
  const trash = !!putBack;
  const result = useMemo(
    () => layout(photos, Math.max(1, width), scale, phone, flat, font, trash),
    [photos, width, scale, phone, flat, font, trash],
  );
  useLayoutEffect(() => {
    const node = grid.current;
    if (!node) return;
    const measure = () => {
      setWidth(node.clientWidth);
      setHeight(scroller.current?.clientHeight || window.innerHeight);
      setFont(parseFloat(getComputedStyle(document.documentElement).fontSize) / 16 || 1);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    if (scroller.current) observer.observe(scroller.current);
    return () => observer.disconnect();
  }, [scroller]);
  const previous = useRef<{ width: number; scale: Scale; font: number; rows: Strip[] }>();
  const focusPending = useRef(!!focusId);
  useLayoutEffect(() => {
    const node = scroller.current;
    if (!width || !node || !result.rows.length) return;
    const last = previous.current;
    previous.current = { width, scale, font, rows: result.rows };
    if (!last || last.width !== width || last.scale !== scale || last.font !== font) {
      const anchor = last?.rows.find((row) => row.top + row.size > at)?.groups[0]?.photos[0]?.id;
      node.scrollTop = returnScroll(result.rows, last ? anchor : focusId, last ? at : restore, height);
      move(node.scrollTop);
    }
    if (focusPending.current) {
      const target = grid.current?.querySelector<HTMLButtonElement>("[data-return]");
      if (target) {
        focusPending.current = false;
        target.focus({ preventScroll: true });
      }
    }
  }, [width, scale, font, result.rows, at, height, restore, focusId, scroller]);
  useEffect(() => {
    if (more && width && result.height < at + height * 4.5) more();
  }, [more, at, height, width, result.height]);
  useEffect(() => {
    const node = scroller.current;
    let last = 0;
    const wheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      if (Date.now() - last < 320) return;
      last = Date.now();
      const scales: Scale[] = ["days", "months", "years"];
      const label = scales[scales.indexOf(scale) + Math.sign(e.deltaY)];
      if (label) changeScale(label);
    };
    node?.addEventListener("wheel", wheel, { passive: false });
    return () => node?.removeEventListener("wheel", wheel);
  }, [scale, changeScale, scroller]);
  useEffect(() => {
    const end = () => {
      window.clearTimeout(hold.current);
      drag.current.clear();
    };
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
    return () => {
      end();
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
    };
  }, []);
  const slide = (id: string) => {
    if (drag.current.has(id)) return;
    drag.current.add(id);
    toggle(id);
  };
  let lastLabel = -Infinity;
  const rail = [...result.stamps].filter(([, y]) => {
    const top = (y / result.height) * (height - 60);
    if (top - lastLabel < 44) return false;
    lastLabel = top;
    return true;
  });
  const rows = visible(result.rows, at, height);
  const month = (key: string, short = false) =>
    key.length === 4
      ? key
      : new Date(key + "-01T12:00:00Z").toLocaleDateString(getCurrentLocale(), {
          timeZone: "UTC",
          month: short ? "short" : "long",
        });
  return (
    <>
      <div className="scroll photo-scroll" ref={scroller} onScroll={(e) => move(e.currentTarget.scrollTop)}>
        <div className="photo-grid" ref={grid} data-picking={picking} style={{ height: result.height }}>
          {width > 0 &&
            rows.map((row) => (
              <section key={row.groups[0]?.photos[0]?.id} className="photo-strip" style={{ top: row.top }}>
                {row.heading && (
                  <h2 className="photo-month" data-first={!row.top}>
                    {month(row.heading)}
                    {row.heading.length > 4 && <small>{row.heading.slice(0, 4)}</small>}
                  </h2>
                )}
                <div className="photo-days" style={{ gap: row.gutter }}>
                  {row.groups.map((group) => (
                    <div key={group.day}>
                      {group.day && <h3>{stamp(group.day, phone)}</h3>}
                      <div className="photo-row" style={{ gap: row.gap, height: row.height }}>
                        {group.photos.map((p) => {
                          const on = selected.has(p.id);
                          const video = isVideo(p);
                          const label = guest || p.cover ? w("Photo") : titleOf(p);
                          return (
                            <div
                              key={p.id}
                              className="photo-cell"
                              style={{ width: tileWidth(p, row.height, trash) }}
                              data-picked={on}
                              onPointerEnter={(e) => {
                                if (video && !p.cover && e.pointerType === "mouse") setPlaying(p.id);
                                if (e.buttons === 1 && drag.current.size) slide(p.id);
                              }}
                              onPointerLeave={() => {
                                if (video) setPlaying("");
                              }}
                            >
                              <button
                                className="photo-open"
                                type="button"
                                aria-label={label}
                                aria-pressed={picking ? on : undefined}
                                data-return={p.id === focusId || undefined}
                                onContextMenu={(e) => {
                                  if (held.current) e.preventDefault();
                                }}
                                onPointerDown={(e) => {
                                  held.current = false;
                                  if (guest || e.button !== 0) return;
                                  if (e.pointerType === "touch") {
                                    window.clearTimeout(hold.current);
                                    hold.current = window.setTimeout(() => {
                                      held.current = true;
                                      toggle(p.id);
                                    }, 460);
                                  } else if (picking && !e.shiftKey) {
                                    held.current = true;
                                    slide(p.id);
                                  }
                                }}
                                onPointerMove={(e) => {
                                  if (e.pointerType === "touch") window.clearTimeout(hold.current);
                                }}
                                onClick={(e) => {
                                  if (held.current && e.detail) {
                                    held.current = false;
                                    return;
                                  }
                                  if (!guest && (picking || e.ctrlKey || e.metaKey || e.shiftKey))
                                    toggle(p.id, e.shiftKey);
                                  else open(p);
                                }}
                              >
                                <Thumb photo={p} />
                                {playing === p.id && !p.cover && (
                                  <video src={photoUrl(p.library_id, p.id)} muted loop playsInline autoPlay />
                                )}
                              </button>
                              {video && <Play size={16} className="photo-video" />}
                              {p.favorite && <Heart size={15} className="photo-heart" />}
                              {p.result_ref && <SlidersHorizontal size={16} className="photo-edited" />}
                              {!guest && (
                                <button
                                  type="button"
                                  className="photo-pick"
                                  onClick={(e) => toggle(p.id, e.shiftKey)}
                                  aria-pressed={on}
                                  aria-label={w("Choose") + " " + label}
                                >
                                  {on && <b>{order.get(p.id)}</b>}
                                </button>
                              )}
                              {putBack && (
                                <div className="photo-restore">
                                  {p.trashed_at && (
                                    <time className="soft" dateTime={p.trashed_at}>
                                      {new Date(p.trashed_at).toLocaleDateString(getCurrentLocale(), {
                                        dateStyle: "medium",
                                      })}
                                    </time>
                                  )}
                                  {!picking && (
                                    <button className="line" onClick={() => putBack(p.id)}>
                                      <RotateCcw size={16} />
                                      {w("Put back")}
                                    </button>
                                  )}
                                </div>
                              )}
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              </section>
            ))}
        </div>
        {more && (
          <button type="button" className="plain" onClick={more}>
            {w("More photos")}
          </button>
        )}
      </div>
      {!phone && result.stamps.size > 2 && result.height > 1.6 * height && (
        <div className="tz-rail">
          {rail.map(([key, y]) => (
            <button
              key={key}
              title={key}
              style={{ top: String((y / result.height) * 100) + "%" }}
              onClick={() => scroller.current?.scrollTo({ top: y })}
            >
              {month(key, true)}
            </button>
          ))}
          <i style={{ top: String((at / result.height) * 100) + "%" }} />
        </div>
      )}
    </>
  );
}
