import { bytes, read, type Row } from "./rows";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { path, url, useAction, type Corpus } from "./api";
import { Notice } from "./common";
type Preview = {
  id: string;
  digest: string;
  accepted: number;
  issues: string[];
  total: number;
};
export function ImportFiles({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const [files, setFiles] = useState<File[]>([]);
  const [review, setReview] = useState<Preview>();
  const [progress, setProgress] = useState("");
  const action = useAction();
  const navigate = useNavigate();
  const base = path(c) + "/imports";
  function preview() {
    action.run(async (send) => {
      if (files.reduce((n, f) => n + f.size, 0) > 64000000)
        throw new Error(t(strings.studioTraining.splitImport));
      const { id } = await send<{ id: string }>(base, {}, c.revision);
      let rows: Row[] = [];
      let size = 0,
        sequence = 0;
      async function flush() {
        if (!rows.length) return;
        setProgress(
          t(strings.studioTraining.sendingBatch) + String(sequence + 1) + "…",
        );
        await send(
          base + "/" + id + "/chunks/" + String(sequence++),
          { rows },
          c.revision,
          "PUT",
        );
        rows = [];
        size = 0;
      }
      for (const file of files) {
        for (const row of await read(file)) {
          const n = bytes(row) + 1;
          if (n > 950000) throw new Error(t(strings.studioTraining.splitLong));
          if (size + n > 950000) await flush();
          rows.push(row);
          size += n;
        }
      }
      await flush();
      setReview(
        await send<Preview>(base + "/" + id + "/preview", {}, c.revision),
      );
      setProgress("");
    });
  }
  return (
    <section>
      <h3>{t(strings.studioTraining.importLocalFiles)}</h3>
      <p className="quiet">
        {t(
          strings.studioTraining
            .oneIndependentDocumentPerUTF8TextOrMarkdownFileFo,
        )}{" "}
      </p>
      <label>
        {t(strings.studioTraining.chooseFiles)}{" "}
        <input
          type="file"
          accept=".txt,.md,.jsonl"
          multiple
          disabled={action.busy}
          onChange={(e) => {
            action.reset();
            setFiles(Array.from(e.target.files ?? []));
            setReview(undefined);
          }}
        />
      </label>
      {!review ? (
        <button
          className="outline"
          disabled={!files.length || action.busy}
          onClick={preview}
        >
          {t(strings.studioTraining.previewImport)}{" "}
        </button>
      ) : (
        <>
          <p>
            {review.accepted} {t(strings.studioTraining.of)} {review.total}{" "}
            {t(strings.studioTraining.samplesNewOrChanged)}{" "}
          </p>
          {review.issues.length > 0 && (
            <div className="tr-issue tr-scroll">
              {review.issues.map((msg) => (
                <p key={msg}>{msg}</p>
              ))}
            </div>
          )}
          <button
            className="primary"
            disabled={!review.accepted || action.busy}
            onClick={() =>
              action.run(async (send) => {
                await send(
                  base + "/" + review.id + "/commit",
                  {
                    digest: review.digest,
                    skipInvalid: !!review.issues.length,
                  },
                  c.revision,
                );
                navigate(url(c));
              })
            }
          >
            {review.issues.length
              ? t(strings.studioTraining.skipRows)
              : t(strings.studioTraining.importCount)}
            {review.accepted} {t(strings.studioTraining.samples)}{" "}
          </button>
        </>
      )}
      {action.busy && (
        <p role="status">{progress || t(strings.studioTraining.processing)}</p>
      )}
      <Notice error={action.error} />
    </section>
  );
}
