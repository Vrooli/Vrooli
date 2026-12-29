import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { call, type Corpus, type Page, path } from "./api";
import { Notice } from "./common";

/** Keep permission evidence and local grants out of portable exports. */
export function Export({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const [include, setInclude] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  async function download() {
    setBusy(true);
    setError(null);
    try {
      const parts: BlobPart[] = [];
      let offset = 0;
      for (;;) {
        const page = await call<Page<Record<string, unknown>>>(
          path(c) +
            "/export?limit=250&offset=" +
            String(offset) +
            "&text=" +
            String(include),
        );
        if (page.revision !== c.revision)
          throw new Error(t(strings.studioTraining.changedExport));
        const lines = page.items.map((row) => {
          const {
            title,
            sourceKind,
            sourceId,
            authorId,
            threadId,
            publication,
            publishedAt,
            language,
            tags,
          } = row;
          return JSON.stringify({
            sourceKind,
            sourceId,
            authorId,
            threadId,
            publication,
            publishedAt,
            language,
            tags,
            title,
            ...(include
              ? { text: row.text }
              : {
                  use: row.use,
                  revision: row.revision,
                  withdrawn: row.withdrawn,
                }),
          });
        });
        parts.push(lines.join("\n") + "\n");
        offset += page.items.length;
        if (offset >= page.total) break;
        if (!page.items.length)
          throw new Error(t(strings.studioTraining.earlyExport));
      }
      const link = document.createElement("a");
      const href = URL.createObjectURL(
        new Blob(parts, { type: "application/x-ndjson" }),
      );
      link.href = href;
      link.download =
        "writing-" + c.id + "-" + (include ? "private" : "metadata") + ".jsonl";
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(href), 1000);
      setInclude(false);
    } catch (e) {
      setError(
        e instanceof Error
          ? e
          : new Error(t(strings.studioTraining.failedExport)),
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <details className="tx-inspect">
      <summary>{t(strings.studioTraining.exportSamples)}</summary>
      <p className="quiet">
        {t(
          strings.studioTraining
            .downloadTheActiveSetAsJSONLPermissionRecordsStayP,
        )}
      </p>
      <label className="tr-check">
        <input
          type="checkbox"
          checked={include}
          disabled={busy}
          onChange={(e) => setInclude(e.target.checked)}
        />
        {t(strings.studioTraining.includePrivateSampleTextInThisDownload)}
      </label>
      <button
        className="outline"
        disabled={busy}
        onClick={() => void download()}
      >
        {busy
          ? t(strings.studioTraining.exporting)
          : include
            ? t(strings.studioTraining.privateText)
            : t(strings.studioTraining.metadata)}
      </button>
      <Notice error={error} />
    </details>
  );
}
