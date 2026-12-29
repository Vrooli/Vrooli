import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useQuery } from "@tanstack/react-query";
import {
  Bookmark,
  Ellipsis,
  Grid2x2,
  List,
  PenLine,
  Search,
  Upload,
} from "lucide-react";
import { useEffect } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import {
  desk,
  deskKeys,
  type Piece,
  type Project,
  type Projects,
} from "../desk";
import { Jacket } from "./Jacket";
import { managePath, piecePath, statusLabels, statuses } from "./shared";

import { Lookup } from "./Lookup";
const scopes = {
  all: strings.studioShelf.active,
  pinned: strings.studioShelf.pinned,
  archived: strings.studioShelf.archive,
  unfiled: strings.studioShelf.unfiled,
};
const orders = {
  recent: strings.studioShelf.recent,
  title: strings.studioShelf.title,
  notes: strings.studioShelf.opennotes,
  oldest: strings.studioShelf.oldest,
  words: strings.studioShelf.words,
};
let returnFocus: { key: string; id: string } | undefined;

function lastRead() {
  try {
    return sessionStorage.getItem("piece.lastRead");
  } catch {
    return null;
  }
}
function entryPiece(project: Project, filtered: boolean) {
  const pieces = project.pieces.filter((p) => !p.cut);
  const preferred = filtered ? project.matchedPieceId : lastRead();
  return (
    pieces.find((p) => p.id === preferred) ??
    pieces.find((p) => p.openNotes > 0) ??
    pieces[0]
  );
}
function Card({ project, filtered }: { project: Project; filtered: boolean }) {
  const { t } = useTranslation();

  const pieces = project.pieces.filter((p) => !p.cut);
  const piece = entryPiece(project, filtered);
  const label =
    pieces.length > 1 && pieces.every((p) => p.format.toLowerCase() === "chapter")
      ? String(pieces.length) + " " + t(strings.studioEditor.chapters)
      : piece?.format || project.format;
  const status = statuses[filtered && piece ? piece.status : project.status];
  const format = piece?.format || project.format;
  const manage = managePath(project.id);
  return (
    <div className="shelf-item">
      <Link
        id={"card-" + project.id}
        className="booklet"
        to={piece ? piecePath(piece.id) : manage}
        title={project.title}
      >
        <Jacket
          name={project.title}
          artwork={project.artwork}
          title={piece?.title}
          format={format}
          pinned={project.pinned}
          words={piece?.words}
        />
        <div className="caption">
          <small>
            {label}
            <b
              className="leaf-state"
              data-state={status}
              title={
                project.openNotes
                  ? String(project.openNotes) + " open notes"
                  : undefined
              }
            >
              {t(
                statusLabels[filtered && piece ? piece.status : project.status],
              )}
            </b>
          </small>
          <h2>{project.title}</h2>
          <span>
            {project.pinned && (
              <Bookmark aria-label={t(strings.studioShelf.pinned)} />
            )}
            {piece?.title === project.title ? (
              <>
                {piece.words.toLocaleString()} {t(strings.studioEditor.words)}
              </>
            ) : (
              piece?.title || "Add a piece"
            )}{" "}
            →
          </span>
        </div>
      </Link>
      <Link
        id={"manage-" + project.id}
        className="extra"
        aria-label={"Manage " + project.title}
        to={manage}
      >
        <Ellipsis size={20} />
      </Link>
    </div>
  );
}

export function Library() {
  const { t } = useTranslation();

  const [params, setParams] = useSearchParams();
  const { key } = useLocation();
  const value = (k: string) => params.get(k) || "";
  const scope = value("scope") || "all",
    view = value("view") === "list" ? "list" : "grid",
    q = value("q");
  const filtered = !!(q || value("format") || value("status"));
  const update = (k: string, v: string) => {
    const next = new URLSearchParams(params);
    if (k !== "cursor" && k !== "view") next.delete("cursor");
    if (v) next.set(k, v);
    else next.delete(k);
    setParams(next, { replace: k === "q", preventScrollReset: k !== "cursor" });
  };
  const query = new URLSearchParams({ scope, limit: "24" });
  for (const k of ["q", "order", "format", "status", "cursor"])
    if (value(k)) query.set(k, value(k));
  const lookup = !!value("search");
  const shelf = useQuery({
    queryKey: ["desk", "projects", query.toString()],
    queryFn: () => desk<Projects>("/projects?" + query.toString()),
    enabled: !lookup,
  });
  const active = useQuery({
    queryKey: ["desk", "active-count"],
    queryFn: () => desk<Projects>("/projects?limit=1"),
    enabled: !lookup && (filtered || scope !== "all"),
  });
  const unfiled = useQuery({
    queryKey: ["desk", "unfiled-count"],
    queryFn: () => desk<Projects>("/projects?scope=unfiled&limit=1"),
    enabled: !lookup,
  });
  const data = shelf.data,
    projects = data?.projects ?? [];
  const count = scope === "all" && !filtered ? data?.total : active.data?.total;
  const formats = new Set(
    [...(data?.formats ?? active.data?.formats ?? []), value("format")].filter(
      Boolean,
    ),
  );
  useEffect(() => {
    if (data && returnFocus?.key === key) {
      document.getElementById(returnFocus.id)?.focus({ preventScroll: true });
      returnFocus = undefined;
    }
  }, [key, data]);
  const recent = lastRead();
  const candidates = projects.flatMap((p) =>
    p.pieces.filter((item) => !item.cut),
  );
  const resume =
    scope === "all" &&
    !filtered &&
    !lookup &&
    !value("cursor") &&
    !value("order")
      ? (candidates.find((p) => p.id === recent) ??
        candidates.find((p) => p.openNotes > 0) ??
        candidates[0])
      : undefined;
  const id = resume?.id ?? "";
  const thread = useQuery({
    queryKey: deskKeys.piece(id),
    queryFn: () => desk<Piece>("/pieces/" + encodeURIComponent(id)),
    enabled: !!resume?.openNotes,
  });
  const note = thread.data?.notes.find((n) => !n.resolved);
  if (lookup) return <Lookup />;
  return (
    <main
      className="library"
      onClickCapture={(e) => {
        const link = e.target instanceof Element ? e.target.closest("a") : null;
        if (link?.id) returnFocus = { key, id: link.id };
      }}
    >
      <div className="lib-top">
        <h1 data-testid={selectors.studio.library}>
          {t(strings.studioShelf.yourLibrary)}
        </h1>
        <div className="lib-actions">
          <Link
            to="/new?mode=scratch"
            aria-label={t(strings.studioShelf.quickNote)}
          >
            <PenLine size={20} />
            {t(strings.studioShelf.quickNote)}
          </Link>
          <Link className="outline" to="/new?mode=import">
            <Upload size={20} />
            {t(strings.studioShelf.import)}
          </Link>
        </div>
      </div>
      {resume && (
        <Link
          className="next-thread"
          to={
            piecePath(resume.id) +
            (note ? "?tab=Notes&note=" + encodeURIComponent(note.id) : "")
          }
        >
          <Bookmark size={20} />
          <strong>
            {note
              ? t(strings.studioShelf.opennote)
              : t(strings.studioShelf.resume)}
          </strong>
          <span>{note?.text || resume.title}</span>
          <b>→</b>
        </Link>
      )}
      <div className="lib-tools">
        <div className="scopes">
          {Object.entries(scopes)
            .filter(
              ([name]) =>
                name !== "unfiled" ||
                scope === "unfiled" ||
                unfiled.data?.total,
            )
            .map(([id, label]) => (
              <button
                key={id}
                aria-pressed={scope === id}
                className={scope === id ? "active" : ""}
                onClick={() => update("scope", id)}
              >
                {t(label)}
                {id === "all" && count !== undefined && <span>{count}</span>}
              </button>
            ))}
        </div>
        <div className="tools-right">
          <label className="leaf-find">
            <Search />
            <input
              type="search"
              aria-label={t(strings.studioShelf.filterLibrary)}
              id="query"
              value={q}
              placeholder={t(strings.studioShelf.findInLibrary)}
              onChange={(e) => update("q", e.target.value)}
            />
          </label>
          <select
            id="lib-status"
            data-testid={selectors.studio.status}
            aria-label={t(strings.studioShelf.reviewStatus)}
            value={value("status")}
            onChange={(e) => update("status", e.target.value)}
          >
            <option value="">{t(strings.studioShelf.allStatuses)}</option>
            <option value="review">{t(strings.studioShelf.needsReview)}</option>
            {Object.entries(statusLabels).map(([id, s]) => (
              <option key={id} value={id}>
                {t(s)}
              </option>
            ))}
          </select>
          <select
            id="lib-format"
            aria-label={t(strings.studioShelf.format)}
            value={value("format")}
            onChange={(e) => update("format", e.target.value)}
          >
            <option value="">{t(strings.studioShelf.allFormats)}</option>
            {Array.from(formats).map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
          <select
            id="lib-sort"
            aria-label={t(strings.studioShelf.sortBy)}
            value={value("order") || "recent"}
            onChange={(e) => update("order", e.target.value)}
          >
            {Object.entries(orders).map(([id, s]) => (
              <option key={id} value={id}>
                {t(s)}
              </option>
            ))}
          </select>
          <div className="view-mode">
            {(["grid", "list"] as const).map((m) => (
              <button
                key={m}
                aria-label={
                  m === "grid"
                    ? t(strings.studioShelf.covers)
                    : t(strings.studioShelf.list)
                }
                className={view === m ? "active" : ""}
                aria-pressed={view === m}
                onClick={() => update("view", m)}
              >
                {m === "grid" ? <Grid2x2 size={20} /> : <List size={20} />}
              </button>
            ))}
          </div>
        </div>
      </div>
      {shelf.isError ? (
        <p role="alert">
          {shelf.error.message}{" "}
          <button onClick={() => void shelf.refetch()}>
            {t(strings.studioShelf.retry)}
          </button>
        </p>
      ) : shelf.isPending ? (
        <p role="status">{t(strings.studioShelf.loadingLibrary)}</p>
      ) : data && projects.length ? (
        <>
          <div className={"display-" + view}>
            {projects.map((p) => (
              <Card key={p.id} project={p} filtered={filtered} />
            ))}
          </div>
          <div className="results-status">
            {value("cursor") && (
              <button onClick={() => update("cursor", "")}>
                {t(strings.studioShelf.firstPage)}
              </button>
            )}
            <span role="status">
              {data.total} {data.total === 1 ? "project" : "projects"}
            </span>
            {data.nextCursor && (
              <button
                className="outline"
                onClick={() => update("cursor", data.nextCursor ?? "")}
              >
                {t(strings.studioShelf.nextPage)}
              </button>
            )}
          </div>
        </>
      ) : (
        <div className="empty-lib">
          <h2>
            {filtered
              ? t(strings.studioShelf.nomatchingpieces)
              : scope === "pinned"
                ? t(strings.studioShelf.nopinshereyet)
                : scope === "archived"
                  ? t(strings.studioShelf.nothinginthisarchive)
                  : t(strings.studioShelf.acleanpage)}
          </h2>
          {filtered || scope !== "all" || value("cursor") ? (
            <>
              <p className="quiet">
                {scope === "pinned"
                  ? "Open a project’s ••• menu to pin it here."
                  : "Try another filter or start a piece."}
              </p>
              <Link className="outline" to="/">
                {t(strings.studioShelf.showAllActiveWork)}
              </Link>
            </>
          ) : (
            <div className="intro-tray">
              <Jacket format="Chapter" name="Chapter" artwork="book:1:1" />
              <Jacket
                format="Newsletter"
                name="Newsletter"
                artwork="news:0:1"
              />
              <Jacket format="Email" name="Email" artwork="mail:0:1" />
            </div>
          )}
          <Link to="/new" className="primary">
            {t(strings.studioShelf.startWriting)}
          </Link>
          <Link to="/new?mode=import">
            {t(strings.studioShelf.bringInADraft)}
          </Link>
        </div>
      )}
      <div className="lib-foot row">
        <Link to={"/?search=history&q=" + encodeURIComponent(q)}>
          {t(strings.studioShelf.searchSavedVersions)}
        </Link>
        {value("status") === "review" && (
          <Link to="/classic/review">
            {t(strings.studioShelf.deliverableReviewsAndFlags)}
          </Link>
        )}
      </div>
    </main>
  );
}
