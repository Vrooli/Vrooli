import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { ReadingWarning, TextReview } from "../inspection";
import { type ReaderDocument, readerText } from "../inspection/client";
import { useEffect, useRef, useState } from "react";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { uploadFile } from "../../api/client";

export type FormatsProps = {
  situation?: string;
  text: string;
  onChange: (text: string) => void;
};
const restBase = resolveApiBase({ appendSuffix: true });

async function responseError(response: Response): Promise<Error> {
  return new Error(
    (await response.text()) || `Request failed (${response.status})`,
  );
}

async function renderedPDF(
  text: string,
  style: string,
  title: string,
  signal: AbortSignal,
): Promise<Blob> {
  const response = await fetch(
    buildApiUrl("/formats/preview", { baseUrl: restBase }),
    {
      method: "POST",
      signal,
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ text, style, title }),
      cache: "no-store",
    },
  );
  if (!response.ok) throw await responseError(response);
  return response.blob();
}

/** Import editable text, export professional files, and preview the actual PDF rendering. */
export function Formats({ text, onChange, situation = "" }: FormatsProps) {
  const { t } = useTranslation();
  const [style, setStyle] = useState(
    situation === "resume" ? "resume" : "general",
  );
  const [title, setTitle] = useState("Document");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [pendingImport, setPendingImport] = useState<{
    name: string;
    text: string;
    word?: boolean;
  }>();
  const [preview, setPreview] = useState<{
    key: string;
    url: string;
    blob: Blob;
  }>();
  const [review, setReview] = useState<
    {
      key: string;
      file: File;
    } & ReaderDocument
  >();
  const documentKey = JSON.stringify([text, style, title]);
  const render = useRef<{ key: string; get: () => Promise<Blob> }>();
  const pdfURL = preview?.key === documentKey ? preview.url : "";

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    setPreview(undefined);
    setReview(undefined);
    if (!text.trim()) return;
    // Share a single render whether export or the preview timer starts it first.
    let pending: Promise<Blob> | undefined;
    function get() {
      pending ??= renderedPDF(text, style, title, controller.signal)
        .then((blob) => {
          if (active)
            setPreview({
              key: documentKey,
              url: URL.createObjectURL(blob),
              blob,
            });
          return blob;
        })
        .catch((reason: unknown) => {
          pending = undefined;
          throw reason;
        });
      return pending;
    }
    render.current = { key: documentKey, get };
    const timer = window.setTimeout(() => {
      if (pending) return;
      void get().catch((reason: unknown) => {
        if (active)
          setError(
            reason instanceof Error ? reason.message : "Preview unavailable",
          );
      });
    }, 450);
    return () => {
      active = false;
      render.current = undefined;
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [text, style, title, documentKey]);

  useEffect(
    () => () => {
      if (pdfURL) URL.revokeObjectURL(pdfURL);
    },
    [pdfURL],
  );

  async function importFile(file?: File, recognize = false) {
    if (!file) return;
    setBusy(recognize ? t(strings.workspace.readScan) : "Importing");
    setError("");
    try {
      const form = new FormData();
      form.append("file", file);
      const response = await uploadFile(
        recognize ? "/formats/import?ocr=1" : "/formats/import",
        form,
      );
      if (!response.ok) throw await responseError(response);
      const result = (await response.json()) as ReaderDocument;
      if (result.header || result.footer) {
        setPendingImport({
          name: file.name,
          word: true,
          text: [result.header, result.text, result.footer]
            .filter(Boolean)
            .join("\n\n"),
        });
        return;
      }
      if (recognize) {
        setPendingImport({ text: result.text, name: file.name });
        return;
      }
      onChange(result.text);
      setTitle(file.name.replace(/\.(pdf|docx?|md|markdown)$/i, "") || "Document");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Import failed");
    } finally {
      setBusy("");
    }
  }

  async function download(format: "pdf" | "docx", inspect = false) {
    setBusy(`Exporting ${format.toUpperCase()}`);
    setError("");
    try {
      let blob: Blob;
      if (
        review?.key === documentKey &&
        review.file.name.endsWith("." + format)
      )
        blob = review.file;
      else if (format === "pdf" && preview?.key === documentKey)
        blob = preview.blob;
      else if (format === "pdf" && render.current?.key === documentKey) {
        const current = render.current;
        try {
          blob = await current.get();
        } catch (reason) {
          if (current !== render.current) return;
          throw reason;
        }
        if (current !== render.current) return;
      } else {
        const response = await fetch(
          buildApiUrl("/formats/export", { baseUrl: restBase }),
          {
            method: "POST",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({ text, format, style, title }),
            cache: "no-store",
          },
        );
        if (!response.ok) throw await responseError(response);
        blob = await response.blob();
      }
      const filename = `${title.trim().replace(/[^a-z0-9_-]+/gi, "-") || "document"}.${format}`;
      if (inspect) {
        setReview(undefined);
        const file = new File([blob], filename, { type: blob.type });
        const extracted = await readerText(file, text);
        setReview({ key: documentKey, file, ...extracted });
        return;
      }
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = filename;
      anchor.click();
      URL.revokeObjectURL(url);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Export failed");
    } finally {
      setBusy("");
    }
  }

  return (
    <section
      className="grid gap-4 rounded-control border border-app-border bg-app-surface p-4"
      aria-label={t(strings.workspace.documentFormats)}
    >
      <div className="flex flex-wrap items-end gap-3">
        <label className="grid gap-1 text-sm">
          {t(strings.workspace.documentTitle)}{" "}
          <input
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            className="min-h-10 rounded-control border border-app-border bg-app-background px-3"
          />
        </label>
        <label className="grid gap-1 text-sm">
          {t(strings.workspace.layout)}{" "}
          <select
            value={style}
            onChange={(event) => setStyle(event.target.value)}
            className="min-h-10 rounded-control border border-app-border bg-app-background px-3"
          >
            <option value="general">
              {t(strings.workspace.generalDocument)}
            </option>
            <option value="resume">
              {t(strings.workspace.professionalResume)}
            </option>
          </select>
        </label>
        <label className="inline-flex min-h-10 cursor-pointer items-center rounded-control border border-app-border px-3 text-sm">
          {t(strings.workspace.importPdfOrDocx)}{" "}
          <input
            className="sr-only"
            type="file"
            disabled={!!busy || !!pendingImport}
            accept=".md,.markdown,.pdf,.doc,.docx,text/markdown,text/plain,application/pdf,application/msword,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
            onChange={(event) => {
              void importFile(event.target.files?.[0]);
              event.currentTarget.value = "";
            }}
          />
        </label>
        <label className="grid min-h-10 cursor-pointer rounded-control border border-app-border px-3 py-1 text-sm focus-within:ring-2">
          {t(strings.workspace.readScan)}
          <span className="text-xs text-app-muted-foreground">
            {t(strings.workspace.scanLimit)}
          </span>
          <input
            className="sr-only"
            type="file"
            accept=".pdf,application/pdf"
            aria-label={t(strings.workspace.readScan)}
            disabled={!!busy || !!pendingImport}
            onChange={(event) => {
              void importFile(event.target.files?.[0], true);
              event.currentTarget.value = "";
            }}
          />
        </label>
        <button
          type="button"
          disabled={!!busy}
          onClick={() => void download("pdf")}
          className="min-h-10 rounded-control bg-app-primary px-4 text-sm font-medium text-app-primary-foreground"
        >
          {t(strings.workspace.exportPdf)}{" "}
        </button>
        <button
          type="button"
          disabled={!!busy}
          onClick={() => void download("docx")}
          className="min-h-10 rounded-control border border-app-border px-4 text-sm font-medium"
        >
          {t(strings.workspace.exportDocx)}{" "}
        </button>
        {(["pdf", "docx"] as const).map((format) => (
          <button
            key={format}
            type="button"
            disabled={!!busy || !text.trim() || (format === "pdf" && !pdfURL)}
            className="min-h-10 rounded-control border border-app-border px-3 text-sm disabled:opacity-50"
            onClick={() => void download(format, true)}
          >
            {t(
              format === "pdf"
                ? strings.workspace.checkPDF
                : strings.workspace.checkWord,
            )}
          </button>
        ))}
        {busy && (
          <span role="status" className="text-sm text-app-muted-foreground">
            {busy}…
          </span>
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm text-app-danger">
          {error}
        </p>
      )}
      {pendingImport && (
        <section className="grid min-w-0 gap-3 rounded-control border border-app-border p-3 text-sm">
          <h3 className="break-all font-semibold">
            {t(
              pendingImport.word
                ? strings.workspace.wordMargins
                : strings.workspace.scanText,
            )}{" "}
            · {pendingImport.name}
          </h3>
          <p role="status">
            {t(
              pendingImport.word
                ? strings.workspace.marginReview
                : strings.workspace.scanWarning,
            )}
          </p>
          <textarea
            className="min-w-0 w-full rounded-control border border-app-border bg-app-background p-3"
            rows={10}
            aria-label={t(
              pendingImport.word
                ? strings.workspace.wordMargins
                : strings.workspace.scanText,
            )}
            value={pendingImport.text}
            onChange={(event) =>
              setPendingImport({ ...pendingImport, text: event.target.value })
            }
          />
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className="min-h-10 rounded-control bg-app-primary px-3 text-app-primary-foreground disabled:opacity-50"
              disabled={!pendingImport.text.trim() || !!busy}
              onClick={() => {
                onChange(pendingImport.text);
                setTitle(
                  pendingImport.name.replace(/\.(pdf|docx?|md|markdown)$/i, "") ||
                    "Document",
                );
                setPendingImport(undefined);
              }}
            >
              {t(strings.workspace.useScan)}
            </button>
            <button
              type="button"
              className="min-h-10 px-3"
              onClick={() => setPendingImport(undefined)}
            >
              {t(strings.workspace.cancel)}
            </button>
          </div>
        </section>
      )}
      {review?.key === documentKey && (
        <div className="grid gap-2">
          <h3 className="text-sm font-semibold">
            {t(strings.workspace.extractedFrom)} · {review.file.name}
          </h3>
          {review.draftComparison && (
            <Comparison result={review.draftComparison} />
          )}
          <ReadingWarning document={review} />
          <TextReview text={review.text} situation={situation} />
        </div>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        <label className="grid gap-2 text-sm font-medium">
          {t(strings.workspace.editableText)}{" "}
          <textarea
            value={text}
            onChange={(event) => onChange(event.target.value)}
            rows={18}
            className="min-h-80 resize-y rounded-control border border-app-border bg-app-background p-4 font-mono text-sm font-normal leading-6"
          />
        </label>
        <div className="grid gap-2 text-sm font-medium">
          {t(strings.workspace.renderedPreview)}{" "}
          {pdfURL ? (
            <iframe
              title={t(strings.workspace.renderedDocumentPreview)}
              src={pdfURL}
              className="h-[34rem] w-full rounded-control border border-app-border bg-white"
            />
          ) : (
            <div className="grid h-[34rem] place-items-center rounded-control border border-app-border text-sm text-app-muted-foreground">
              {text.trim()
                ? t(strings.workspace.preparingDocumentPreview)
                : t(strings.workspace.editableText)}{" "}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

function Comparison({
  result,
}: {
  result: NonNullable<ReaderDocument["draftComparison"]>;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  if (result.matches)
    return (
      <p role="status" className="text-sm">
        {t(w.visibleMatch)}
      </p>
    );
  return (
    <aside
      role="status"
      className="grid min-w-0 gap-2 rounded-control border border-app-border p-3 text-sm"
    >
      <strong>{t(w.firstDifference, { position: result.position })}</strong>
      <dl className="grid gap-2 sm:grid-cols-2">
        <div className="min-w-0">
          <dt>{t(w.inDraft)}</dt>
          <dd className="break-all font-mono" dir="auto">
            {result.draft ?? t(w.endOfText)}
          </dd>
        </div>
        <div className="min-w-0">
          <dt>{t(w.readerView)}</dt>
          <dd className="break-all font-mono" dir="auto">
            {result.reader ?? t(w.endOfText)}
          </dd>
        </div>
      </dl>
    </aside>
  );
}

export default Formats;
