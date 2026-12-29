import { useDrawer } from "../../hooks/useDrawer";
import { useEscapeKey } from "../../hooks/useEscapeKey";
import { routeState } from "./data";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useRef, useState, useDeferredValue } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";
import { Maximize, Menu, MessageSquareText, Minimize } from "lucide-react";
import type { Project } from "../desk";
import { Jacket } from "../library/Jacket";
import { type Workspace } from "./useDraft";
import { active, path, unique, useRequests, words } from "./data";
import { Outline } from "./Outline";
import { EditingMargin } from "./EditingMargin";
import { useVolume } from "./volume";

export function Writer({
  w,
  project,
  reader,
  selection,
  select,
}: {
  w: Workspace;
  project: Project;
  reader: boolean;
  selection: string;
  select: (s: string) => void;
}) {
  const { t } = useTranslation();

  const { piece: p } = w;
  const [params] = useSearchParams();
  const state = routeState(useLocation().state);
  const navigate = useNavigate();
  const [focus, setFocus] = useState(false);
  const [drawer, setDrawer] = useState(params.has("tab") ? "margin" : "");
  useDrawer(reader ? "" : drawer);
  const tab = params.get("tab") ?? (p.openNotes ? "Notes" : "Checks");
  const [size, setSize] = useState(0);
  const [wide, setWide] = useState(false);
  const [face, setFace] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const editor = useRef<HTMLTextAreaElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const requests = useRequests(p.id);
  const pending = requests.data?.find(
    (item) =>
      active(item) || item.status === "available" || item.status === "saved",
  );
  const deferred = useDeferredValue(p.text);

  const pieces = project.pieces.filter((piece) => !piece.cut);
  const volume = reader && params.get("scope") === "project";
  const pages = useVolume(p, project, volume);
  const index = pieces.findIndex((item) => item.id === p.id);
  const art = (
    <Jacket
      name={project.title}
      format={project.format}
      artwork={project.artwork}
      title={p.title}
      words={p.words}
    />
  );
  useEffect(() => {
    try {
      sessionStorage.setItem("piece.lastRead", p.id);
      const bookmark = Number(localStorage.getItem("piece.position." + p.id));
      if (bookmark > 0 && !params.has("note")) {
        const handle = requestAnimationFrame(() => {
          const page = document.scrollingElement ?? document.documentElement;
          page.scrollTop = bookmark;
        });
        localStorage.removeItem("piece.position." + p.id);
        return () => cancelAnimationFrame(handle);
      }
    } catch {
      /* Storage is optional. */
    }
  }, [p.id, params]);
  const note =
    p.notes.find(
      (n) =>
        n.id === params.get("note") && n.anchored && unique(p.text, n.quote),
    ) ??
    p.notes.find((n) => !n.resolved && n.anchored && unique(p.text, n.quote));
  const highlight = note ? p.text.indexOf(note.quote) : -1;
  useEffect(() => {
    const shell = root.current?.closest(".v5");
    shell?.classList.toggle("reading", focus);
    return () => {
      shell?.classList.remove("reading");
    };
  }, [focus]);
  useEscapeKey(focus || Boolean(drawer), () => {
    if (dialog.current?.open) return;
    setFocus(false);
    setDrawer("");
  });
  useEffect(() => {
    const field = editor.current;
    if (!field) return;
    function capture() {
      if (field)
        select(field.value.slice(field.selectionStart, field.selectionEnd));
    }
    field.addEventListener("select", capture);
    field.addEventListener("selectionchange", capture);
    field.addEventListener("blur", capture);
    return () => {
      field.removeEventListener("select", capture);
      field.removeEventListener("selectionchange", capture);
      field.removeEventListener("blur", capture);
    };
  }, [reader, select]);
  const initialSelection = useRef(selection);
  useEffect(() => {
    const selection = initialSelection.current;
    if (!selection || reader) return;
    const field = editor.current;
    if (field && unique(field.value, selection)) {
      field.focus({ preventScroll: true });
      const start = field.value.indexOf(selection);
      field.setSelectionRange(start, start + selection.length);
    }
  }, [reader]);
  const style = {
    "--edSize": size ? String(size) + "px" : "var(--manuscript-size,20px)",
    "--edMeasure": wide ? "840px" : "700px",
    "--edFace": face ? "Arc,sans-serif" : "Lit,serif",
  };
  return (
    <div
      ref={root}
      className={
        "shell edShell" + (reader ? " edReader" : "") + (focus ? " focus" : "")
      }
      style={{ ...style, minWidth: 0 }}
    >
      {!reader && (
        <Outline
          project={project}
          p={p}
          drawer={drawer}
          setDrawer={setDrawer}
          art={art}
        />
      )}
      <main>
        <nav className="bar edBar">
          {!reader && (
            <button
              className="mobile"
              data-do="contents"
              aria-label={t(strings.studioEditor.projectContents)}
              aria-expanded={drawer === "rail"}
              onClick={() => setDrawer(drawer === "rail" ? "" : "rail")}
            >
              <Menu size={20} />
            </button>
          )}
          <div className="tabs">
            <Link to={path(p.id, "brief")}>
              {t(strings.studioEditor.brief)}
            </Link>
            <Link to={path(p.id)} className={reader ? "" : "active"}>
              {t(strings.studioEditor.write3)}
            </Link>
            <Link to={path(p.id, "reader")} className={reader ? "active" : ""}>
              {t(strings.studioEditor.reader2)}
            </Link>
            <Link className={reader ? "" : "wide"} to={path(p.id, "proof")}>
              {t(strings.studioEditor.proof)}
            </Link>
          </div>
          <span id="wc" className="wide push">
            {words(deferred)} {t(strings.studioEditor.words)}
            {!reader && (
              <>
                {" "}
                ·{" "}
                {w.error && w.dirty
                  ? t(strings.studioEditor.unsavedChangesLabel)
                  : w.dirty
                    ? t(strings.studioEditor.saving)
                    : t(strings.studioEditor.saved)}
              </>
            )}
          </span>
          <Link className="wide" to={path(p.id, "versions")}>
            {t(strings.studioEditor.versions)}
          </Link>
          <button
            className="edTypeButton"
            aria-label={t(strings.studioEditor.readingPreferences)}
            onClick={() => dialog.current?.showModal()}
          >
            {t(strings.studioEditor.aa)}
          </button>
          {reader ? (
            <Link to={path(p.id, "export" + (volume ? "?scope=project" : ""))}>
              {t(strings.studioEditor.export)}
            </Link>
          ) : (
            <button
              className="edOpen"
              aria-expanded={drawer === "margin"}
              onClick={() => setDrawer(drawer === "margin" ? "" : "margin")}
            >
              {t(strings.studioEditor.checks)}
            </button>
          )}
          <button
            aria-label={t(strings.studioEditor.toggleFocusMode)}
            data-do="focus"
            onClick={() => setFocus(!focus)}
          >
            {focus ? <Minimize size={19} /> : <Maximize size={19} />}
          </button>
        </nav>
        <div className="spread edSpread">
          {reader ? (
            <div className="edPages">
              {pieces.length > 1 && (
                <Link
                  className="link"
                  to={path(p.id, volume ? "reader" : "reader?scope=project")}
                >
                  {volume
                    ? t(strings.studioEditor.readThisPiece)
                    : t(strings.studioEditor.readEntireProject)}{" "}
                  →
                </Link>
              )}
              {pages.error && <p role="alert">{pages.error.message}</p>}
              {pages.loading ? (
                <p role="status">{t(strings.studioEditor.openingChapters)}</p>
              ) : (
                pages.items.map((page) => (
                  <article key={page.id} className="chapter">
                    <span className="tag">
                      {page.format} / {project.title}
                    </span>
                    <h1>{page.title}</h1>
                    <div dir="auto" className="prose">
                      {page.text}
                    </div>
                  </article>
                ))
              )}
            </div>
          ) : (
            <>
              <article className="chapter">
                <div className="panorama">{art}</div>
                {state.receipt && (
                  <div id="rvReceipt" role="status">
                    {String(state.receipt)}{" "}
                    {t(strings.studioEditor.editsApplied)}{" "}
                    <Link
                      to={path(
                        p.id,
                        "versions?revision=" + String(state.revision),
                      )}
                    >
                      {t(strings.studioEditor.versions2)}
                    </Link>
                    <button
                      aria-label={t(strings.studioEditor.dismissReceipt)}
                      onClick={() => {
                        void navigate(path(p.id), { replace: true });
                      }}
                    >
                      ×
                    </button>
                  </div>
                )}
                <div className="rvDirect">
                  <Link className="rvLink" to={path(p.id, "revise")}>
                    <MessageSquareText size={17} />
                    {selection
                      ? t(strings.studioEditor.giveFeedbackOnSelection)
                      : t(strings.studioEditor.giveFeedback)}
                  </Link>
                  <Link className="rvHistory" to={path(p.id, "versions")}>
                    {t(strings.studioEditor.versions)}
                  </Link>
                </div>
                <Link className="pfDirect" to={path(p.id, "proof")}>
                  {t(strings.studioEditor.proof2)}
                </Link>
                <span className="tag">
                  {p.format} /{" "}
                  {index >= 0 ? String(index + 1).padStart(2, "0") + " · " : ""}
                  {project.title}
                </span>
                <h1>{p.title}</h1>
                {pending && (
                  <Link
                    className="edResume"
                    to={path(
                      p.id,
                      "revise?request=" + encodeURIComponent(pending.id),
                    )}
                  >
                    <b>
                      {pending.status === "available"
                        ? t(strings.studioEditor.reviewChanges)
                        : active(pending)
                          ? t(strings.studioEditor.preparingSuggestions)
                          : t(strings.studioEditor.resumeFeedback)}
                    </b>
                    <span>→</span>
                  </Link>
                )}
                <div className="manuscript">
                  <div aria-hidden dir="auto" className="prose backing">
                    {note && highlight >= 0 ? (
                      <>
                        {p.text.slice(0, highlight)}
                        <mark>{note.quote}</mark>
                        {p.text.slice(highlight + note.quote.length)}
                      </>
                    ) : (
                      p.text
                    )}
                    {"\n"}
                  </div>
                  <textarea
                    id="body"
                    ref={editor}
                    dir="auto"
                    className="prose"
                    aria-label={t(strings.studioEditor.manuscript)}
                    placeholder={t(strings.studioEditor.startHere)}
                    value={p.text}
                    onChange={(e) => {
                      select("");
                      w.edit({ text: e.target.value });
                    }}
                  />
                </div>
                <hr />
                <div className="row">
                  <Link to={path(p.id, "takes")}>
                    {t(strings.studioEditor.compareTakes)}
                  </Link>
                  <Link to={path(p.id, "export")}>
                    {t(strings.studioEditor.export)}
                  </Link>
                  <span className="push" role="status">
                    {w.error && w.dirty
                      ? t(strings.studioEditor.unsavedChangesLabel)
                      : w.dirty
                        ? t(strings.studioEditor.saving)
                        : t(strings.studioEditor.saved)}
                  </span>
                </div>
              </article>
              <EditingMargin
                project={project}
                w={w}
                drawer={drawer}
                setDrawer={setDrawer}
                selection={selection}
                tab={tab}
              />
            </>
          )}
        </div>
      </main>
      <dialog
        id="edType"
        ref={dialog}
        aria-label={t(strings.studioEditor.readingPreferences)}
      >
        <form method="dialog">
          <div className="edStepper">
            <h3>{t(strings.studioEditor.readingPreferences)}</h3>
            <button aria-label={t(strings.studioEditor.close)}>×</button>
          </div>
          <label>
            {t(strings.studioEditor.textSize)}
            <select
              value={size}
              onChange={(e) => setSize(Number(e.target.value))}
            >
              <option value={0}>{t(strings.studioEditor.default)}</option>
              {[16, 18, 20, 23, 26, 30].map((n) => (
                <option key={n} value={n}>
                  {n}
                  {t(strings.studioEditor.px)}
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            aria-pressed={face}
            onClick={() => setFace(!face)}
          >
            {t(strings.studioEditor.sansSerif)}
          </button>
          <button
            type="button"
            aria-pressed={wide}
            onClick={() => setWide(!wide)}
          >
            {t(strings.studioEditor.widerPage)}
          </button>
          <button className="primary">{t(strings.studioEditor.done)}</button>
        </form>
      </dialog>
    </div>
  );
}
