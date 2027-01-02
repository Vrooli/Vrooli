import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { desk, type Piece, type Project as Collection } from "../desk";
import { download } from "../editor/data";
import { serializeProjectFile, type ProjectFile } from "./projectFile";

function active(project: Collection) {
  return project.pieces.filter((piece) => !piece.cut);
}

function matches(current: Collection, fresh: Collection) {
  if (
    current.id !== fresh.id ||
    current.generation !== fresh.generation ||
    current.title !== fresh.title ||
    current.format !== fresh.format ||
    current.artwork !== fresh.artwork
  )
    return false;
  const shown = active(current);
  const saved = active(fresh);
  return (
    shown.length === saved.length &&
    shown.every(
      (piece, index) =>
        piece.id === saved.at(index)?.id &&
        piece.generation === saved.at(index)?.generation,
    )
  );
}

function buildFile(project: Collection, pieces: Piece[]): ProjectFile {
  const artwork = project.artwork;
  return {
    schema: "prose-studio/project-v1",
    title: project.title,
    format: project.format,
    ...(artwork ? { artwork } : {}),
    pieces: pieces.map((piece) => {
      const item = {
        title: piece.title,
        format: piece.format,
        text: piece.text,
        ...(piece.brief ? { brief: piece.brief } : {}),
        ...(piece.source ? { source: piece.source } : {}),
      };
      return item;
    }),
  };
}

function changed() {
  throw new Error("changed");
}

async function loadPieces(fresh: Collection) {
  const pieces: Piece[] = [];
  for (const summary of active(fresh)) {
    const piece = await desk<Piece>(
      "/pieces/" + encodeURIComponent(summary.id),
    );
    if (
      piece.id !== summary.id ||
      piece.generation !== summary.generation ||
      piece.projectId !== fresh.id
    )
      changed();
    pieces.push(piece);
  }
  return pieces;
}

export function DownloadProject({ project }: { project: Collection }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  const save = async () => {
    if (busy) return;
    setBusy(true);
    setFailed(false);
    try {
      const fresh = await desk<Collection>(
        "/projects/" + encodeURIComponent(project.id),
      );
      if (!matches(project, fresh)) changed();
      const pieces = await loadPieces(fresh);
      const latest = await desk<Collection>(
        "/projects/" + encodeURIComponent(fresh.id),
      );
      if (!matches(fresh, latest)) changed();
      const output = serializeProjectFile(buildFile(fresh, pieces));
      download(
        (fresh.title.trim() || "project") + ".prose.json",
        output,
        "application/json",
      );
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };

  return (
    <details className="project-file">
      <summary>{t(strings.studioShelf.projectFileDownload)}</summary>
      <p className="quiet">{t(strings.studioShelf.projectFileDetails)}</p>
      {failed && (
        <p role="alert">{t(strings.studioShelf.projectFileExportError)}</p>
      )}
      <button
        type="button"
        className="outline"
        disabled={busy}
        onClick={() => void save()}
      >
        {t(strings.studioShelf.projectFileDownload)}
      </button>
    </details>
  );
}
