import { useState } from "react";
import { useNavigate } from "react-router-dom";
import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { path, url, useAction, type Corpus } from "./api";
import { Notice } from "./common";
import {
  applyRights,
  extractSelection,
  MAX_SELECTION_BYTES,
  rightsError,
  type RightsDeclaration,
  type RowSource,
} from "./importDocuments";
import { importCopy } from "./importCopy";
import type { PreviewIssue } from "./importPreview";
import { chunkRows, duplicateIssues, mapServerIssues } from "./importPreview";
import type { Row } from "./rows";

type ServerPreview = {
  id: string;
  digest: string;
  accepted: number;
  issues: string[];
  total: number;
};
type Preview = ServerPreview & {
  rows: Row[];
  sources: RowSource[];
  issuesView: PreviewIssue[];
};
type Send = <T>(
  route: string,
  body?: object,
  revision?: number,
  method?: string,
) => Promise<T>;

function fileTooLarge(files: File[]) {
  return files.reduce((sum, file) => sum + file.size, 0) > MAX_SELECTION_BYTES;
}

function IssueView({ issue }: { issue: PreviewIssue }) {
  const copy = importCopy();
  const peer = issue.peer;
  return (
    <article className="tr-issue">
      <p>
        <strong>{issue.message}</strong>
      </p>
      {issue.row !== undefined && (
        <p className="quiet">
          {copy.rowLabel} {String(issue.row)}
          {issue.file ? " · " + copy.sourceLabel + " " + issue.file : ""}
          {issue.line ? ":" + String(issue.line) : ""}
        </p>
      )}
      {issue.excerpt && (
        <div>
          <small>{copy.excerptLabel}</small>
          <p>{issue.excerpt}</p>
        </div>
      )}
      {peer && (
        <div>
          <small>
            {copy.rowLabel} {String(peer.row)}
            {peer.file ? " · " + copy.sourceLabel + " " + peer.file : ""}
          </small>
          <p>{peer.excerpt}</p>
        </div>
      )}
    </article>
  );
}

function RightsFieldset({
  declaration,
  update,
  disabled,
  copy,
}: {
  declaration: RightsDeclaration;
  update: (next: Partial<RightsDeclaration>) => void;
  disabled: boolean;
  copy: ReturnType<typeof importCopy>;
}) {
  const needsEvidence = declaration.rights === "permission";
  const needsAuthor =
    declaration.rights === "own" || declaration.rights === "permission";
  return (
    <fieldset disabled={disabled}>
      <legend>{copy.rightsLegend}</legend>
      <p className="quiet">{copy.rightsHint}</p>
      <label>
        {copy.rightsLabel}{" "}
        <select
          required
          value={declaration.rights}
          onChange={(e) =>
            update({ rights: e.target.value as RightsDeclaration["rights"] })
          }
        >
          <option value="">{copy.chooseRights}</option>
          <option value="own">{copy.rightsOwn}</option>
          <option value="permission">{copy.rightsPermission}</option>
          <option value="unknown">{copy.rightsUnknown}</option>
        </select>
      </label>
      {needsAuthor && (
        <label>
          {copy.authorLabel}{" "}
          <input
            required
            value={declaration.authorId}
            onChange={(e) => update({ authorId: e.target.value })}
          />
        </label>
      )}
      {needsEvidence && (
        <label>
          {copy.evidenceLabel}{" "}
          <input
            required
            value={declaration.evidence}
            onChange={(e) => update({ evidence: e.target.value })}
          />
        </label>
      )}
      {declaration.rights === "unknown" && (
        <p className="quiet">{copy.unknownRightsHint}</p>
      )}
    </fieldset>
  );
}

function IssueList({
  issues,
  copy,
}: {
  issues: PreviewIssue[];
  copy: ReturnType<typeof importCopy>;
}) {
  return (
    <div className="tr-issue tr-scroll">
      <h4>{copy.issuesTitle}</h4>
      {issues.map((issue) => (
        <IssueView
          key={[
            issue.kind,
            String(issue.row ?? ""),
            issue.message,
            issue.file ?? "",
            issue.excerpt ?? "",
          ].join("-")}
          issue={issue}
        />
      ))}
    </div>
  );
}

function PreviewPanel({
  review,
  busy,
  onCommit,
  copy,
  t,
}: {
  review: Preview;
  busy: boolean;
  onCommit: () => void;
  copy: ReturnType<typeof importCopy>;
  t: TFunction;
}) {
  const showIssues = review.issuesView.length > 0;
  return (
    <>
      <p>
        {review.accepted} {t(strings.studioTraining.of)} {review.total}{" "}
        {t(strings.studioTraining.samplesNewOrChanged)}{" "}
      </p>
      {showIssues && <IssueList issues={review.issuesView} copy={copy} />}
      <button
        className="primary"
        disabled={!review.accepted || busy}
        onClick={onCommit}
      >
        {review.issues.length
          ? t(strings.studioTraining.skipRows)
          : t(strings.studioTraining.importCount)}
        {review.accepted} {t(strings.studioTraining.samples)}{" "}
      </button>
    </>
  );
}

async function stagePreview(
  send: Send,
  files: File[],
  declaration: RightsDeclaration,
  base: string,
  revision: number,
  setProgress: (value: string) => void,
  setReview: (value: Preview) => void,
  copy: ReturnType<typeof importCopy>,
  t: TFunction,
) {
  if (fileTooLarge(files)) {
    throw new Error(t(strings.studioTraining.splitImport));
  }
  const { id } = await send<{ id: string }>(base, {}, revision);
  const extracted = await extractSelection(
    files,
    ({ file, index, total }) => {
      setProgress(
        copy.readingFile +
          " " +
          String(index + 1) +
          "/" +
          String(total) +
          ": " +
          file,
      );
    },
    copy,
  );
  // Reject an oversized single row before asking for a rights declaration.
  chunkRows(extracted.rows);
  const problem = rightsError(declaration, copy);
  if (problem) throw new Error(problem);
  const rows = applyRights(extracted.rows, declaration);
  const chunks = chunkRows(rows);
  for (const [index, chunk] of chunks.entries()) {
    setProgress(
      t(strings.studioTraining.sendingBatch) + String(index + 1) + "…",
    );
    await send(
      base + "/" + id + "/chunks/" + String(index),
      { rows: chunk },
      revision,
      "PUT",
    );
  }
  const result = await send<ServerPreview>(
    base + "/" + id + "/preview",
    {},
    revision,
  );
  const local = duplicateIssues(rows, extracted.sources, copy);
  setReview({
    ...result,
    rows,
    sources: extracted.sources,
    issuesView: [
      ...mapServerIssues(result.issues, rows, extracted.sources, copy),
      ...local,
    ],
  });
}

export function ImportFiles({ c }: { c: Corpus }) {
  const { t } = useTranslation();
  const copy = importCopy();
  const [files, setFiles] = useState<File[]>([]);
  const [review, setReview] = useState<Preview>();
  const [progress, setProgress] = useState("");
  const [declaration, setDeclaration] = useState<RightsDeclaration>({
    rights: "",
    authorId: "",
    evidence: "",
  });
  const action = useAction();
  const navigate = useNavigate();
  const base = path(c) + "/imports";

  function updateDeclaration(next: Partial<RightsDeclaration>) {
    action.reset();
    setDeclaration((current) => ({ ...current, ...next }));
    setReview(undefined);
  }

  function preview() {
    action.run(async (send) => {
      await stagePreview(
        send,
        files,
        declaration,
        base,
        c.revision,
        setProgress,
        setReview,
        copy,
        t,
      );
      setProgress("");
    });
  }

  function commit() {
    if (!review) return;
    action.run(async (send) => {
      await send(
        base + "/" + review.id + "/commit",
        {
          digest: review.digest,
          skipInvalid: !!review.issues.length,
        },
        c.revision,
      );
      await navigate(url(c));
    });
  }

  return (
    <section>
      <h3>{t(strings.studioTraining.importLocalFiles)}</h3>
      <p className="quiet">{copy.description}</p>
      <label>
        {t(strings.studioTraining.chooseFiles)}{" "}
        <input
          type="file"
          accept=".txt,.md,.markdown,.jsonl,.doc,.docx,.pdf,.epub"
          multiple
          disabled={action.busy}
          onChange={(e) => {
            action.reset();
            setFiles(Array.from(e.target.files ?? []));
            setReview(undefined);
          }}
        />
      </label>
      <RightsFieldset
        declaration={declaration}
        update={updateDeclaration}
        disabled={action.busy}
        copy={copy}
      />
      {review ? (
        <PreviewPanel
          review={review}
          busy={action.busy}
          onCommit={commit}
          copy={copy}
          t={t}
        />
      ) : (
        <button
          className="outline"
          disabled={!files.length || action.busy}
          onClick={preview}
        >
          {t(strings.studioTraining.previewImport)}{" "}
        </button>
      )}
      {action.busy && (
        <p role="status">{progress || t(strings.studioTraining.processing)}</p>
      )}
      <Notice error={action.error} />
    </section>
  );
}
