import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { path } from "./data";
import { Link } from "react-router-dom";
import { Bookmark, X } from "lucide-react";
import type { ReactNode } from "react";
import type { Project, Piece } from "../desk";
export function Outline({
  project,
  p,
  drawer,
  setDrawer,
  art,
}: {
  project: Project;
  p: Piece;
  drawer: string;
  setDrawer: (name: string) => void;
  art: ReactNode;
}) {
  const { t } = useTranslation();
  const pieces = project.pieces.filter((item) => !item.cut);
  const book = /^(book|novel)$/i.test(project.format) ||
    pieces.every((item) => item.format.toLowerCase() === "chapter");
  return (
    <aside id="rail" className={"rail" + (drawer === "rail" ? " open" : "")}>
      <button
        className="mobile railClose"
        aria-label={t(strings.studioEditor.closeContents)}
        onClick={() => setDrawer("")}
      >
        <X />
      </button>
      {art}
      <div className="book">
        <small>
          {pieces.length}{" "}
          {pieces.length === 1
            ? p.format
            : book
              ? t(strings.studioEditor.chapters)
              : t(strings.studioEditor.pieces)}
        </small>
        <h2>{project.title}</h2>
        {pieces.length > 1 &&
          pieces.map((item, i) => (
            <Link
              key={item.id}
              className={item.id === p.id ? "active" : ""}
              to={path(item.id)}
              onClick={() => setDrawer("")}
            >
              <small>{String(i + 1).padStart(2, "0")}</small>
              {book ? item.title.replace(new RegExp(`^0*${i + 1}[.]\\s+(?=\\S)`), "") : item.title}
              <span className="push line-status" aria-label={item.status}>
                {item.openNotes
                  ? "●"
                  : item.status === "reviewed"
                    ? "✓"
                    : item.status === "changed"
                      ? "↻"
                      : ""}
              </span>
            </Link>
          ))}
        <div className="leaf-review">
          <span
            className="leaf-state"
            data-state={
              p.openNotes
                ? t(strings.studioEditor.openNotes)
                : t(
                    {
                      reviewed: strings.studioEditor.statusReviewed,
                      unreviewed: strings.studioEditor.statusUnreviewed,
                      pending: strings.studioEditor.statusPending,
                      changed: strings.studioEditor.statusChanged,
                      open: strings.studioEditor.statusOpen,
                    }[p.status],
                  )
            }
          >
            {p.openNotes
              ? t(strings.studioEditor.openNotes)
              : t(
                  {
                    reviewed: strings.studioEditor.statusReviewed,
                    unreviewed: strings.studioEditor.statusUnreviewed,
                    pending: strings.studioEditor.statusPending,
                    changed: strings.studioEditor.statusChanged,
                    open: strings.studioEditor.statusOpen,
                  }[p.status],
                )}
          </span>
          <Link className="leaf-final" to={path(p.id, "proof?mode=Return")}>
            {t(strings.studioEditor.finalRead)}
          </Link>
        </div>
        <hr />
        <Link
          to={
            "/new?project=" +
            encodeURIComponent(project.id) +
            "&format=" +
            encodeURIComponent(p.format)
          }
        >
          {t(strings.studioEditor.addAPiece)}
        </Link>
        <Link to={"/projects/" + encodeURIComponent(project.id)}>
          {pieces.length > 1
            ? t(strings.studioEditor.manageOutline)
            : t(strings.studioEditor.projectSettings)}
        </Link>
        <Link
          to="/"
          onClick={() => {
            try {
              localStorage.setItem(
                "piece.position." + p.id,
                String(window.scrollY),
              );
            } catch {
              /* storage is optional */
            }
          }}
        >
          <Bookmark size={16} />
          {t(strings.studioEditor.bookmarkClose)}
        </Link>
      </div>
    </aside>
  );
}
