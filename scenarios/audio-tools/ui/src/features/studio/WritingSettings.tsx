import { useMemo, useState } from "react";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { dictationLocales, savedProjects, type useWritingSettings } from "./useWritingSettings";

interface Props {
  settings: ReturnType<typeof useWritingSettings>;
  armed: boolean;
  editing: boolean;
}

export function WritingSettings({ settings, armed, editing }: Props) {
  const { t } = useTranslation();
  const labels = strings.studio.dictate;
  const { modes, language, locale } = settings;
  const display = getCurrentLocale();
  const options = useMemo(() => {
    const names = new Intl.DisplayNames(display, { type: "language", languageDisplay: "standard" });
    const collator = new Intl.Collator(display);
    return dictationLocales.map(code => ({ code, label: names.of(code) ?? code }))
      .sort((a, b) => collator.compare(a.label, b.label))
      .map(({ code, label }) => <option value={code} key={code}>{label}</option>);
  }, [display]);
  const [name, setName] = useState("");
  const [projects, setProjects] = useState<string[]>([]);
  const project = name.normalize().trim();
  function choose(next: string) {
    setProjects(savedProjects());
    settings.setProject(next);
    setName("");
  }
  const next = armed ? "plain" : settings.mode;
  return <>
    <label className="st-label">
      {t(labels.dictationLanguage)}
      <select className="st-input" value={locale} onChange={event => {
        const choice = dictationLocales.find(item => item === event.target.value);
        if (choice) settings.update({ locale: choice });
      }}>{options}</select>
    </label>
    <p className="st-hint">{t(labels.languageHelp)}</p>
    <label className="st-label">
      {t(labels.nextTurn)}
      <select className="st-input" value={next} disabled={armed} onChange={event => {
        const mode = modes.find(item => item === event.target.value);
        if (mode) settings.update({ mode });
      }}>
        {modes.map(mode => <option value={mode} key={mode}>{t(labels[mode === "email" ? "emailLayout" : mode])}</option>)}
      </select>
    </label>
    {next !== "plain" && <p className="st-hint">{t(labels[`${next}Help`])}</p>}
    <details className="st-stack-sm" onToggle={event => {
      if (event.currentTarget.open) setProjects(savedProjects());
    }}>
      <summary>{t(labels.settings)} · <bdi className="break-all">{settings.project || t(labels.personal)}</bdi></summary>
      <div className="st-stack-sm">
        <label className="st-check">
          <input type="checkbox" checked={settings.tidy} onChange={event => settings.update({ tidy: event.target.checked })} />
          <span>{t(labels.keepTidy)}</span>
        </label>
        {settings.tidy && <p className="st-legal">{t(labels.localeHelp)}</p>}
        {settings.tidy && language === "en" && <p className="st-legal">{t(labels.tidyNote)}</p>}
        {settings.tidy && language === "en" && (
          <label className="st-check">
            <input type="checkbox" checked={settings.autoFormat} disabled={armed}
              onChange={event => settings.update({ autoFormat: event.target.checked })} />
            <span className="st-hint">{t(labels.autoFormat)}</span>
          </label>
        )}
        <p className="st-hint">{t(labels.settingsHelp)}</p>
        <div className="st-row">
          <button type="button" className="st-btn st-btn--secondary" disabled={armed || settings.invalid || settings.saved || settings.mode === "command"}
            onClick={() => settings.save()}>{t(labels.saveSettings)}</button>
          {settings.stored && (
            <button type="button" className="st-btn st-btn--secondary" onClick={() => settings.save(true)}>
              {t(labels.resetSettings)}
            </button>
          )}
        </div>
        {settings.failed ? <p role="alert">{t(labels.settingsFailed)}</p>
          : settings.saved && <p role="status" className="st-legal">{t(labels.settingsSaved)}</p>}
        <p className="st-hint">{t(labels.projectHelp)}</p>
        {editing && <p role="status">{t(labels.unsavedProject)}</p>}
        <fieldset className="st-stack-sm" disabled={editing}>
          <div className="st-row">
            {["", ...projects].filter(item => item !== settings.project).map(item => (
              <button type="button" key={item} className="st-btn st-btn--secondary" onClick={() => choose(item)}>
                <bdi>{item || t(labels.personal)}</bdi>
              </button>
            ))}
          </div>
          <label className="st-label">{t(labels.project)}
            <input className="st-input" dir="auto" maxLength={60} autoComplete="off"
              value={name} onChange={event => setName(event.target.value)} />
          </label>
          <button type="button" className="st-btn st-btn--secondary" onClick={() => choose(project)}
            disabled={!project || project === settings.project}>{t(labels.useProject)}</button>
        </fieldset>
      </div>
    </details>
  </>;
}
