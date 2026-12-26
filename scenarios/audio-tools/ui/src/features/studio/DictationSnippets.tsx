import { useState } from "react";
import { validateSnippets, type DictationSnippet } from "@vrooli/audio-capture-browser";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { useSnippets } from "./useSnippets";

interface Props {
  library: ReturnType<typeof useSnippets>;
  insert: (text: string) => void;
}

export function DictationSnippets({ library, insert }: Props) {
  const { t } = useTranslation();
  const s = strings.studio.snippets;
  const [editing, setEditing] = useState<DictationSnippet | null>(null);
  const [phrase, setPhrase] = useState("");
  const [text, setText] = useState("");
  const [error, setError] = useState<typeof s.duplicate | typeof s.invalid | typeof s.storage | null>(null);
  const { entries, save, armed, setArmed } = library;

  function edit(entry: DictationSnippet | null) {
    setEditing(entry);
    setPhrase(entry?.phrase ?? "");
    setText(entry?.text ?? "");
    setError(null);
  }

  function commit(rows: readonly DictationSnippet[]) {
    try {
      save(rows);
      edit(null);
    } catch (e) {
      setError(e instanceof Error && e.message === "duplicate" ? s.duplicate :
        e instanceof Error && e.message === "invalid" ? s.invalid : s.storage);
    }
  }

  const stale = editing && !entries.includes(editing);
  return (
    <details className="st-stack" data-testid="dictate-snippets">
      <summary>{t(s.title)}{armed && " · " + t(s.armed)}</summary>
      {!library.available ? <p role="alert">{t(s.storage)}</p> : (
        <div className="st-stack">
          <p className="st-hint">{t(s.help)}</p>
          {entries.length > 0 && (
            <label className="st-row st-check-inline">
              <input type="checkbox" checked={armed} onChange={e => setArmed(e.target.checked)} />
              {t(s.armed)}
            </label>
          )}
          {entries.map(entry => (
            <div className="st-stack" key={entry.phrase}>
              <strong dir="auto">{entry.phrase}</strong>
              <div dir="auto" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{entry.text}</div>
              <div className="st-row">
                <button type="button" className="st-btn st-btn--secondary" onClick={() => insert(entry.text)}>{t(s.insert)}</button>
                <button type="button" className="st-btn st-btn--secondary" onClick={() => edit(entry)}>{t(s.edit)}</button>
              </div>
            </div>
          ))}
          <label className="st-label">{t(s.phrase)}
            <input className="st-input" value={phrase} onChange={e => setPhrase(e.target.value)} />
          </label>
          <label className="st-label">{t(s.body)}
            <textarea className="st-textarea" rows={3} value={text} onChange={e => setText(e.target.value)} />
          </label>
          <div className="st-row">
            <button type="button" className="st-btn st-btn--secondary" disabled={!!stale || !phrase.trim() || !text.trim()}
              onClick={() => commit(editing ? entries.map(row => row === editing ? { phrase, text } : row) : [...entries, { phrase, text }])}>
              {t(s.save)}
            </button>
            {editing && <>
              <button type="button" className="st-btn st-btn--secondary" onClick={() => edit(null)}>{t(s.cancel)}</button>
              <button type="button" className="st-btn st-btn--secondary" disabled={!!stale} onClick={() => commit(entries.filter(row => row !== editing))}>{t(s.remove)}</button>
            </>}
          </div>
          {entries.length > 0 && <a download="pan-snippets.json"
            href={"data:application/json;charset=utf-8," + encodeURIComponent(JSON.stringify(entries, null, 2))}>{t(s.export)}</a>}
          <label className="st-label">{t(s.import)}
            <input type="file" accept=".json,application/json" onChange={async e => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (!file) return;
              try {
                const imported = validateSnippets(JSON.parse(await file.text()));
                if (!imported.length) throw new Error("invalid");
                commit([...entries, ...imported]);
              } catch (err) {
                setError(err instanceof Error && err.message === "duplicate" ? s.duplicate : s.invalid);
              }
            }} />
          </label>
          {(stale || error) && <p role="alert">{t(stale ? s.storage : error ?? s.storage)}</p>}
        </div>
      )}
    </details>
  );
}
