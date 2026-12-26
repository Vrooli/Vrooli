import { useId } from "react";
import { AgentCursorSetting } from "./AgentCursorSetting";
import { usePreferences, updatePreferences } from "../app/preferences";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function CursorSetting({ className = "field" }: { className?: string }) {
  const { t } = useTranslation();
  const preferences = usePreferences();
  const hint = useId();
  return (
    <>
      <label className={className}>
        {t(strings.settings.cursor)}
        <select
          aria-describedby={hint}
          value={preferences.cursor}
          onChange={(event) => {
            const cursor = event.target.value;
            if (cursor === "ring" || cursor === "pointer" || cursor === "hidden")
              updatePreferences({ cursor });
          }}
        >
          {(["ring", "pointer", "hidden"] as const).map((cursor) => (
            <option key={cursor} value={cursor}>
              {t(strings.settings[cursor])}
            </option>
          ))}
        </select>
      </label>
      <small id={hint}>{t(strings.settings.cursorHint)}</small>
      <AgentCursorSetting className={className} />
    </>
  );
}
