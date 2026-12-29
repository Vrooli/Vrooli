import type { Tool } from "./ShellTools";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { NoochIcon, type NoochIconName } from "../nooch/icons";
import { useTheme } from "../theme/themeContext";
import type { ThemeChoice } from "../theme/themeContext";
import { NoochMark } from "./NoochMark";

const APPEARANCE: readonly { key: ThemeChoice; icon: NoochIconName }[] = [
  { key: "system", icon: "auto" },
  { key: "light", icon: "sun" },
  { key: "dark", icon: "moon" },
];

/**
 * The Nooch topbar (Web Studio redesign v3): one quiet quick-capture bar on the
 * left and the appearance switch on the right, above every routed page's own
 * title. The capture bar and keyboard shortcut share one dialog.
 */
export function PageTopbar({ open }: { open: (tool: Tool) => void }) {
  const { t } = useTranslation();
  const { choice, setTheme } = useTheme();
  const usesCommand = /\b(Macintosh|iPhone|iPad|iPod)\b/i.test(navigator.userAgent);
  return (
    <div className="topbar">
      <span className="nooch-topbar-brand"><NoochMark /> {t(strings.layout.brand)}</span>
      <button className="cap" onClick={() => open("capture")} data-testid={selectors.layout.quickCapture} aria-keyshortcuts="Control+K Meta+K">
        <span className="plus" aria-hidden="true"><NoochIcon name="plus" size={18} /></span>
        <span className="grow clip">{t(strings.layout.captureHint)}</span>
        <span className="kbd" dir="ltr">{t(usesCommand ? strings.layout.shortcutCommand : strings.layout.shortcutControl)}</span>
      </button>
      <span className="grow" />
      <button className="btn line prep-trigger" onClick={() => open("prep")}><NoochIcon name="timer" size={18} />{t(strings.layout.prepWindow)}</button>
      <button className="ib phone-more" aria-label={t(strings.layout.more)} onClick={() => open("more")}><NoochIcon name="more" /></button>
      <div className="seg icons" role="group" aria-label={t(strings.theme.switcherLabel)}>
        {APPEARANCE.map(({ key, icon }) => (
          <button
            key={key}
            type="button"
            aria-pressed={choice === key}
            className={choice === key ? "on" : ""}
            aria-label={t(strings.theme.choice[key])}
            title={t(strings.theme.choice[key])}
            onClick={() => setTheme(key)}
          >
            <NoochIcon name={icon} size={17} />
          </button>
        ))}
      </div>
    </div>
  );
}
