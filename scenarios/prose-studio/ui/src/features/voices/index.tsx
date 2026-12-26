import { useCallback, useEffect, useState } from "react";
import { studioApi, type VoiceVersion, type Voice } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./voices.css";

type Props = {
  value: string;
  change: (key: string) => void;
  draft?: string;
  disabled?: boolean;
};

function lines(value: string) {
  return value
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
}

export function VoiceLibrary({ value, change, draft, disabled }: Props) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [list, setList] = useState<VoiceVersion[]>([]);
  const [form, setForm] = useState<Voice>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");
  const report = useCallback(
    (err: unknown) => {
      setError(err instanceof Error ? err.message : t(w.voiceError));
    },
    [t, w.voiceError],
  );
  useEffect(() => {
    let active = true;
    studioApi
      .voices()
      .then((rows) => {
        if (active && Array.isArray(rows)) setList(rows);
      })
      .catch((err: unknown) => {
        if (active) report(err);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [report]);
  async function edit() {
    setBusy(true);
    setSaved("");
    setError("");
    try {
      setForm(await studioApi.voice(value));
    } catch (err) {
      report(err);
    } finally {
      setBusy(false);
    }
  }
  async function save(v: Voice) {
    setError("");
    const key = v.key.trim();
    if (!v.version && list.some((row) => row.key === key)) {
      setError(t(w.voiceConflict));
      return;
    }
    const next = {
      ...v,
      key,
      version: (v.version ?? 0) + 1,
      directives: lines(v.directives?.join("\n") ?? ""),
      anti_patterns: lines(v.anti_patterns?.join("\n") ?? ""),
      lexicon: lines(v.lexicon?.join("\n") ?? ""),
      exemplars:
        v.exemplars?.map((sample) => sample.trim()).filter(Boolean) ?? [],
    };
    if (
      !key ||
      !(
        next.directives.length ||
        next.exemplars.length ||
        next.lexicon.length ||
        next.anti_patterns.length
      )
    ) {
      setError(t(w.voiceRequired));
      return;
    }
    setBusy(true);
    try {
      const result = await studioApi.saveVoice(next);
      setList((old) => [
        ...old.filter((row) => row.key !== result.key),
        { key: result.key, version: result.version },
      ]);
      setForm(undefined);
      change(result.key);
      setSaved(result.key + " · v" + String(result.version));
    } catch (err) {
      report(err);
    } finally {
      setBusy(false);
    }
  }
  const locked = form?.frozen || form?.authority === "file";
  return (
    <div className="voice-library">
      <p>{t(w.voiceHint)}</p>
      {!busy && !error && !list.length && !form && <p>{t(w.noVoices)}</p>}
      <fieldset disabled={busy || disabled}>
        {!form ? (
          <>
            <label>
              {t(w.selectedVoice)}
              <select
                value={value}
                onChange={(e) => {
                  change(e.target.value);
                  setSaved("");
                  setError("");
                }}
              >
                <option value="">{t(w.defaultVoice)}</option>
                {list.map((row) => (
                  <option key={row.key} value={row.key}>
                    {row.key}
                    {" · "}
                    {row.version}
                  </option>
                ))}
              </select>
            </label>
            <div className="voice-actions">
              <button
                type="button"
                onClick={() => {
                  setForm({ key: "" });
                  setError("");
                  setSaved("");
                }}
              >
                {t(w.newVoice)}
              </button>
              {value && (
                <button type="button" onClick={() => void edit()}>
                  {t(w.inspectVoice)}
                </button>
              )}
            </div>
          </>
        ) : (
          <>
            <label>
              {t(w.voiceKey)}
              <input
                value={form.key}
                disabled={!!form.version}
                maxLength={100}
                onChange={(e) => setForm({ ...form, key: e.target.value })}
              />
            </label>
            {form.parent && (
              <p>
                {t(w.voiceParent)} {form.parent}
              </p>
            )}
            <fieldset disabled={locked}>
              {(["directives", "anti_patterns", "lexicon"] as const).map(
                (key, i) => (
                  <label key={key}>
                    {t(
                      i === 0
                        ? w.voiceRules
                        : i === 1
                          ? w.voiceAvoid
                          : w.voiceTerms,
                    )}
                    <textarea
                      rows={2}
                      value={form[key]?.join("\n") ?? ""}
                      onChange={(e) =>
                        setForm({ ...form, [key]: e.target.value.split("\n") })
                      }
                    />
                  </label>
                ),
              )}
              {(form.exemplars?.length ? form.exemplars : [""]).map(
                (sample, i) => (
                  <label key={i}>
                    {t(w.voiceSample)} {i + 1}
                    <textarea
                      rows={4}
                      value={sample}
                      onChange={(e) => {
                        const samples = [...(form.exemplars ?? [])];
                        samples[i] = e.target.value;
                        setForm({ ...form, exemplars: samples });
                      }}
                    />
                  </label>
                ),
              )}
              <div className="voice-actions">
                <button
                  type="button"
                  onClick={() =>
                    setForm({
                      ...form,
                      exemplars: [
                        ...(form.exemplars?.length ? form.exemplars : [""]),
                        "",
                      ],
                    })
                  }
                >
                  {t(w.addSample)}
                </button>
                {draft?.trim() && (
                  <button
                    type="button"
                    onClick={() =>
                      setForm({
                        ...form,
                        exemplars: [
                          ...(form.exemplars ?? []).filter(Boolean),
                          draft,
                        ],
                      })
                    }
                  >
                    {t(w.useDraftSample)}
                  </button>
                )}
              </div>
            </fieldset>
            <p>{t(w.voiceRetention)}</p>
            <div className="voice-actions">
              <button
                type="button"
                onClick={() => {
                  setForm(undefined);
                  setError("");
                }}
              >
                {t(w.cancel)}
              </button>
              {locked ? (
                <span>{t(w.voiceLocked)}</span>
              ) : (
                <button type="button" onClick={() => void save(form)}>
                  {t(w.saveVoice)}
                </button>
              )}
            </div>
          </>
        )}
      </fieldset>
      {busy && <progress />}
      {saved && (
        <p role="status">
          {t(w.voiceSaved)} {saved}
        </p>
      )}
      {error && <p role="alert">{error}</p>}
    </div>
  );
}

export function VoiceManager() {
  const [voice, setVoice] = useState("");
  return <VoiceLibrary value={voice} change={setVoice} />;
}
