import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import {
  desk,
  deskKeys,
  type Piece,
  type Project as Collection,
  type PieceSummary,
} from "../desk";
import { DownloadProject } from "./DownloadProject";
import { Jacket } from "./Jacket";
import { design, motifs, palettes, readArtwork, shapes } from "./artwork";
import { managePath, piecePath, statusLabels, useProject } from "./shared";

function Appearance({
  project,
  format,
  apply,
  busy,
}: {
  project: Collection;
  format: string;
  apply: (key: string) => void;
  busy: boolean;
}) {
  const { t } = useTranslation();

  const [cover, setCover] = useState(() => readArtwork(project.artwork));
  const artwork = [cover.shape, cover.motif, cover.dye].join(":");
  const { kind } = design(project.title, format, artwork);
  return (
    <>
      <Link to={managePath(project.id)}>{t(strings.studioShelf.project)}</Link>
      <h1>{t(strings.studioShelf.chooseACover)}</h1>
      <div className="two">
        <section>
          <div className="style-stage">
            <Jacket
              format={format}
              artwork={artwork}
              name={project.title}
              title={project.pieces.find((p) => !p.cut)?.title}
            />
          </div>
        </section>
        <section>
          <div className="tag">{project.title}</div>
          <label>
            {t(strings.studioShelf.object)}
            <select
              value={cover.shape}
              onChange={(e) => setCover({ ...cover, shape: e.target.value })}
            >
              {Object.entries(shapes).map(([v, name]) => (
                <option key={v} value={v}>
                  {name}
                </option>
              ))}
            </select>
          </label>
          {["book", "news", "mag"].includes(kind) && (
            <label>
              {t(strings.studioShelf.illustration)}
              <select
                value={cover.motif}
                onChange={(e) =>
                  setCover({ ...cover, motif: Number(e.target.value) })
                }
              >
                {motifs.map((m, i) => (
                  <option key={m} value={i}>
                    {m}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label>
            {t(strings.studioShelf.palette)}
            <select
              value={cover.dye}
              onChange={(e) =>
                setCover({ ...cover, dye: Number(e.target.value) })
              }
            >
              {palettes.map((m, i) => (
                <option key={m} value={i}>
                  {m}
                </option>
              ))}
            </select>
          </label>
          <p className="quiet">
            {t(
              strings.studioShelf
                .coversUseTitlesAndFormatYourDraftVoiceSamplesAndP,
            )}
          </p>
          <button
            className="primary"
            disabled={busy}
            onClick={() => apply(artwork)}
          >
            {t(strings.studioShelf.useThisCover)}
          </button>
          <Link to={managePath(project.id)}>
            {t(strings.studioShelf.cancel)}
          </Link>
        </section>
      </div>
    </>
  );
}

async function copyPiece(summary: PieceSummary) {
  const { title, text, format, voice, brief, situation, source, generation } =
    await desk<Piece>("/pieces/" + encodeURIComponent(summary.id));
  if (generation !== summary.generation)
    throw new Error("This piece has changed. Refresh before copying.");
  return { title, text, format, voice, brief, situation, source };
}

export function Project() {
  const { t } = useTranslation();

  const { id = "" } = useParams();
  const collection = useProject(id);
  const cache = useQueryClient();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [names, setNames] = useState<Record<string, string>>({});
  const mutation = useMutation({
    mutationFn: (fn: () => Promise<string | undefined>) => fn(),
    onSuccess: async (path) => {
      await cache.invalidateQueries({ queryKey: deskKeys.all });
      if (path) await navigate(path);
    },
  });
  if (!collection.data)
    return (
      <section className="page">
        <Link to="/">{t(strings.studioShelf.library)}</Link>
        {collection.error ? (
          <p role="alert">
            {collection.error.message}{" "}
            <button
              data-testid={selectors.studio.projectRetry}
              onClick={() => void collection.refetch()}
            >
              {t(strings.studioShelf.retry)}
            </button>
          </p>
        ) : (
          <p role="status">{t(strings.studioShelf.openingProject)}</p>
        )}
      </section>
    );
  const project = collection.data;
  const pieces = project.pieces.filter((p) => !p.cut);
  const removed = project.pieces.filter((p) => p.cut);
  const first = pieces[0],
    format = first?.format || project.format;
  const path = "/projects/" + encodeURIComponent(project.id);
  const update = (
    change: Partial<
      Pick<Collection, "archived" | "title" | "artwork" | "pinned">
    > & { order?: string[] },
    to?: string,
  ) =>
    mutation.mutate(async () => {
      await desk(
        path,
        "PATCH",
        change,
        project.generation,
        crypto.randomUUID(),
      );
      return to;
    });
  const edit = (p: PieceSummary, change: { title?: string; cut?: boolean }) =>
    mutation.mutate(async () => {
      await desk(
        "/pieces/" + encodeURIComponent(p.id) + "/working",
        "PUT",
        change,
        p.generation,
        crypto.randomUUID(),
      );
      return undefined;
    });
  const move = (i: number, by: number) => {
    const order = pieces.map((p) => p.id);
    const [moving] = order.splice(i, 1);
    if (moving) {
      order.splice(i + by, 0, moving);
      update({ order: order.concat(removed.map((p) => p.id)) });
    }
  };
  const duplicate = (item?: PieceSummary) =>
    mutation.mutate(async () => {
      if (item) {
        const piece = await copyPiece(item);
        await desk(
          path + "/pieces",
          "POST",
          { ...piece, title: piece.title + " (copy)" },
          project.generation,
          crypto.randomUUID(),
        );
        return undefined;
      }
      const copies = [];
      for (const p of pieces) copies.push(await copyPiece(p));
      const copy = await desk<Collection>(
        "/projects",
        "POST",
        {
          title: project.title + " (copy)",
          format,
          artwork: project.artwork,
          pieces: copies,
        },
        undefined,
        crypto.randomUUID(),
      );
      return managePath(copy.id);
    });
  const rename = (p: Collection | PieceSummary) => {
    const name = names[p.id] ?? p.title;
    const isPiece = "projectId" in p;
    return (
      <>
        <label>
          {isPiece
            ? t(strings.studioShelf.piecetitle)
            : t(strings.studioShelf.projectName)}
          <input
            value={name}
            onChange={(e) => setNames({ ...names, [p.id]: e.target.value })}
          />
        </label>
        <div className="row">
          <button
            className="outline"
            disabled={!name.trim() || name.trim() === p.title}
            onClick={() =>
              isPiece
                ? edit(p, { title: name.trim() })
                : update({ title: name.trim() })
            }
          >
            {t(strings.studioShelf.rename)}
          </button>
          <button onClick={() => duplicate(isPiece ? p : undefined)}>
            {t(strings.studioShelf.duplicate)}
          </button>
          {isPiece && pieces.length > 1 && (
            <button onClick={() => edit(p, { cut: true })}>
              {t(strings.studioShelf.setAside)}
            </button>
          )}
        </div>
      </>
    );
  };
  return (
    <section className="page">
      {mutation.error && (
        <p role="alert">
          {mutation.error.message}{" "}
          <button onClick={() => void collection.refetch()}>
            {t(strings.studioShelf.refreshProject)}
          </button>
        </p>
      )}
      {params.has("cover") ? (
        <Appearance
          project={project}
          format={format}
          busy={mutation.isPending}
          apply={(artwork) => update({ artwork }, managePath(id))}
        />
      ) : (
        <>
          <Link to="/">{t(strings.studioShelf.library)}</Link>
          <h1 data-testid={selectors.studio.project}>{project.title}</h1>
          <div className="outline-space">
            <fieldset className="project-meta" disabled={mutation.isPending}>
              <div className="meta-cover">
                <Jacket
                  name={project.title}
                  title={first?.title}
                  format={format}
                  pinned={project.pinned}
                  artwork={project.artwork}
                  words={first?.words}
                />
              </div>
              <div>
                <div className="tag">
                  {pieces.length} {pieces.length === 1 ? "piece" : "pieces"} ·{" "}
                  {project.words} {t(strings.studioShelf.words)}
                </div>
                <div className="row">
                  <Link className="outline" to="?cover=1">
                    {t(strings.studioShelf.cover)}
                  </Link>
                  <button
                    className="outline"
                    onClick={() => update({ pinned: !project.pinned })}
                  >
                    {project.pinned
                      ? t(strings.studioShelf.unpin)
                      : t(strings.studioShelf.pin)}
                  </button>
                </div>
                {rename(project)}
                <p className="quiet">
                  {t(
                    strings.studioShelf
                      .duplicateCopiesTheActiveDraftsAndBriefsNotesAndVe,
                  )}
                </p>
                <button
                  onClick={() => update({ archived: !project.archived }, "/")}
                >
                  {project.archived
                    ? t(strings.studioShelf.restoretolibrary)
                    : t(strings.studioShelf.archiveproject)}
                </button>
                <p className="quiet">
                  {t(
                    strings.studioShelf
                      .archivedProjectsStayAvailableInTheArchiveTab,
                  )}
                </p>
              </div>
            </fieldset>
            <fieldset className="outliner" disabled={mutation.isPending}>
              <div className="row">
                {first && (
                  <>
                    <Link
                      className="primary"
                      to={piecePath(first.id, "reader") + "?scope=project"}
                    >
                      {t(strings.studioShelf.readAll)}
                    </Link>
                    <Link to={piecePath(first.id, "export") + "?scope=project"}>
                      {t(strings.studioShelf.exportAll)}
                    </Link>
                  </>
                )}
                <Link
                  className="outline push"
                  to={
                    "/new?" +
                    new URLSearchParams({ project: id, format }).toString()
                  }
                >
                  {t(strings.studioShelf.addPiece)}
                </Link>
              </div>
              {pieces.map((p, i) => (
                <div key={p.id} className="outline-piece">
                  <div className="line">
                    <span className="piece-num">
                      {String(i + 1).padStart(2, "0")}
                    </span>
                    <Link className="list" to={piecePath(p.id)}>
                      <div>
                        {p.title}
                        <p className="quiet">
                          {p.format} · {p.words} {t(strings.studioShelf.words2)}{" "}
                          {t(statusLabels[p.status])}
                        </p>
                      </div>
                    </Link>
                    {i > 0 && (
                      <button
                        aria-label={"Move " + p.title + " up"}
                        onClick={() => move(i, -1)}
                      >
                        ↑
                      </button>
                    )}
                    {i < pieces.length - 1 && (
                      <button
                        aria-label={"Move " + p.title + " down"}
                        onClick={() => move(i, 1)}
                      >
                        ↓
                      </button>
                    )}
                  </div>
                  <details>
                    <summary>{t(strings.studioShelf.pieceOptions)}</summary>
                    {rename(p)}
                    <Link to={piecePath(p.id, "versions")}>
                      {t(strings.studioShelf.versions)}
                    </Link>
                    <Link to={piecePath(p.id, "proof")}>
                      {t(strings.studioShelf.check)}
                    </Link>
                  </details>
                </div>
              ))}
              {removed.length > 0 && (
                <>
                  <h2>{t(strings.studioShelf.setAside)}</h2>
                  <p className="quiet">
                    {t(
                      strings.studioShelf
                        .excludedFromWholeProjectExportsRestoreAPieceToPut,
                    )}
                  </p>
                  {removed.map((p) => (
                    <div className="row" key={p.id}>
                      {p.title}
                      <button
                        className="outline push"
                        onClick={() => edit(p, { cut: false })}
                      >
                        {t(strings.studioShelf.restore)}
                      </button>
                    </div>
                  ))}
                </>
              )}
            </fieldset>
            <DownloadProject project={project} />
          </div>
        </>
      )}
    </section>
  );
}
