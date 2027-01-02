import { useLayoutEffect, useState } from "react";
import { validateSnippets, type DictationSnippet } from "@vrooli/audio-capture-browser";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { useSnippets } from "./useSnippets";

interface Props {
  library: ReturnType<typeof useSnippets>;
  insert: (text: string) => void;
  onEditing?: (editing: boolean) => void;
}

export function DictationSnippets({ library, insert, onEditing }: Props) {
  const { t } = useTranslation();
  const s = strings.studio.snippets;
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState<DictationSnippet | null>(null);
  const [phrase, setPhrase] = useState("");
  const [text, setText] = useState("");
  const [error, setError] = useState<typeof s.duplicate | typeof s.invalid | typeof s.conflict | typeof s.storage | null>(null);
  const { entries, save, armed, setArmed } = library;

  const dirty = saving || !!editing || !!phrase || !!text;
  useLayoutEffect(() => { onEditing?.(dirty); }, [onEditing, dirty]);

  function edit(entry: DictationSnippet | null) {
    setEditing(entry);
    setPhrase(entry?.phrase ?? "");
    setText(entry?.text ?? "");
    setError(null);
  }

  function reportError(e: unknown) {
    setError(e instanceof Error && e.message === "duplicate" ? s.duplicate :
      e instanceof Error && e.message === "invalid" ? s.invalid : s.storage);
  }

  async function importFile(file: File) {
    try {
      const imported = validateSnippets(JSON.parse(await file.text()));
      if (!imported.length) throw new Error("invalid");
      await save(imported);
      setError(null);
    } catch (err) {
      if (err instanceof SyntaxError) setError(s.invalid);
      else reportError(err);
    }
  }

  async function commit(rows: readonly DictationSnippet[]) {
    setSaving(true);
    try {
      await save(rows, editing);
      edit(null);
    } catch (e) {
      reportError(e);
    } finally {
      setSaving(false);
    }
  }

  const stale = editing && !library.contains(editing);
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
                <button type="button" className="st-btn st-btn--secondary" onClick={() => {
                  if (library.contains(entry)) insert(entry.text);
                  else setError(s.conflict);
                }}>{t(s.insert)}</button>
                <button type="button" className="st-btn st-btn--secondary" disabled={saving} onClick={() => edit(entry)}>{t(s.edit)}</button>
              </div>
            </div>
          ))}
          <label className="st-label">{t(s.phrase)}
            <input className="st-input" disabled={saving} value={phrase} onChange={e => setPhrase(e.target.value)} />
          </label>
          <label className="st-label">{t(s.body)}
            <textarea className="st-textarea" rows={3} disabled={saving} value={text} onChange={e => setText(e.target.value)} />
          </label>
          <div className="st-row">
            <button type="button" className="st-btn st-btn--secondary" disabled={saving || !!stale || !phrase.trim() || !text.trim()}
              onClick={() => void commit([{ phrase, text }])}>
              {t(s.save)}
            </button>
            {dirty && (
              <button type="button" className="st-btn st-btn--secondary" disabled={saving} onClick={() => edit(null)}>{t(s.cancel)}</button>
            )}
            {editing && (
              <button type="button" className="st-btn st-btn--secondary" disabled={saving || !!stale} onClick={() => void commit([])}>{t(s.remove)}</button>
            )}
          </div>
          {entries.length > 0 && <a download="pan-snippets.json"
            href={"data:application/json;charset=utf-8," + encodeURIComponent(JSON.stringify(entries, null, 2))}>{t(s.export)}</a>}
          <label className="st-label">{t(s.import)}
            <input type="file" accept=".json,application/json" onChange={e => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (file) void importFile(file);
            }} />
          </label>
          {(stale || error) && <p role="alert">{t(stale ? s.conflict : error ?? s.storage)}</p>}
        </div>
      )}
    </details>
  );
}
