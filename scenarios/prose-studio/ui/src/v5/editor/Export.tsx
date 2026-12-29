import { publication, type PublicationFormat } from "./publication";
import { ReturnToOwner } from "../OwnerReturn";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import type { Workspace } from "./useDraft";
import { type Project, desk } from "../desk";
import { download, fetchPiece, path, piecePath } from "./data";
import { useVolume } from "./volume";

type Receipt = {
  pieceId: string;
  revisionId: string;
  text: string;
  title: string;
  format: string;
  generation: number;
};
export default function Export({
  w,
  project,
}: {
  w: Workspace;
  project: Project;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const [params, setParams] = useSearchParams();
  const whole = params.get("scope") === "project";
  const [status, setStatus] = useState("");
  const [format, setFormat] = useState<PublicationFormat>("txt");
  const [language, setLanguage] = useState("und");
  const labels = strings.studioEditor;
  const options = {
    txt: t(labels.plainTextFile),
    md: t(labels.markdown) + " (.md)",
    pdf: "PDF",
    docx: "Word (.docx)",
    epub: "EPUB",
  };
  const pages = useVolume(p, project, whole);
  const title = whole ? project.title : p.title;
  const clean = whole
    ? pages.items
        .map((item) => item.title + "\n\n" + item.text)
        .join("\n\n⁂\n\n")
    : p.text;
  function deliver(kind: "copy" | PublicationFormat) {
    setStatus("");
    w.run(async (current) => {
      const key = crypto.randomUUID();
      const receipt = whole
        ? await desk<{ pieces: Receipt[]; title: string }>(
            "/projects/" + encodeURIComponent(project.id) + "/handback",
            "POST",
            {
              pieces: pages.items.map(({ id, generation }) => ({
                id,
                generation,
              })),
            },
            project.generation,
            key,
          )
        : {
            title: current.title,
            pieces: [
              await desk<Receipt>(
                piecePath(current.id) + "/handback",
                "POST",
                {},
                current.generation,
                key,
              ),
            ],
          };
      const receipts = receipt.pieces;
      w.commit(await fetchPiece(current.id));
      if (
        receipt.title !== title ||
        receipts.length !== pages.items.length ||
        receipts.some(
          (r, i) =>
            r.text !== pages.items[i]?.text ||
            r.title !== pages.items[i].title ||
            r.pieceId !== pages.items[i].id,
        )
      )
        throw new Error(
          t(strings.studioEditor.theCopyChangedRefreshThePreview),
        );
      if (kind === "copy") {
        await navigator.clipboard.writeText(clean);
        setStatus(t(strings.studioEditor.copied));
      } else {
        setStatus(t(labels.preparingFile));
        try {
          const blob = await publication(
            kind,
            title,
            receipts,
            whole,
            kind === "epub" ? language.trim() : "und",
            t(labels.exportFailed),
          );
          download(title + "." + kind, blob);
        } catch (error) {
          setStatus("");
          throw error;
        }
        setStatus(t(strings.studioEditor.downloadStarted));
      }
    });
  }
  const disabled = w.busy || !!pages.error || pages.loading || !clean;
  return (
    <section className="page">
      <Link to={path(p.id)}>{t(strings.studioEditor.write)}</Link>
      <h1>{t(strings.studioEditor.exportCleanCopy)}</h1>
      <div className="two">
        <section>
          <label>
            {t(strings.studioEditor.scope)}
            <select
              disabled={w.busy}
              value={whole ? "project" : "piece"}
              onChange={(e) => {
                setStatus("");
                setParams({ scope: e.target.value });
              }}
            >
              <option value="piece">{p.title}</option>
              <option value="project">
                {t(strings.studioEditor.entireProject)}
              </option>
            </select>
          </label>
          <p>
            {t(
              strings.studioEditor
                .onlyTheReaderTextIsIncludedPrivateNotesVersionHis,
            )}
          </p>
          <label>
            {t(labels.fileFormat)}
            <select
              disabled={w.busy}
              value={format}
              onChange={(e) => {
                setStatus("");
                setFormat(e.target.value as PublicationFormat);
              }}
            >
              {Object.entries(options).map(([key, label]) => (
                <option key={key} value={key}>
                  {label}
                </option>
              ))}
            </select>
          </label>
          {format === "epub" && (
            <label>
              {t(labels.bookLanguage)}
              <input
                disabled={w.busy}
                value={language}
                maxLength={64}
                onChange={(e) => setLanguage(e.target.value)}
              />
              <small>{t(labels.languageCode)}</small>
            </label>
          )}
          <p className="quiet">
            {format === "txt" || format === "md"
              ? t(labels.sourceFile)
              : format === "epub"
                ? t(labels.digitalEdition)
                : t(labels.printEdition)}
          </p>
          <div className="row">
            <button
              className="primary"
              disabled={disabled}
              onClick={() => deliver(format)}
            >
              {format === "txt"
                ? t(labels.downloadText)
                : t(labels.getFile) + " " + format.toUpperCase()}
            </button>
            <button disabled={disabled} onClick={() => deliver("copy")}>
              {t(strings.studioEditor.copy)}
            </button>
          </div>
          <p role="status">
            {pages.error?.message ??
              (pages.loading
                ? t(strings.studioEditor.openingChapters)
                : status)}
          </p>
          {!whole && <ReturnToOwner w={w} />}
          <Link to={path(p.id, "proof?mode=Return")}>
            {t(strings.studioEditor.finalRead)}
          </Link>
          <Link to={path(p.id, "reader" + (whole ? "?scope=project" : ""))}>
            {t(strings.studioEditor.reader)}
          </Link>
        </section>
        <section>
          <h2>{title}</h2>
          <label>
            {t(strings.studioEditor.cleanCopy)}
            <textarea
              id="output"
              className="quote"
              rows={15}
              readOnly
              value={clean}
            />
          </label>
        </section>
      </div>
    </section>
  );
}
