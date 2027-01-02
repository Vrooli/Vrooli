import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type ChangeEvent } from "react";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { desk, deskKeys, type Project } from "../desk";
import {
  maxProjectFileBytes,
  parseProjectFile,
  type ProjectFile,
  type ProjectFilePiece,
} from "./projectFile";
import { managePath } from "./shared";
import "./projectFile.css";

type LoadedProject = { file: ProjectFile; key: string };

function projectPayload(file: ProjectFile) {
  return {
    title: file.title,
    format: file.format,
    ...(file.artwork === undefined ? {} : { artwork: file.artwork }),
    pieces: file.pieces.map((piece) => ({
      title: piece.title,
      format: piece.format,
      text: piece.text,
      ...(piece.brief === undefined ? {} : { brief: piece.brief }),
      ...(piece.source === undefined ? {} : { source: piece.source }),
    })),
  };
}

function PiecePreview({ piece }: { piece: ProjectFilePiece }) {
  const { t } = useTranslation();
  return (
    <li className="project-file-piece">
      <div className="project-file-piece-head">
        <strong>{piece.title}</strong>
        <span className="quiet">{piece.format}</span>
      </div>
      <details>
        <summary>{t(strings.studioShelf.projectFileText)}</summary>
        <p className="project-file-text">{piece.text}</p>
      </details>
      {piece.brief !== undefined && (
        <details>
          <summary>{t(strings.studioShelf.projectFileBrief)}</summary>
          <p className="project-file-text">{piece.brief}</p>
        </details>
      )}
      {piece.source !== undefined && (
        <details>
          <summary>{t(strings.studioShelf.projectFileSource)}</summary>
          <p className="project-file-text">{piece.source}</p>
        </details>
      )}
    </li>
  );
}

function ProjectPreview({ file }: { file: ProjectFile }) {
  const { t } = useTranslation();
  return (
    <div className="project-file-preview">
      <div className="project-file-summary">
        <strong>{file.title}</strong>
        <span className="quiet">{file.format}</span>
        <span className="quiet">
          {t(strings.studioShelf.projectFilePieceCount, {
            total: file.pieces.length,
          })}
        </span>
      </div>
      <ol className="project-file-pieces">
        {file.pieces.map((piece, index) => (
          <PiecePreview
            key={String(index) + "-" + piece.title}
            piece={piece}
          />
        ))}
      </ol>
    </div>
  );
}

export function ImportProject() {
  const { t } = useTranslation();
  const cache = useQueryClient();
  const sequence = useRef(0);
  const [loaded, setLoaded] = useState<LoadedProject>();
  const [reading, setReading] = useState(false);
  const [readError, setReadError] = useState<string>();
  const [created, setCreated] = useState<Project>();
  const create = useMutation({
    mutationFn: (input: LoadedProject) =>
      desk<Project>(
        "/projects",
        "POST",
        projectPayload(input.file),
        undefined,
        input.key,
      ),
    onSuccess: async (project) => {
      setCreated(project);
      await cache.invalidateQueries({ queryKey: deskKeys.all });
    },
  });

  async function selectFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    const seq = ++sequence.current;
    setLoaded(undefined);
    setReadError(undefined);
    setCreated(undefined);
    setReading(false);
    create.reset();
    if (!file) return;
    if (file.size > maxProjectFileBytes) {
      setReadError(t(strings.studioShelf.projectFileTooLarge));
      return;
    }
    setReading(true);
    try {
      let raw: string;
      try {
        raw = new TextDecoder("utf-8", { fatal: true }).decode(
          await file.arrayBuffer(),
        );
      } catch {
        throw new Error(t(strings.studioShelf.projectFileReadError));
      }
      const parsed = parseProjectFile(raw);
      if (seq !== sequence.current) return;
      setLoaded({ file: parsed, key: crypto.randomUUID() });
    } catch (error) {
      if (seq !== sequence.current) return;
      setReadError(
        error instanceof Error
          ? error.message
          : t(strings.studioShelf.projectFileInvalid),
      );
    } finally {
      if (seq === sequence.current) setReading(false);
    }
  }

  const busy = reading || create.isPending;
  return (
    <fieldset className="project-file-import" disabled={busy}>
      <legend>{t(strings.studioShelf.projectFileImportTitle)}</legend>
      <p className="quiet">
        {t(strings.studioShelf.projectFileImportHint)}
      </p>
      <label className="project-file-choose">
        {t(strings.studioShelf.projectFileChooseFile)}
        <input
          type="file"
          accept=".prose.json,.json,application/json"
          onChange={(event) => void selectFile(event)}
        />
      </label>
      {reading && (
        <p role="status">{t(strings.studioShelf.projectFileReading)}</p>
      )}
      {readError && <p role="alert">{readError}</p>}
      {loaded && <ProjectPreview file={loaded.file} />}
      {loaded && !created && (
        <div className="row">
          <button
            type="button"
            className="primary"
            disabled={create.isPending}
            onClick={() => create.mutate(loaded)}
          >
            {create.isPending
              ? t(strings.studioShelf.projectFileCreating)
              : t(strings.studioShelf.projectFileCreate)}
          </button>
        </div>
      )}
      {create.error && (
        <p role="alert">{t(strings.studioShelf.projectFileCreateError)}</p>
      )}
      {created && (
        <p role="status" className="project-file-created">
          {t(strings.studioShelf.projectFileCreated)}{" "}
          <Link to={managePath(created.id)}>
            {t(strings.studioShelf.projectFileOpen)}
          </Link>
        </p>
      )}
    </fieldset>
  );
}
