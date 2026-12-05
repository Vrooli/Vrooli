import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const copy = strings.focusGuidance;
const guidance = {
  countdown: { label: copy.countdown, detail: copy.countdownDetail },
  pomodoro: { label: copy.pomodoro, detail: copy.pomodoroDetail },
  open: { label: copy.open, detail: copy.openDetail },
  untimed: { label: copy.untimed, detail: copy.untimedDetail },
};

export type FocusTimerMode = keyof typeof guidance;

export function FocusStartGuidance({ mobile, mode }: { mobile: boolean; mode: FocusTimerMode }) {
  const { t } = useTranslation();
  const { label, detail } = guidance[mode];

  if (mobile) {
    return (
      <aside className="focus-mobile-guidance" aria-label={t(copy.principles)}>
        <strong>{t(copy.heading)}</strong>
        <p>{t(detail)}</p>
      </aside>
    );
  }

  return (
    <div className="focus-start-guidance" aria-label={t(copy.principles)}>
      <div><strong>{t(label)}</strong><span>{t(detail)}</span></div>
      <div><strong>{t(copy.activeOnly)}</strong><span>{t(copy.pausesExcluded)}</span></div>
      <div><strong>{t(copy.correctable)}</strong><span>{t(copy.reportLater)}</span></div>
    </div>
  );
}
