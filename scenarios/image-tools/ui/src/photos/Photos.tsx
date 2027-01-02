import { useGo, useReturnPoint, type ReturnPoint } from "../app/navigation";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowLeftRight,
  Check,
  Clock3,
  Ellipsis,
  GalleryHorizontalEnd,
  Grid2X2,
  Heart,
  ListFilter,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { useLocation, useParams, useSearchParams } from "react-router-dom";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { IconButton, Problem, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useTranslation } from "../i18n";
import { useWords } from "../app/words";
import {
  eachPhoto,
  favorite,
  canCombine,
  readLibrary,
  setPrivate,
  useChange,
  useLibraryData,
  usePhotos,
} from "./data";
import { Timeline } from "./Timeline";
import { AddTo, PersonSheet } from "./Collections";
import type { Scale } from "./layout";
import { PhotoFilters } from "./PhotoFilters";
import { galleryQuery, searchCriteria, orders } from "./search";
import "./photos.css";
import "./search.css";

const scales: Scale[] = ["days", "months", "years"];
type Overlay = "filters" | "add" | "options" | "person" | "empty" | "remove";

export function Photos() {
  const { libraryId: id, guest, phone, bringIn } = useWorkspace();
  const { albumId, personId, savedId } = useParams();
  const loc = useLocation();
  const point = useReturnPoint();
  const [query, setQuery] = useSearchParams();
  const nav = useGo();
  const w = useWords();
  const { t } = useTranslation();
  const scroller = useRef<HTMLDivElement>(null);
  const change = useChange();
  const trash = loc.pathname === "/trash",
    privateView = loc.pathname === "/private",
    videos = loc.pathname === "/videos";
  const group = !!(albumId || personId || savedId || privateView || trash || videos);
  const albums = useLibraryData("albums", library.listAlbums, !!albumId);
  const saved = useLibraryData("saved", library.listSavedSearches, !!savedId && !guest);
  const people = useLibraryData("subjects", library.listSubjects, !!personId && !guest);
  const album = albums.data?.albums.find((a) => a.id === albumId);
  const person = people.data?.subjects.find((p) => p.id === personId);
  const smart = saved.data?.saved_searches.find((a) => a.id === savedId);
  const title =
    person?.label ||
    album?.label ||
    smart?.label ||
    w(trash ? "Trash" : privateView ? "Private" : videos ? "Videos" : "Photos");
  const criteria = smart || searchCriteria(guest || group ? new URLSearchParams() : query);
  const term = criteria.query;
  const filters = galleryQuery(criteria);
  const filtered = !group && Object.keys(filters).some((k) => k !== "q");
  const searching = !!term || filtered;
  const input = useRef<HTMLInputElement>(null);
  const [find, search] = useState(term);
  const [overlay, show] = useState<Overlay>();
  const [choosing, choose] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const picking = choosing || selected.size > 0;
  const [scale, setScale] = useState<Scale>(() => point?.scale || "days");
  const last = useRef<string>();
  if (albumId) filters.album_id = albumId;
  if (personId) filters.subject_id = personId;
  if (videos) filters.media_kind = "video";
  if (trash || privateView) filters.state = trash ? "trash" : "private";
  const waitingForAlbum = !!savedId && !smart;
  const list = usePhotos(filters, !waitingForAlbum);
  const photos = useMemo(
    () => (waitingForAlbum ? [] : (list.data?.pages.flatMap((p) => p.assets) ?? [])),
    [list.data, waitingForAlbum],
  );
  const apply = (values: Record<string, string>) => {
    setQuery(find ? { ...values, q: find } : values);
    show(undefined);
  };
  const photoById = useMemo(
    () => (picking ? new Map(photos.map((photo) => [photo.id, photo])) : undefined),
    [photos, picking],
  );
  const picked = [...selected].flatMap((key) => photoById?.get(key) || []);
  const ids = picked.map((photo) => photo.id);
  function leaveGallery(to: string, focusId: string | undefined, launch?: Record<string, unknown>) {
    const gallery: ReturnPoint = {
      libraryId: id,
      guest,
      from: loc.pathname + loc.search,
      filters,
      scale,
      focusId,
      at: scroller.current?.scrollTop,
    };
    // Browser Back restores the entry we leave. The app's own Back and
    // Done controls can also update the focus after browsing the filmstrip.
    nav(gallery.from, { replace: true, state: { gallery } });
    nav(to, { state: { gallery, ...launch } });
  }
  function clear() {
    setSelected(new Set());
    choose(false);
    last.current = undefined;
  }
  function toggle(key: string, range = false) {
    const prev = last.current;
    last.current = key;
    setSelected((before) => {
      const set = new Set(before);
      if (range && prev) {
        const a = photos.findIndex((p) => p.id === prev),
          b = photos.findIndex((p) => p.id === key);
        if (a < 0 || b < 0) set.add(key);
        else {
          const range = photos.slice(Math.min(a, b), Math.max(a, b) + 1);
          (a > b ? range.reverse() : range).forEach((p) => set.add(p.id));
        }
      } else if (set.has(key)) set.delete(key);
      else set.add(key);
      return set;
    });
  }
  function clearSearch() {
    search("");
    if (!term) return;
    const next = new URLSearchParams(query);
    next.delete("q");
    setQuery(next, { replace: true });
  }
  useLayoutEffect(() => {
    clear();
    search(term);
  }, [loc.pathname, loc.search, term]);
  useEffect(() => {
    if (group || guest || !find || term === find) return;
    const timer = window.setTimeout(() => {
      const next = new URLSearchParams(query);
      next.set("q", find);
      setQuery(next, { replace: true });
    }, 170);
    return () => clearTimeout(timer);
  }, [find, term, group, guest, query, setQuery]);
  useEffect(() => {
    function keys(e: KeyboardEvent) {
      if (document.querySelector("dialog[open]")) return;
      if (e.key === "Escape") {
        if (picking) clear();
        else if (!group && (find || term)) clearSearch();
        else if (filtered) apply({});
        else if (group) nav("/collections");
      }
      if (e.key === "/" && e.target !== input.current && input.current) {
        e.preventDefault();
        input.current.focus();
      }
    }
    window.addEventListener("keydown", keys);
    return () => window.removeEventListener("keydown", keys);
  });
  const finish = () => {
    show(undefined);
    clear();
  };
  async function moveToTrash() {
    if (
      await change(
        () => library.trashAssets(id, ids),
        w("Moved to trash"),
        () => library.restoreAssets(id, ids),
      )
    )
      finish();
  }
  async function restore() {
    const ok = await change(
      () => (privateView ? eachPhoto(ids, (k) => setPrivate(id, k, false)) : library.restoreAssets(id, ids)),
      w("Back in Photos"),
    );
    if (ok) finish();
  }
  const [savingHearts, pendingHearts] = useState(false);
  const allFavourites = picked.length > 0 && picked.every((p) => p.favorite);
  async function hearts() {
    pendingHearts(true);
    const next = !allFavourites;
    if (await change(() => favorite(id, ids, next), w(next ? "Added to favourites" : "Removed from favourites")))
      finish();
    pendingHearts(false);
  }
  const zoom = (
    <div className="sw3" role="group" aria-label={w("Zoom")}>
      {scales.map((s) => (
        <button
          key={s}
          aria-pressed={scale === s}
          onClick={() => {
            setScale(s);
            show(undefined);
          }}
        >
          {w(s === "days" ? "Days" : s === "months" ? "Months" : "Years")}
        </button>
      ))}
    </div>
  );
  const chooseButton = (
    <button
      aria-label={w("Choose photos")}
      title={w("Choose photos")}
      className="plain tz-choose"
      onClick={() => {
        show(undefined);
        choose(true);
      }}
    >
      <Check size={18} />
      <span>{w("Choose")}</span>
    </button>
  );
  const all = ids.length > 0 && !savingHearts;
  const multiple = ids.length > 1;
  const separate = multiple && (privateView || !picked.every(canCombine));
  const composable = multiple && !separate && ids.length <= 32;
  const swap = composable && ids.length === 2 && picked.every((p) => !p.cover);
  function edit(faceSwap = false) {
    const first = ids[0];
    if (!first) return;
    leaveGallery(
      "/studio/" + encodeURIComponent(first) + (faceSwap ? "?tool=face_swap" : ""),
      first,
      faceSwap ? { referenceId: ids[1] } : { assetIds: ids },
    );
  }
  const edits = picking && !trash && all && (
    <div className="photo-edits">
      {swap && (
        <button className="plain" onClick={() => edit(true)} title={t("photos.swapOrder")}>
          <ArrowLeftRight size={18} />
          {w("Swap a face")}
        </button>
      )}
      {composable && (
        <button className="plain" onClick={() => leaveGallery("/make", ids[0], { collageIds: ids })}>
          <Grid2X2 size={18} />
          {w("Collage")}
        </button>
      )}
      {separate ? (
        <span className="soft">{t("photos.editSeparately")}</span>
      ) : (
        <button className="solid" onClick={() => edit()}>
          <Pencil size={17} />
          {w(multiple ? "Edit together" : "Edit")}
        </button>
      )}
    </div>
  );
  const hints = useMemo(() => {
    if (!term || group) return [];
    const words = term.toLowerCase();
    const suggestions = new Set<string>();
    for (const photo of photos) {
      if (photo.cover || photo.private) continue;
      for (const label of photo.things || []) {
        if (!words.includes(label.toLowerCase())) suggestions.add(label);
        if (suggestions.size === (phone ? 3 : 6)) return [...suggestions];
      }
    }
    return [...suggestions];
  }, [photos, term, group, phone]);
  const source =
    albumId && albums.error ? albums : personId && people.error ? people : savedId && saved.error ? saved : list;
  const error = source.error;
  const activeFilterLabels = [
    criteria.review_filters.favorite && w("Favourites"),
    criteria.review_filters.min_rating && String(criteria.review_filters.min_rating) + " ★",
    criteria.structural_filters.year,
    criteria.structural_filters.media_kind &&
      w(criteria.structural_filters.media_kind === "video" ? "Videos" : "Photos"),
    criteria.sort !== "capture_desc" && w(orders.find(([key]) => key === criteria.sort)?.[1] || "Sort by"),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <>
      {picking ? (
        <header className="lbar photo-bar picking">
          <IconButton label={w("Choose none")} onClick={clear}>
            <X size={20} />
          </IconButton>
          <h1 aria-live="polite">
            {savingHearts ? (
              w("Saving…")
            ) : !ids.length ? (
              w("Choose photos")
            ) : (
              <>
                {ids.length} {w("chosen")}
              </>
            )}
          </h1>
          {(privateView || trash) && (
            <button className="line" disabled={!all} onClick={() => void restore()}>
              <RotateCcw size={18} />
              {w("Put back")}
            </button>
          )}
          {!trash && (
            <>
              {!privateView && (
                <>
                  <IconButton
                    label={w("Favourite")}
                    className={allFavourites ? "full" : ""}
                    aria-pressed={allFavourites}
                    disabled={!all}
                    onClick={() => void hearts()}
                  >
                    <Heart size={19} />
                  </IconButton>
                  <IconButton label={w("Add to")} disabled={!all} onClick={() => show("add")}>
                    <GalleryHorizontalEnd size={19} />
                  </IconButton>
                </>
              )}
              <IconButton label={w("Move to trash")} disabled={!all} onClick={() => void moveToTrash()}>
                <Trash2 size={19} />
              </IconButton>
              {!phone && edits}
            </>
          )}
        </header>
      ) : (
        <header className="lbar photo-bar">
          {group && (
            <IconButton label={w("Back")} onClick={() => nav("/collections")}>
              <ArrowLeft size={20} />
            </IconButton>
          )}
          {group || guest ? (
            <h1>{title}</h1>
          ) : (
            <div className="find">
              <Search size={19} />
              <input
                type="search"
                aria-label={w("Search your photos")}
                placeholder={w("Search")}
                value={find}
                ref={input}
                onChange={(e) => (e.target.value ? search(e.target.value) : clearSearch())}
              />
              <IconButton label={w("Filter")} aria-pressed={filtered} onClick={() => show("filters")}>
                <ListFilter size={18} />
              </IconButton>
            </div>
          )}
          <span className="gap" />
          {!group && !phone && zoom}
          {smart && !phone && <span className="soft">{w("Fills itself")}</span>}
          {!guest && (
            <>
              {person && (
                <IconButton label={w("About") + " " + title} onClick={() => show("person")}>
                  <Ellipsis size={21} />
                </IconButton>
              )}
              {(album || smart) && (
                <IconButton label={w("Album options")} onClick={() => show("options")}>
                  <Ellipsis size={20} />
                </IconButton>
              )}
              {chooseButton}
              {trash ? (
                <button className="plain" disabled={!photos.length} onClick={() => show("empty")}>
                  <Trash2 size={18} />
                  {w("Empty")}
                </button>
              ) : (
                !privateView && (
                  <>
                    <button
                      className="plain tz-bring"
                      aria-label={w("Bring photos in")}
                      title={w("Bring photos in")}
                      onClick={bringIn}
                    >
                      <Plus size={20} />
                      <span>{w("Bring in")}</span>
                    </button>
                    {(!phone || group) && (
                      <button className="solid" aria-label={w("New picture")} onClick={() => nav("/make")}>
                        <Sparkles size={18} />
                        <span>{w("New picture")}</span>
                      </button>
                    )}
                  </>
                )
              )}
              {phone && !group && (
                <IconButton label={w("More")} onClick={() => show("options")}>
                  <Ellipsis size={18} />
                </IconButton>
              )}
            </>
          )}
        </header>
      )}
      {searching && !group && !picking && (
        <div className="photo-hints">
          {filtered && (
            <button className="chip" onClick={() => show("filters")}>
              <ListFilter size={16} />
              {activeFilterLabels}
            </button>
          )}
          <b role="status">
            {!photos.length && list.isFetching ? (
              w("Opening…")
            ) : (
              <>
                {photos.length}
                {list.hasNextPage ? "+" : ""} {w("photos")}
              </>
            )}
          </b>
          {hints.map((h) => (
            <button className="chip" key={h} onClick={() => search((find + " " + h).trim())}>
              <Plus size={15} />
              {h}
            </button>
          ))}
          {!!photos.length && !!term && (
            <button
              className="line"
              onClick={() =>
                void (async () => {
                  if (
                    await change(
                      () =>
                        library.createSavedSearch(
                          id,
                          term,
                          term,
                          criteria.sort,
                          "",
                          criteria.review_filters,
                          criteria.structural_filters,
                        ),
                      w("New matching photos will add themselves"),
                    )
                  )
                    nav("/collections");
                })()
              }
            >
              <GalleryHorizontalEnd size={17} />
              {w("Keep as an album")}
            </button>
          )}
        </div>
      )}
      {error && (
        <Problem
          error={error}
          retry={() => void (list.isFetchNextPageError ? list.fetchNextPage() : source.refetch())}
        />
      )}
      {list.isFetchingNextPage && (
        <p role="status" className="tz-more-photos">
          {w("Loading more photos…")}
        </p>
      )}
      {trash && !!photos.length && (
        <p className="trash-note soft">{w("Photos stay here until you empty the trash.")}</p>
      )}
      {(!error || list.isFetchNextPageError) && !!photos.length && (
        <Timeline
          putBack={
            trash ? (key) => void change(() => library.restoreAssets(id, [key]), w("Back in Photos")) : undefined
          }
          key={JSON.stringify(filters)}
          scroller={scroller}
          photos={photos}
          flat={searching || group}
          scale={scale}
          changeScale={setScale}
          selected={selected}
          picking={picking}
          toggle={toggle}
          restore={Number(point?.at) || 0}
          focusId={point?.focusId}
          more={
            !error && list.hasNextPage && !list.isFetchingNextPage ? () => void list.fetchNextPage() : undefined
          }
          open={(photo) => leaveGallery("/photo/" + encodeURIComponent(photo.id), photo.id)}
        />
      )}
      {!error && !photos.length && (
        <section className="tz-empty">
          {list.isFetching || (waitingForAlbum && saved.isFetching) ? (
            <p role="status">{w("Opening…")}</p>
          ) : (
            <>
              <h2>
                {waitingForAlbum
                  ? w("This album is unavailable.")
                  : searching
                    ? w("No photos match") + (term ? " “" + term + "”" : "")
                    : w(trash ? "The trash is empty" : group ? "Nothing here yet" : "Your photos, at home")}
              </h2>
              {searching ? (
                <>
                  <p>{w("Search for a person, a thing, a month, or words on a sign.")}</p>
                  {!group && (
                    <button
                      className="plain"
                      onClick={() => {
                        search("");
                        setQuery({});
                        input.current?.focus();
                      }}
                    >
                      {w("Clear search and filters")}
                    </button>
                  )}
                </>
              ) : (
                !guest &&
                !group && (
                  <button className="solid" onClick={bringIn}>
                    <Plus size={19} />
                    {w("Bring photos in")}
                  </button>
                )
              )}
            </>
          )}
        </section>
      )}
      {phone && edits}
      {overlay === "filters" && !guest && (
        <PhotoFilters query={query} apply={apply} close={() => show(undefined)} />
      )}
      {overlay === "options" && (
        <Sheet title={group ? title : w("Photos")} onClose={() => show(undefined)}>
          <div className="tz-menu">
            {!group && zoom}
            {!group && (
              <button className="line" onClick={() => nav("/make")}>
                <Sparkles size={18} />
                {w("New picture")}
              </button>
            )}
            <button
              className="line"
              onClick={() => {
                show(undefined);
                choose(true);
              }}
            >
              <Check size={19} />
              {w("Choose photos")}
            </button>
            {(smart || album) && (
              <button className="line" onClick={() => show("remove")}>
                <Trash2 size={19} />
                {w("Remove album")}
              </button>
            )}
            <button className="line" onClick={() => nav("/activity")}>
              <Clock3 size={19} />
              {w("Activity")}
            </button>
            <button className="line" onClick={() => nav("/settings")}>
              <SlidersHorizontal size={19} />
              {w("Settings")}
            </button>
          </div>
        </Sheet>
      )}
      {overlay === "empty" && (
        <Sheet title={w("Empty the trash?")} onClose={finish}>
          <p>{w("This permanently deletes the copies in the trash from this library.")}</p>
          <button
            className="line tz-danger"
            onClick={() =>
              void (async () => {
                if (await change(() => readLibrary(id, "/trash", "DELETE"), w("The trash is empty"))) finish();
              })()
            }
          >
            <Trash2 size={18} />
            {w("Delete permanently")}
          </button>
        </Sheet>
      )}
      {overlay === "remove" && (
        <Sheet title={w("Remove album") + "?"} onClose={finish}>
          <p>{w("The photos will stay in your library.")}</p>
          <button
            className="line tz-danger"
            onClick={() =>
              void (async () => {
                if (
                  await change(() =>
                    smart ? library.deleteSavedSearch(id, smart.id) : library.deleteAlbum(id, albumId || ""),
                  )
                )
                  nav("/collections");
              })()
            }
          >
            {w("Remove album")}
          </button>
        </Sheet>
      )}
      {overlay === "add" && (
        <AddTo ids={ids} albumId={albumId} personId={personId} close={() => show(undefined)} added={finish} />
      )}
      {overlay === "person" && person && (
        <PersonSheet
          correct={() => {
            show(undefined);
            choose(true);
          }}
          person={person}
          close={finish}
        />
      )}
    </>
  );
}
