import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { resolveApplication } from "../../api/applications";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { saveVoicePreference, voicePreference } from "./preferences";

export function VoiceSettings() {
  const { t } = useTranslation();
  const [value, setValue] = useState(voicePreference);
  const [failed, setFailed] = useState(false);
  const [config, setConfig] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    void resolveApplication("audio-tools", controller.signal, "direct", "auto").then(({ url }) => {
      if (!controller.signal.aborted) setConfig(new URL("configuration", url).href);
    }).catch(() => { /* The preference also works while Audio Tools is offline. */ });
    return () => controller.abort();
  }, []);
  const labels = strings.pages.settings;
  return <section className="flex flex-col gap-2" aria-labelledby="voice-settings">
    <h3 id="voice-settings" className="text-sm font-semibold uppercase text-app-muted-foreground">{t(labels.voiceHeading)}</h3>
    <div role="radiogroup" aria-labelledby="voice-settings" className="flex flex-wrap gap-2">
      {(["stream", "batch", "text"] as const).map(option =>
        <Button key={option} type="button" role="radio" aria-checked={option === value}
          variant={value === option ? "primary" : "outline"} onClick={() => {
            const saved = saveVoicePreference(option);
            setFailed(!saved);
            if (saved) setValue(option);
          }}>{t(labels[option])}</Button>)}
    </div>
    <p className="text-sm text-app-muted-foreground">{t(labels.voiceHelp)}</p>
    {failed && <p role="alert">{t(labels.saveFailed)}</p>}
    {config && <a href={config} target="_blank" rel="noopener noreferrer" className="underline">{t(labels.voiceProviders)}</a>}
  </section>;
}
