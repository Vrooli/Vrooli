import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState, useMemo } from "react";
import { recipientText } from "../formats/visual";
import { readerText, type ReaderDocument } from "./client";
import { TextReview } from "./TextReview";

export { TextReview };

export function Inspection({
  text,
  situation,
}: {
  text: string;
  situation: string;
}) {
  const { t } = useTranslation();
  const visible = useMemo(() => recipientText(text), [text]);
  const [document, setDocument] = useState<{ name: string } & ReaderDocument>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  async function read(file: File) {
    setLoading(true);
    setError("");
    setDocument(undefined);
    try {
      setDocument({ name: file.name, ...(await readerText(file)) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Import failed");
    } finally {
      setLoading(false);
    }
  }
  return (
    <>
      <label className="block text-sm">
        {t(strings.workspace.inspectFile)}
        <input
          className="my-2 block w-full"
          type="file"
          accept=".pdf,.doc,.docx,.md,.markdown,.txt"
          disabled={loading}
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) void read(file);
            e.currentTarget.value = "";
          }}
        />
      </label>
      {error && <p role="alert">{error}</p>}
      {loading ? (
        <p role="status">{t(strings.workspace.readingFile)}</p>
      ) : (
        <>
          {document && (
            <div className="my-2 flex flex-wrap items-center gap-2 text-sm">
              <strong>{document.name}</strong>
              <button
                type="button"
                className="underline"
                onClick={() => setDocument(undefined)}
              >
                {t(strings.workspace.returnDraft)}
              </button>
            </div>
          )}
          <ReadingWarning document={document} />
          <TextReview
            key={document ? "file" : "draft"}
            text={document?.text ?? visible}
            source={document ? undefined : text}
            situation={situation}
          />
        </>
      )}
    </>
  );
}

export default Inspection;

export function ReadingWarning({ document }: { document?: ReaderDocument }) {
  const { t } = useTranslation();
  if (document?.header || document?.footer)
    return (
      <aside
        role="status"
        className="my-3 grid gap-2 rounded-lg border border-app-border bg-app-background p-3 text-sm"
      >
        <strong>{t(strings.workspace.wordMargins)}</strong>
        <p>{t(strings.workspace.marginWarning)}</p>
        <dl>
          {document.header && (
            <>
              <dt>{t(strings.workspace.wordHeader)}</dt>
              <dd className="whitespace-pre-wrap break-words">
                {document.header}
              </dd>
            </>
          )}
          {document.footer && (
            <>
              <dt>{t(strings.workspace.wordFooter)}</dt>
              <dd className="whitespace-pre-wrap break-words">
                {document.footer}
              </dd>
            </>
          )}
        </dl>
      </aside>
    );
  const difference = document?.readingDifference;
  if (!difference) return null;
  return (
    <aside
      className="my-3 grid gap-2 rounded-lg border border-app-border bg-app-background p-3 text-sm"
      role="status"
    >
      <strong>{t(strings.workspace.readingDifference)}</strong>
      <dl className="grid gap-3 sm:grid-cols-2">
        <div className="min-w-0">
          <dt className="text-xs font-medium">
            {t(strings.workspace.readerView)}
          </dt>
          <dd className="break-words">{difference.reader}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs font-medium">{t(strings.workspace.layout)}</dt>
          <dd className="break-words">{difference.layout}</dd>
        </div>
      </dl>
    </aside>
  );
}
