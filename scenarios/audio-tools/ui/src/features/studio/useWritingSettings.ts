import { useState } from "react";
import { useLocalSnapshot } from "../../hooks/useLocalSnapshot";
import { primarySubtag } from "../../services/models";
import type { RecordingMode } from "./useDictationNotes";

export const SETTINGS_KEY = "audio-tools.studio.dictate.settings.v1";
const prefix = "audio-tools.studio.project:";
// Whisper Small's language tokens that round-trip through the API's BCP 47
// parser. The legacy tl/jw aliases are canonicalized to unsupported codes.
// Regional choices share a decoder token and only affect local suggestions.
export const dictationLocales = [
  "af", "am", "ar", "as", "az", "ba", "be", "bg", "bn", "bo", "br", "bs", "ca", "cs", "cy",
  "da", "de", "de-CH", "el", "en", "en-CA", "en-GB", "en-US", "es", "et", "eu", "fa", "fi", "fo", "fr",
  "gl", "gu", "ha", "haw", "he", "hi", "hr", "ht", "hu", "hy", "id", "is", "it", "ja",
  "ka", "kk", "km", "kn", "ko", "la", "lb", "ln", "lo", "lt", "lv", "mg", "mi", "mk", "ml",
  "mn", "mr", "ms", "mt", "my", "ne", "nl", "nn", "no", "oc", "pa", "pl", "ps", "pt",
  "ro", "ru", "sa", "sd", "si", "sk", "sl", "sn", "so", "sq", "sr", "su", "sv", "sw",
  "ta", "te", "tg", "th", "tk", "tr", "tt", "uk", "ur", "uz", "vi", "yi", "yo", "zh", "zh-Hant",
] as const;
type DictationLocale = typeof dictationLocales[number];
const standard = { mode: "plain", tidy: true, autoFormat: false, locale: "en" } as const;
type Settings = { mode: RecordingMode; tidy: boolean; autoFormat: boolean; locale: DictationLocale };
const englishModes = ["plain", "message", "literal", "layout", "email", "command"] as const;
const otherModes = ["plain", "literal"] as const;
const modesFor = (locale: DictationLocale): readonly RecordingMode[] =>
  primarySubtag(locale) === "en" ? englishModes : otherModes;

// Keep legacy keys for the default project. Named projects have no registry
// or active-project pointer to race across tabs. Empty ones leave no record.
export function projectKey(project: string, key: string) {
  return project ? prefix + project + ":" + key : key;
}

export function savedProjects(): string[] {
  try {
    const names = new Set<string>();
    for (let index = 0; index < localStorage.length; index++) {
      const key = localStorage.key(index);
      if (key?.startsWith(prefix)) names.add(key.slice(prefix.length, key.lastIndexOf(":")));
    }
    return [...names].sort();
  } catch { return []; }
}

function decode(raw: string | undefined | null): Settings | null {
  if (raw === null) return standard;
  try {
    const value: unknown = JSON.parse(raw ?? "");
    if (!value || typeof value !== "object" || !("mode" in value) || !("tidy" in value) || !("autoFormat" in value)) return null;
    const { tidy, autoFormat } = value;
    // Never persist a command gesture, a snippet trigger or learning consent.
    const locale = "locale" in value ? dictationLocales.find(item => item === value.locale) : standard.locale;
    if (!locale) return null;
    const mode = modesFor(locale).find(item => item === value.mode);
    if (!mode || mode === "command" || typeof tidy !== "boolean" || typeof autoFormat !== "boolean") return null;
    return { mode, tidy, autoFormat, locale };
  } catch { return null; }
}

export function useWritingSettings() {
  const [project, setProject] = useState("");
  const { raw, write, read } = useLocalSnapshot(projectKey(project, SETTINGS_KEY));
  const saved = decode(raw);
  const defaults = saved ?? standard;
  const [draft, setDraft] = useState({ project, raw, values: defaults, failed: false });
  if (project !== draft.project || raw !== draft.raw) {
    setDraft({ project, raw, values: defaults, failed: false });
  }
  function update(patch: Partial<Settings>) {
    setDraft(prev => {
      const values = { ...prev.values, ...patch };
      if (!modesFor(values.locale).includes(values.mode)) values.mode = "plain";
      return { ...prev, values, failed: false };
    });
  }
  function save(reset = false) {
    const { mode, tidy, autoFormat, locale } = draft.values;
    if (!reset && (!saved || mode === "command")) return;
    try {
      write(reset ? null : JSON.stringify({ mode, tidy, autoFormat: tidy && autoFormat, locale }));
      if (reset) setDraft({ project, raw: null, values: standard, failed: false });
    } catch { setDraft(prev => ({ ...prev, failed: true })); }
  }
  return {
    ...draft.values, project, setProject, update, save,
    modes: modesFor(draft.values.locale), language: primarySubtag(draft.values.locale),
    failed: draft.failed || !saved, invalid: !saved,
    saved: !!saved && typeof raw === "string" && saved.mode === draft.values.mode && saved.locale === draft.values.locale &&
      saved.tidy === draft.values.tidy && saved.autoFormat === draft.values.autoFormat,
    stored: typeof raw === "string",
    current: () => read() === raw,
    consume: () => update({ mode: defaults.mode }),
  };
}
