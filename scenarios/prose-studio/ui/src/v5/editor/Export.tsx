import { publication, type PublicationFormat } from "./publication";
import { ReturnToOwner } from "../OwnerReturn";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import type { Workspace } from "./useDraft";
import { type Project, desk } from "../desk";
import { download, fetchPiece, path, piecePath } from "./data";
import { useVolume } from "./volume";

function readText(blob: Blob): Promise<string> {
  if (typeof blob.text === "function") return blob.text();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () =>
      resolve(typeof reader.result === "string" ? reader.result : "");
    reader.onerror = () => reject(reader.error ?? new Error("Read failed"));
    reader.readAsText(blob);
  });
}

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
  const [preview, setPreview] = useState<{
    key: string;
    text: string;
  } | null>(null);
  const [previewError, setPreviewError] = useState<{
    key: string;
    message: string;
  } | null>(null);
  const labels = strings.studioEditor;
  const options = {
    txt: t(labels.plainTextFile),
    plain: t(labels.cleanTextFile),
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
  const chapters = whole
    ? pages.items.map(({ title, text }) => ({ title, text }))
    : [{ title: p.title, text: p.text }];
  const chaptersKey = JSON.stringify(chapters);
  const sourceKey = JSON.stringify({ whole, title, chaptersKey });
  const dataBlocked = !!pages.error || pages.loading || !clean;
  const previewActive = format === "plain" && !dataBlocked;
  const exportFailed = t(labels.exportFailed);

  useEffect(() => {
    if (!previewActive) {
      setPreview(null);
      setPreviewError(null);
      return;
    }
    const controller = new AbortController();
    let live = true;
    setPreview(null);
    setPreviewError(null);
    setStatus("");
    const requested = JSON.parse(chaptersKey) as {
      title: string;
      text: string;
    }[];
    void publication(
      "plain",
      title,
      requested,
      whole,
      "und",
      exportFailed,
      controller.signal,
    )
      .then(readText)
      .then((text) => {
        if (!live) return;
        setPreview({ key: sourceKey, text });
      })
      .catch((error: unknown) => {
        if (!live || controller.signal.aborted) return;
        setPreviewError({
          key: sourceKey,
          message:
            error instanceof Error ? error.message : exportFailed,
        });
      });
    return () => {
      live = false;
      controller.abort();
    };
  }, [previewActive, chaptersKey, sourceKey, title, whole, exportFailed]);

  const plainText = preview?.key === sourceKey ? preview.text : "";
  const plainError = previewError?.key === sourceKey ? previewError.message : "";
  const previewLoading = previewActive && !plainText && !plainError;
  const disabled =
    w.busy || dataBlocked || (format === "plain" && !plainText);
  const output = format === "plain" ? plainText : clean;

  function deliver(kind: "copy" | PublicationFormat) {
    setStatus("");
    if (format === "plain" && !plainText) return;
    const text = format === "plain" ? plainText : clean;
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
        await navigator.clipboard.writeText(text);
        setStatus(t(strings.studioEditor.copied));
      } else if (kind === "plain") {
        download(title + ".txt", text);
        setStatus(t(strings.studioEditor.downloadStarted));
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
            {format === "plain"
              ? t(labels.cleanTextDescription)
              : format === "txt" || format === "md"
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
              {format === "txt" || format === "plain"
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
                : previewLoading
                  ? t(labels.preparingCleanText)
                  : status)}
          </p>
          {plainError && <p role="alert">{plainError}</p>}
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
              value={output}
            />
          </label>
        </section>
      </div>
    </section>
  );
}
