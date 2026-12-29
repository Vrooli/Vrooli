import { useRef, useState } from "react";
import { studioApi } from "../../api/studio";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { readerText } from "../inspection/client";

export type ReviewedSample = {
  key: string;
  label: string;
  text: string;
  generated?: boolean;
};
type Choice = { id: string; version: number; label: string };

export function SamplePicker({
  items,
  change,
  loading,
  setLoading,
}: {
  items: ReviewedSample[];
  change: (items: ReviewedSample[]) => void;
  loading: boolean;
  setLoading: (value: boolean) => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const fileId = useRef(0);
  const [choices, setChoices] = useState<Choice[]>();
  const [index, setIndex] = useState("");
  const [error, setError] = useState("");
  const selected = choices?.[Number(index)];
  async function read(action: () => Promise<void>) {
    setLoading(true);
    setError("");
    try {
      await action();
    } catch (err) {
      setError(err instanceof Error ? err.message : t(w.sampleReadError));
    } finally {
      setLoading(false);
    }
  }
  function add(item: ReviewedSample) {
    if (typeof item.text !== "string" || !item.text.trim())
      throw new Error(t(w.sampleReadError));
    if (new TextEncoder().encode(item.text).length > 950000)
      throw new Error(t(w.sampleTooLarge));
    change([...items, item]);
    setIndex("");
  }
  async function browse() {
    const runs = await studioApi.runs();
    setChoices(
      runs
        .filter((r) => r.status === "done" && r.summary)
        .flatMap((r) =>
          Array.from({ length: Math.min(2, r.request.count ?? 0) }, (_, i) => ({
            id: r.id,
            version: i + 1,
            label: [
              new Date(r.createdAt).toLocaleDateString(),
              r.request.message || r.id.slice(0, 8),
              t(w.sampleVersion) + " " + String(i + 1),
            ].join(" · "),
          })),
        ),
    );
  }
  async function loadDraft(choice: Choice) {
    const data = await studioApi.sample(choice.id, choice.version);
    add({
      key: choice.id,
      label: choice.label,
      text: data.text,
      generated: data.generated,
    });
  }
  async function loadFile(file: File) {
    const doc = await readerText(file);
    add({
      key: "file-" + String(++fileId.current),
      label: file.name,
      text: doc.text,
    });
  }
  return (
    <>
      <fieldset disabled={loading} className="grid min-w-0 gap-2">
        {!choices ? (
          <button type="button" onClick={() => void read(browse)}>
            {t(w.loadWritingSamples)}
          </button>
        ) : !choices.length ? (
          <p>{t(w.emptySamples)}</p>
        ) : (
          <>
            <select
              aria-label={t(w.chooseSample)}
              className="min-w-0 w-full rounded border p-2"
              value={index}
              onChange={(e) => setIndex(e.target.value)}
            >
              <option value="">{t(w.chooseSample)}</option>
              {choices.map((c, i) => (
                <option
                  key={i}
                  value={i}
                  disabled={items.some((item) => item.key === c.id)}
                >
                  {c.label}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={!index || !selected}
              onClick={() => {
                if (selected) void read(() => loadDraft(selected));
              }}
            >
              {t(w.addSelectedSample)}
            </button>
          </>
        )}
        <label>
          {t(w.sampleDocument)}
          <input
            className="block w-full min-w-0"
            type="file"
            accept=".pdf,.doc,.docx,.md,.markdown,.txt"
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (file) void read(() => loadFile(file));
            }}
          />
        </label>
        {error && <p role="alert">{error}</p>}
        {items.length > 0 && <p>{t(w.reviewSamples)}</p>}
        {items.map((item, i) => (
          <div key={item.key} className="grid min-w-0 gap-1 border-t pt-2">
            {item.generated && <strong>{t(w.generatedSample)}</strong>}
            <label className="break-words">
              {item.label}
              <textarea
                rows={5}
                className="block w-full rounded border p-2"
                value={item.text}
                onChange={(e) =>
                  change(
                    items.map((v, j) =>
                      i === j ? { ...v, text: e.target.value } : v,
                    ),
                  )
                }
              />
            </label>
            <button
              type="button"
              onClick={() => change(items.filter((_, j) => j !== i))}
            >
              {t(w.removeSample)}
            </button>
          </div>
        ))}
      </fieldset>
    </>
  );
}
