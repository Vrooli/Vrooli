import { useGo, useReturnPoint } from "../app/navigation";
import { useEffect, useMemo, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { ChevronLeft, ChevronRight, Heart, Info, Lock, Pencil, RotateCcw, Trash2, Upload, X } from "lucide-react";
import { blobUrl } from "../api/client";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { getCurrentLocale } from "../i18n";
import { IconButton, Problem, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import {
  getPhoto,
  favorite,
  isVideo,
  photoUrl,
  setPrivate,
  taken,
  titleOf,
  useChange,
  useLibraryData,
  usePhotos,
  type Photo,
} from "./data";
import { Details } from "./Details";
import { Thumb } from "./Timeline";
import { canUseViewerKeys } from "./zoom";
import { ZoomPhoto } from "./ZoomPhoto";
import "./viewer.css";

function dateOf(photo: Photo, phone: boolean) {
  const format = new Intl.DateTimeFormat(getCurrentLocale() === "en" ? "en-GB" : getCurrentLocale(), {
    timeZone: "UTC",
    ...(phone ? { day: "numeric", month: "short" } : { dateStyle: "full" }),
  });
  return format.format(new Date(taken(photo)));
}

export function Viewer() {
  const { id = "" } = useParams();
  const nav = useGo();
  const state = useReturnPoint();
  const { libraryId, phone, guest, sendOut } = useWorkspace();
  const w = useWords();
  const change = useChange();
  const [open, info] = useState(false);
  const [shown, reveal] = useState("");
  const [size, measure] = useState<{ id: string; width: number; height: number }>();
  const details = useLibraryData("photo/" + id, (k) => getPhoto(k, id));
  const list = usePhotos(state?.filters || {});
  const items = useMemo(() => list.data?.pages.flatMap((page) => page.assets) || [], [list.data]);
  const index = items.findIndex((p) => p.id === id);
  const active = useRef<HTMLButtonElement>(null);
  const photo = details.data ?? items[index];
  const result = !guest && photo?.result_ref;
  const covered = !!photo?.cover && (guest || shown !== id);
  const reference = result || "library:" + id;
  const url = result ? blobUrl(result) : photoUrl(libraryId, id);
  const inTrash = photo?.lifecycle_state === "trashed";
  const clip = photo && isVideo(photo) && !guest;
  const name = guest || covered ? w("Photo") : photo ? titleOf(photo) : "";
  const direction = document.dir === "rtl" ? -1 : 1;
  const gallery = { libraryId, guest, from: "/", ...state, focusId: id };
  const back = () => nav(gallery.from, { replace: true, state: { gallery } });
  const go = (other?: Photo) => {
    if (!other || other.id === id) return;
    reveal("");
    nav("/photo/" + encodeURIComponent(other.id), { replace: true, state: { gallery } });
  };
  const edit = () =>
    nav("/studio/" + encodeURIComponent(id), { state: { gallery: { ...gallery, viewer: true } } });
  const [savingHeart, pendingHeart] = useState(false);
  const heart = async () => {
    if (savingHeart) return;
    pendingHeart(true);
    await change(() => favorite(libraryId, [id], !photo?.favorite));
    pendingHeart(false);
  };
  async function remove() {
    const ok = await change(
      () => (inTrash ? library.restoreAsset(libraryId, id) : library.trashAsset(libraryId, id)),
      w(inTrash ? "Back in Photos" : "Moved to trash"),
      inTrash ? undefined : () => library.restoreAsset(libraryId, id),
    );
    if (ok) back();
  }
  async function privacy() {
    const ok = await change(
      () => setPrivate(libraryId, id, !photo?.private),
      w(photo?.private ? "Back in Photos" : "Moved to Private"),
    );
    if (ok) back();
  }
  const { hasNextPage, isFetchingNextPage, fetchNextPage, isFetchNextPageError } = list;
  useEffect(() => {
    if (hasNextPage && !isFetchNextPageError && !isFetchingNextPage && index >= 0 && index > items.length - 10)
      void fetchNextPage();
  }, [index, items.length, hasNextPage, isFetchingNextPage, fetchNextPage, isFetchNextPageError]);
  useEffect(() => {
    active.current?.scrollIntoView({ inline: "center", block: "nearest" });
  }, [id, index, open, items.length]);
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (!canUseViewerKeys(e)) return;
      if (e.key === "Escape") {
        if (open) info(false);
        else back();
      }
      if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
        e.preventDefault();
        go(items[index + (e.key === "ArrowRight" ? 1 : -1) * direction]);
      }
      if (guest || !photo || inTrash || covered) return;
      switch (e.key.toLowerCase()) {
        case "e":
          edit();
          break;
        case "i":
          info(!open);
          break;
        case "f":
          void heart();
          break;
        case "delete":
          void remove();
          break;
      }
    }
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });
  const exit = (
    <IconButton label={w("Back")} onClick={back}>
      <ChevronLeft size={21} />
    </IconButton>
  );
  if (details.error || !photo)
    return (
      <main>
        {exit}
        {details.error ? (
          <Problem error={details.error} retry={() => void details.refetch()} />
        ) : (
          <p role="status">{w("Opening…")}</p>
        )}
      </main>
    );
  const send = () =>
    sendOut({
      ref: reference,
      url,
      name,
      width: size?.id === reference ? size.width : photo.width,
      height: size?.id === reference ? size.height : photo.height,
    });
  const panel = <Details photo={photo} key={id} reference={reference} onPrivate={() => void privacy()} />;
  const actions =
    !guest &&
    !covered &&
    (inTrash ? (
      <button className="solid" onClick={() => void remove()}>
        <RotateCcw size={16} />
        {w("Restore")}
      </button>
    ) : (
      <>
        <IconButton
          className={photo.favorite ? "full" : ""}
          label={w("Favourite")}
          aria-pressed={!!photo.favorite}
          aria-busy={savingHeart}
          disabled={savingHeart}
          onClick={() => void heart()}
        >
          <Heart size={18} />
        </IconButton>
        <IconButton
          label={w("Details")}
          className={open ? "on" : ""}
          aria-pressed={open}
          onClick={() => info(!open)}
        >
          <Info size={19} />
        </IconButton>
        {!clip && (
          <IconButton label={w("Send out")} onClick={send}>
            <Upload size={18} />
          </IconButton>
        )}
        <IconButton label={w("Move to trash")} onClick={() => void remove()}>
          <Trash2 size={17} />
        </IconButton>
        <button className="solid" onClick={edit}>
          {!phone && <Pencil size={16} />}
          {w("Edit")}
        </button>
      </>
    ));
  return (
    <main className="tz-view" data-info={open && !phone}>
      <header>
        {exit}
        <div className="tz-view-name">
          <h1>{name}</h1>
          <span>{dateOf(photo, phone)}</span>
        </div>
        <div className="gap" />
        {!guest && photo.private && <Lock size={18} aria-label={w("Private")} />}
        {!phone && actions}
      </header>
      <section className="tz-view-stage" aria-label={name}>
        {covered ? (
          guest ? (
            <p>{w("Unavailable")}</p>
          ) : (
            <button className="solid" onClick={() => reveal(id)}>
              {w("Show this photo")}
            </button>
          )
        ) : clip ? (
          <Clip key={id} src={url} />
        ) : (
          <ZoomPhoto
            key={reference}
            name={name}
            src={url}
            swipe={(delta) => go(items[index + delta * direction])}
            loaded={(width, height) => measure({ id: reference, width, height })}
          />
        )}
        {!phone && (
          <>
            {index > 0 && (
              <IconButton label={w("Previous photo")} onClick={() => go(items[index - 1])} className="tz-prev">
                <ChevronLeft size={21} />
              </IconButton>
            )}
            {index >= 0 && index + 1 < items.length && (
              <IconButton label={w("Next photo")} onClick={() => go(items[index + 1])} className="tz-next">
                <ChevronRight size={21} />
              </IconButton>
            )}
          </>
        )}
      </section>
      <nav className="tz-film" aria-label={w("Photos")}>
        {(index < 0 ? [photo] : items.slice(Math.max(0, index - 9), index + 10)).map((p) => (
          <button
            type="button"
            key={p.id}
            aria-current={p.id === id ? "true" : undefined}
            aria-label={guest || p.cover ? w("Photo") : titleOf(p)}
            ref={p.id === id ? active : undefined}
            onClick={() => go(p)}
          >
            <Thumb photo={p} />
          </button>
        ))}
        {isFetchingNextPage && <span role="status">{w("Loading more photos…")}</span>}
        {list.error && (
          <button
            type="button"
            className="plain tz-film-retry"
            onClick={() => void (isFetchNextPageError ? fetchNextPage() : list.refetch())}
          >
            {w("Try again")}
          </button>
        )}
      </nav>
      {phone && actions && <footer className="tz-view-actions">{actions}</footer>}
      {open &&
        !guest &&
        !covered &&
        (phone ? (
          <Sheet title={w("Details")} onClose={() => info(false)}>
            {panel}
          </Sheet>
        ) : (
          <aside className="tz-about scroll">
            <header>
              <h2>{w("Details")}</h2>
              <IconButton label={w("Close")} onClick={() => info(false)}>
                <X size={20} />
              </IconButton>
            </header>
            {panel}
          </aside>
        ))}
    </main>
  );
}

function Clip({ src }: { src: string }) {
  const [state, set] = useState<"opening" | "ready" | "unavailable">("opening");
  const w = useWords();
  return state === "unavailable" ? (
    <div role="alert" className="tz-view-failed">
      <p>{w("Couldn’t open this file. Check the drive and try again.")}</p>
      <button className="solid" onClick={() => set("opening")}>
        {w("Try again")}
      </button>
    </div>
  ) : (
    <>
      {/* An imported clip carries its own tracks. There is no external caption file. */}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
      <video
        playsInline
        controls
        preload="metadata"
        src={src}
        onWaiting={() => set("opening")}
        onLoadedMetadata={() => set("ready")}
        onCanPlay={() => set("ready")}
        onError={() => set("unavailable")}
      />
      {state === "opening" && (
        <span role="status" className="tz-media-wait">
          {w("Opening…")}
        </span>
      )}
    </>
  );
}
