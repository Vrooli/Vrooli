import { portrait } from "./portrait";
import { selectors } from "../consts/selectors";
import { useGo } from "../app/navigation";
import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { ArrowRight, Brush, Film, GalleryHorizontalEnd, Heart, Lock, Plus, Trash2, Users } from "lucide-react";
import { photoLibraryClient as library, type PhotoSubject, type PhotoSavedSearch } from "../api/photoLibrary";
import { Header, Problem, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import {
  eachPhoto,
  getPhotos,
  photoUrl,
  readLibrary,
  setPrivate,
  titleOf,
  useChange,
  useLibraryData,
  type Photo,
} from "./data";
import { Thumb } from "./Timeline";
import { galleryQuery } from "./search";
import "./collections.css";

type Summary = { active: number; private: number; trash: number; favorites: number; videos: number };
type TidyPage = { groups: { reason: "similar" | "blurry"; assets: Photo[] }[]; next_cursor: string };

function SavedCover(search: PhotoSavedSearch) {
  const { label, id } = search;
  const result = useLibraryData("saved-cover/" + id, (key) =>
    getPhotos(key, { ...galleryQuery(search), limit: "1" }),
  );
  const p = result.data?.assets[0];
  const w = useWords();
  return (
    <Link className="tz-album" to={"/saved/" + id}>
      <span>{p ? <Thumb photo={p} /> : <GalleryHorizontalEnd />}</span>
      <b>{label}</b>
      <small>{w("Fills itself")}</small>
    </Link>
  );
}

function Portrait({ subject }: { subject: PhotoSubject }) {
  const [size, measure] = useState<[number, number]>([0, 0]);
  if (!subject.cover_asset_id) return <Users size={25} />;
  return (
    <img
      alt=""
      src={photoUrl(subject.library_id, subject.cover_asset_id, true)}
      onLoad={(e) => measure([e.currentTarget.naturalWidth, e.currentTarget.naturalHeight])}
      style={portrait(subject.cover_region, size[0], size[1])}
    />
  );
}

export function Collections() {
  const w = useWords();
  const { libraryId: id, guest, bringIn } = useWorkspace();
  const people = useLibraryData("subjects", library.listSubjects, !guest);
  const albums = useLibraryData("albums", library.listAlbums);
  const smart = useLibraryData("saved", library.listSavedSearches, !guest);
  const totals = useLibraryData("summary", (key) => readLibrary<Summary>(key, "/summary"), !guest);
  const { pathname } = useLocation();
  const error = people.error || albums.error || smart.error || totals.error;
  if (pathname === "/tidy") return <Tidy />;
  return (
    <>
      <Header title={w("Collections")} />
      <div className="scroll tz-collections" data-testid={selectors.surface.collections}>
        {(albums.isLoading || smart.isLoading || people.isLoading || totals.isLoading) && (
          <p role="status">{w("Opening…")}</p>
        )}
        {error && (
          <Problem
            error={error}
            retry={() => {
              void albums.refetch();
              if (!guest) {
                void totals.refetch();
                void people.refetch();
                void smart.refetch();
              }
            }}
          />
        )}
        {!guest && (
          <section>
            <h2>{w("People and pets")}</h2>
            <div className="tz-people">
              {people.data?.subjects.map((p) => (
                <Link key={p.id} to={"/person/" + p.id}>
                  <span>
                    <Portrait subject={p} />
                  </span>
                  <b>{p.label}</b>
                </Link>
              ))}
              {people.data && !people.data.subjects.length && (
                <Link to="/settings" className="line">
                  <Users size={21} />
                  {w("Choose whether to look for people and pets")}
                </Link>
              )}
            </div>
          </section>
        )}
        <section>
          <h2>{w("Albums")}</h2>
          <div className="tz-albums">
            {albums.data?.albums.map((a) => (
              <Link className="tz-album" key={a.id} to={"/album/" + a.id}>
                <span>
                  {a.cover_asset_id ? (
                    <img src={photoUrl(id, a.cover_asset_id, true)} alt="" />
                  ) : (
                    <GalleryHorizontalEnd />
                  )}
                </span>
                <b>{a.label}</b>
                <small>{a.asset_count}</small>
              </Link>
            ))}
            {smart.data?.saved_searches.map((s) => (
              <SavedCover key={s.id} {...s} />
            ))}
          </div>
          {albums.data &&
            !albums.data.albums.length &&
            (guest || (smart.data && !smart.data.saved_searches.length)) && (
              <p className="soft">
                {w(
                  guest
                    ? "No albums yet"
                    : "Choose photos to make an album, or keep a search to fill one automatically.",
                )}
              </p>
            )}
        </section>
        {!guest && (
          <section className="tz-bins">
            {(
              [
                ["/?favorite=true", Heart, "Favourites", totals.data?.favorites],
                ["/videos", Film, "Videos", totals.data?.videos],
                ["/tidy", Brush, "Tidy up", w("Similar and blurry photos")],
                ["/private", Lock, "Private", w("Hidden from search and guests")],
                ["/trash", Trash2, "Trash", totals.data ? totals.data.trash || w("Empty") : null],
              ] as const
            ).map(([path, Icon, label, note]) => (
              <Link key={path} to={path}>
                <Icon size={21} />
                <div>
                  <b>{w(label)}</b>
                  <small>{note}</small>
                </div>
                <ArrowRight size={17} />
              </Link>
            ))}
          </section>
        )}
        {!id && !guest && (
          <button className="solid" onClick={bringIn}>
            {w("Bring photos in")}
          </button>
        )}
      </div>
    </>
  );
}

export function AddTo({
  ids,
  close,
  albumId,
  personId,
}: {
  ids: string[];
  close: () => void;
  albumId?: string;
  personId?: string;
}) {
  const { libraryId: id } = useWorkspace();
  const albums = useLibraryData("albums", library.listAlbums);
  const people = useLibraryData("subjects", library.listSubjects);
  const [label, setLabel] = useState("");
  const [kind, setKind] = useState<"album" | "person" | "pet">("album");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const change = useChange();
  const nav = useGo();
  const w = useWords();
  const assign = async (op: () => Promise<unknown>) => {
    setBusy(true);
    if (await change(op, w("Updated"))) close();
    else {
      setFailed(true);
      setBusy(false);
    }
  };
  const addAlbum = (key: string) => library.addAlbumAssets(id, key, ids);
  const addPerson = (key: string) => library.assignAssetsToSubject(id, key, ids);
  return (
    <Sheet title={w("Add to")} onClose={close}>
      <fieldset className="tz-menu" disabled={busy}>
        {failed && <p role="alert">{w("Could not update this selection. Check the name and try again.")}</p>}
        <button className="line" onClick={() => void assign(() => eachPhoto(ids, (k) => setPrivate(id, k, true)))}>
          <Lock size={18} />
          {w("Private")}
        </button>
        {ids.length > 1 && ids.length <= 32 && (
          <button className="line" onClick={() => nav("/make", { state: { collageIds: ids } })}>
            <GalleryHorizontalEnd size={18} />
            {w("Collage")}
          </button>
        )}
        {albumId && (
          <button className="line" onClick={() => void assign(() => library.removeAlbumAssets(id, albumId, ids))}>
            {w("Remove from this album")}
          </button>
        )}
        {personId && ids.length === 1 && (
          <button
            className="line"
            onClick={() =>
              void assign(() => readLibrary(id, "/subjects/" + personId + "/cover", "PUT", { asset_id: ids[0] }))
            }
          >
            {w("Use as portrait")}
          </button>
        )}
        {personId && (
          <button
            className="line"
            onClick={() => void assign(() => library.removeAssetsFromSubject(id, personId, ids))}
          >
            {w("Wrong person or pet")}
          </button>
        )}
        <form
          className="tz-form"
          onSubmit={(e) => {
            e.preventDefault();
            void assign(async () => {
              if (kind === "album") return addAlbum((await library.createAlbum(id, label.trim())).id);
              return addPerson((await library.createSubject(id, kind, label.trim())).id);
            });
          }}
        >
          <div className="sw3">
            {(["album", "person", "pet"] as const).map((k) => (
              <button key={k} type="button" aria-pressed={k === kind} onClick={() => setKind(k)}>
                {w(k === "album" ? "Album" : k === "person" ? "Person" : "Pet")}
              </button>
            ))}
          </div>
          <label className="tz-entry">
            <input
              aria-label={w("Name")}
              placeholder={w(kind === "album" ? "New album" : "Name")}
              value={label}
              onChange={(e) => setLabel(e.target.value)}
            />
            <button className="ico" aria-label={w("Add")} disabled={!label.trim()}>
              <Plus size={20} />
            </button>
          </label>
        </form>
        {kind === "album"
          ? albums.data?.albums
              .filter((a) => a.id !== albumId)
              .map((a) => (
                <button key={a.id} className="line" onClick={() => void assign(() => addAlbum(a.id))}>
                  {a.cover_asset_id && (
                    <img width={36} height={36} alt="" src={photoUrl(id, a.cover_asset_id, true)} />
                  )}
                  {a.label}
                </button>
              ))
          : people.data?.subjects
              .filter((p) => p.kind === kind && p.id !== personId)
              .map((p) => (
                <button key={p.id} className="line" onClick={() => void assign(() => addPerson(p.id))}>
                  {p.label}
                </button>
              ))}
      </fieldset>
    </Sheet>
  );
}

export function PersonSheet({
  person,
  close,
  correct,
}: {
  person: PhotoSubject;
  close: () => void;
  correct: () => void;
}) {
  const { libraryId: id } = useWorkspace();
  const people = useLibraryData("subjects", library.listSubjects);
  const [name, rename] = useState(person.label);
  const [target, join] = useState("");
  const [forget, ask] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const nav = useGo();
  const w = useWords();
  const change = useChange();
  async function apply(op: () => Promise<unknown>, to?: string) {
    setBusy(true);
    if (await change(op, w("Updated"))) {
      close();
      if (to) nav(to, { replace: true });
    } else {
      setBusy(false);
      setError(w("Could not update this selection. Check the name and try again."));
    }
  }
  const others = people.data?.subjects.filter((s) => s.id !== person.id && s.kind === person.kind);
  return (
    <Sheet
      icon={
        <span className="tz-portrait">
          <Portrait subject={person} />
        </span>
      }
      title={person.label}
      onClose={close}
    >
      <form
        className="tz-form"
        onSubmit={(e) => {
          e.preventDefault();
          void apply(() => readLibrary(id, "/subjects/" + person.id, "PUT", { label: name.trim() }));
        }}
      >
        {error && <p role="alert">{error}</p>}
        <label>
          {w("Name")}
          <input value={name} onChange={(e) => rename(e.target.value)} required />
        </label>
        <button className="solid" disabled={busy || !name.trim() || name.trim() === person.label}>
          {w("Rename")}
        </button>
        {!!others?.length && (
          <>
            <label>
              {w("Join with")}
              <select value={target} onChange={(e) => join(e.target.value)}>
                <option value="">{w("Choose a name")}</option>
                {others.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
            <button
              className="plain"
              type="button"
              disabled={busy || !target}
              onClick={() => void apply(() => library.mergeSubjects(id, person.id, target), "/person/" + target)}
            >
              {w("Join")}
            </button>
          </>
        )}
        <button type="button" className="line" disabled={busy} onClick={correct}>
          <Users size={18} />
          {w("Correct a match")}
        </button>
        {forget && <p>{w("This removes the name, matches and face data. The photos stay.")}</p>}
        <button
          type="button"
          className="line tz-danger"
          disabled={busy}
          onClick={() =>
            forget ? void apply(() => library.deleteSubject(id, person.id), "/collections") : ask(true)
          }
        >
          <Trash2 size={18} />
          {w(forget ? "Forget now" : "Forget")}
        </button>
      </form>
    </Sheet>
  );
}

function Tidy() {
  const { libraryId: id } = useWorkspace();
  const w = useWords();
  const [remove, set] = useState<Set<string>>(new Set());
  const change = useChange();
  const groups = useInfiniteQuery({
    queryKey: ["library", id, "tidy"],
    initialPageParam: "",
    queryFn: ({ pageParam }) => readLibrary<TidyPage>(id, "/tidy?limit=25&cursor=" + encodeURIComponent(pageParam)),
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: !!id,
    retry: false,
  });
  const rows = groups.data?.pages.flatMap((p) => p.groups) || [];
  const ids = [...remove];
  return (
    <>
      <Header title={w("Tidy up")} back="/collections">
        {!!ids.length && (
          <button
            className="line"
            onClick={() =>
              void (async () => {
                if (
                  await change(
                    () => library.trashAssets(id, ids),
                    w("Moved to trash"),
                    () => library.restoreAssets(id, ids),
                  )
                )
                  set(new Set());
              })()
            }
          >
            <Trash2 size={17} />
            {w("Trash")} {ids.length}
          </button>
        )}
      </Header>
      <div className="scroll tz-collections">
        {groups.error ? (
          <Problem error={groups.error} retry={() => void groups.refetch()} />
        ) : (
          !rows.length && !groups.isFetching && <h2>{w("Nothing to tidy")}</h2>
        )}
        {rows.map((g, i) => (
          <section key={i}>
            <h2>{w(g.reason === "similar" ? "Similar photos" : "Blurry photos")}</h2>
            <div className="tz-albums">
              {g.assets.map((p) => (
                <button
                  key={p.id}
                  className="tz-album"
                  aria-pressed={remove.has(p.id)}
                  onClick={() => {
                    const next = new Set(remove);
                    if (next.has(p.id)) next.delete(p.id);
                    else next.add(p.id);
                    set(next);
                  }}
                >
                  <span>
                    <Thumb photo={p} />
                  </span>
                  <b>{titleOf(p)}</b>
                  <small>{w(remove.has(p.id) ? "Move to trash" : "Keep")}</small>
                </button>
              ))}
            </div>
          </section>
        ))}
        {groups.isFetching && <p role="status">{w("Opening…")}</p>}
        {groups.hasNextPage && (
          <button className="line" disabled={groups.isFetching} onClick={() => void groups.fetchNextPage()}>
            {w("More photos")}
          </button>
        )}
      </div>
    </>
  );
}
