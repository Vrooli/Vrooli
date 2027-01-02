import { useTranslation } from "../../i18n";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { lazy, Suspense, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import {
  desk,
  deskKeys,
  retryDeskRead,
  type Piece,
  type Project,
} from "../desk";
import { download, fetchPiece, path } from "./data";
import { useDraft, type Workspace } from "./useDraft";
import { Writer } from "./Writer";
import "./editor.css";

const Revisions = lazy(() => import("./Revisions"));
const Proof = lazy(() => import("./Proof"));
const Brief = lazy(() => import("./Brief"));
const Export = lazy(() => import("./Export"));

export function Editor() {
  const { t } = useTranslation();

  const { id = "", view = "write" } = useParams();
  const query = useQuery({
    retry: retryDeskRead,
    queryKey: deskKeys.piece(id),
    queryFn: () => fetchPiece(id),
    refetchOnWindowFocus: false,
    refetchOnMount: "always",
  });
  const pid = query.data?.projectId ?? "";
  const project = useQuery({
    retry: retryDeskRead,
    queryKey: deskKeys.project(pid),
    queryFn: () => desk<Project>("/projects/" + encodeURIComponent(pid)),
    enabled: !!pid,
  });
  if (!query.data || !project.data) {
    const error = query.error ?? project.error;
    return (
      <section className="page">
        {error ? (
          <>
            <p role="alert">{error.message}</p>
            <button
              data-testid={selectors.studio.editorRetry}
              className="outline"
              onClick={() =>
                void (query.error ? query.refetch() : project.refetch())
              }
            >
              {t(strings.studioEditor.retry)}
            </button>
            <Link to="/">{t(strings.studioEditor.library)}</Link>
          </>
        ) : (
          <p role="status">{t(strings.studioEditor.openingManuscript)}</p>
        )}
      </section>
    );
  }
  return (
    <Open key={id} initial={query.data} project={project.data} view={view} />
  );
}

function Open({
  initial,
  project,
  view,
}: {
  initial: Piece;
  project: Project;
  view: string;
}) {
  const { t } = useTranslation();

  const w = useDraft(initial);
  const [selection, select] = useState("");
  return (
    <>
      {w.error && <Problem w={w} />}
      <Suspense
        fallback={<p role="status">{t(strings.studioEditor.opening)}</p>}
      >
        {["revise", "takes", "versions"].includes(view) ? (
          <Revisions
            w={w}
            project={project}
            view={view}
            selection={selection}
            clear={() => select("")}
          />
        ) : ["proof", "inspect"].includes(view) ? (
          <Proof w={w} project={project} />
        ) : view === "export" ? (
          <Export w={w} project={project} />
        ) : ["brief", "plan"].includes(view) ? (
          <Brief w={w} plan={view === "plan"} />
        ) : ["write", "reader"].includes(view) ? (
          <Writer
            w={w}
            project={project}
            reader={view === "reader"}
            selection={selection}
            select={select}
          />
        ) : (
          <section className="page">
            <Link to={path(initial.id)}>
              {t(strings.studioEditor.openThisPiece)}
            </Link>
          </section>
        )}
      </Suspense>
    </>
  );
}

function Problem({ w }: { w: Workspace }) {
  const { t } = useTranslation();

  const { remote, piece } = w;
  return (
    <section id="warning" role="alert">
      {w.dirty && <>{t(strings.studioEditor.unsavedChanges)} </>}
      {w.error}
      {remote ? (
        <>
          <details>
            <summary>
              {t(strings.studioEditor.compareWithTheLatestSave)}
            </summary>
            <div className="two">
              <section>
                <h3>{t(strings.studioEditor.latestSave)}</h3>
                {remote.title}
                <p>{remote.text}</p>
                {remote.brief}
                <p>{remote.source}</p>
              </section>
              <section>
                <h3>{t(strings.studioEditor.thisTab)}</h3>
                {piece.title}
                <p>{piece.text}</p>
                {piece.brief}
                <p>{piece.source}</p>
              </section>
            </div>
          </details>
          <button onClick={() => w.resolve(false)}>
            {t(strings.studioEditor.loadLatest)}
          </button>
          {w.dirty && (
            <button onClick={() => w.resolve(true)}>
              {t(strings.studioEditor.saveMyEditsOverLatest)}
            </button>
          )}
        </>
      ) : (
        <button onClick={w.clear}>
          {w.dirty
            ? t(strings.studioEditor.retry)
            : t(strings.studioEditor.dismiss)}
        </button>
      )}
      <button onClick={() => download(piece.title + ".txt", piece.text)}>
        {t(strings.studioEditor.downloadDraft)}
      </button>
    </section>
  );
}
