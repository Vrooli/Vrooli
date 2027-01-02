import { useEffect, useState } from "react";
import { studioApi, type Collection, type Example } from "../api/studio";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

export function Showcase({ back }: { back: () => void }) {
  const { t } = useTranslation();
  const [items, setItems] = useState<Collection[]>([]);
  const [error, setError] = useState("");
  const [revision, refresh] = useState(0);
  useEffect(() => {
    let active = true;
    studioApi.showcase().then(
      (data) => { if (active) { setItems(data); setError(""); } },
      (reason: unknown) => { if (active) setError(String(reason)); },
    );
    return () => { active = false; };
  }, [revision]);

  return (
    <div className="inspector-content showcase">
      <button className="showcase-action" onClick={back}>{t(strings.showcase.history)}</button>
      <button className="showcase-action" onClick={() => refresh(n => n + 1)}>{t(strings.showcase.refresh)}</button>
      <p className="inspector-intro">{t(strings.showcase.feedback)}</p>
      {error && <p role="alert">{error}</p>}
      {[...items].sort((a, b) => Number(!!b.examples.length) - Number(!!a.examples.length)).map(({ title, situation, examples, mean, rated }) => (
        <details key={situation}>
          <summary>
            {title} ({examples.length})
            <small>{mean && `${mean.toFixed(1)}/5 · `}{t(strings.showcase.rated, { total: rated })}</small>
          </summary>
          {!examples.length && <>
            <p>{t(strings.showcase.empty)}</p>
            <code>{`prose-studio write --showcase --situation ${situation} "…"`}</code>
          </>}
          {examples.map(example => (
            <Sample key={`${example.run}:${example.version}`} item={example} saved={() => refresh(n => n + 1)} />
          ))}
        </details>
      ))}
    </div>
  );
}

function Sample({ item, saved }: { item: Example; saved: () => void }) {
  const { t } = useTranslation();
  const { run, version, status, steps } = item;
  const [text, setText] = useState<string>();
  const [score, setScore] = useState(item.score);
  const [note, setNote] = useState(item.note);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  async function act() {
    setBusy(true);
    setMessage("");
    try {
      if (text === undefined) {
        setText((await studioApi.sample(run, version)).text);
      } else {
        await studioApi.rate({ run, version, score, note });
        setMessage(t(strings.showcase.saved));
        saved();
      }
    } catch (reason) {
      setMessage(String(reason));
    } finally {
      setBusy(false);
    }
  }
  return (
    <article>
      <small>{new Date(item.created).toLocaleString()} · {status}</small>
      {steps?.length ? steps.map((step, i) => (
        <small key={i}>{[step.name, step.provider, step.model].filter(Boolean).join(" · ")}</small>
      )) : <small>{t(strings.showcase.unknown)}</small>}
      {status === "done" && <>
        <b>{t(strings.showcase.draft, { number: version })} {item.score ? `· ${item.score}/5` : ""}</b>
        {text !== undefined && <>
          <p dir="auto">{text}</p>
          <label>{t(strings.showcase.score)}
            <select value={score} disabled={busy} onChange={e => setScore(Number(e.target.value))}>
              <option value={0}>—</option>
              {[1, 2, 3, 4, 5].map(n => <option key={n}>{n}</option>)}
            </select>
          </label>
          <label>{t(strings.showcase.note)}
            <textarea rows={3} disabled={busy} value={note} onChange={e => setNote(e.target.value)} />
          </label>
        </>}
        <button className="showcase-action" disabled={busy || (text !== undefined && !score)} onClick={() => void act()}>
          {t(text === undefined ? strings.showcase.read : strings.showcase.save)}
        </button>
        <small role="status">{message}</small>
      </>}
    </article>
  );
}
