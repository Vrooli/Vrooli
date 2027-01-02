import { useMemo } from "react";
import { usePreferences } from "../app/preferences";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function usePresentationOptions() {
  const { t } = useTranslation();
  const { agentMotion, reduceMotion } = usePreferences();
  const { label, agent } = strings.presentation;
  return useMemo(() => ({
    mode: agentMotion,
    reducedMotion: reduceMotion,
    actor: t(agent),
    labels: {
      click: t(label.click),
      tap: t(label.tap),
      swipe: t(label.swipe),
      drag: t(label.drag),
      focus: t(label.focus),
      scroll: t(label.scroll),
      typing: t(label.typing),
      key: t(label.key),
      navigate: t(label.navigate),
    },
  }), [agent, agentMotion, label, reduceMotion, t]);
}
