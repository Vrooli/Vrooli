import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation } from "../i18n";
import { useTheme, type ThemeChoice } from "../theme/ThemeProvider";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

const THEME_CHOICES: readonly ThemeChoice[] = ["light", "dark", "system"];
const THEME_LABEL_KEYS = {
  light: strings.theme.choice.light,
  dark: strings.theme.choice.dark,
  system: strings.theme.choice.system,
};

export function ShellControls() {
  const { t } = useTranslation();
  const currentLocale = getCurrentLocale();
  const { choice, setTheme } = useTheme();

  return (
      <div className="flex flex-wrap items-center gap-3">
        <div
          role="group"
          aria-label={t(strings.locale.switcherLabel)}
          data-testid={selectors.locale.switcher}
          className="flex items-center gap-1 rounded-control border border-app-border bg-app-surface-muted p-1 text-xs"
        >
          {SUPPORTED_LOCALES.map((lng) => (
            <RclButton
              key={lng}
              type="button"
              data-testid={selectors.locale.toggle({ code: lng })}
              onClick={() => void setLocale(lng)}
              aria-pressed={currentLocale === lng}
              className={
                currentLocale === lng
                  ? "rounded-control bg-app-primary px-2 py-1 font-medium text-app-primary-foreground"
                  : "rounded-control px-2 py-1 text-app-muted-foreground hover:text-app-foreground"
              }
            >
              {getLocaleConfig(lng).nativeLabel}
            </RclButton>
          ))}
        </div>
        <label
          data-testid={selectors.theme.switcher}
          className="flex items-center gap-2 text-xs text-app-muted-foreground"
        >
          <span className="sr-only">{t(strings.theme.switcherLabel)}</span>
          <RclSelect options={[...THEME_CHOICES.map((c) => ({ value: String(c), label: String(t(THEME_LABEL_KEYS[c])) }))]}
            value={choice}
            onValueChange={(selectedValue) => setTheme(selectedValue as ThemeChoice)}
            data-testid={selectors.theme.select}
            aria-label={t(strings.theme.switcherLabel)}
            className="rounded-control border border-app-border bg-app-surface px-2 py-1 text-app-foreground"
          ></RclSelect>
        </label>
      </div>
  );
}
