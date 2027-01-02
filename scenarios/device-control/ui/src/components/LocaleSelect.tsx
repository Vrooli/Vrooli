import { useId, useState } from "react";
import { Languages } from "lucide-react";
import {
  LOCALE_CODES,
  getCurrentLocale,
  getLocaleConfig,
  setLocale,
  useTranslation,
  type Locale,
} from "../i18n";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";

export function LocaleSelect({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
  const description = useId();
  const [choice, setChoice] = useState<{ pending?: Locale; failed?: boolean }>({});
  const { pending, failed } = choice;
  const label = t(strings.pages.settings.localeHeading);
  return (
    <>
      <label className={compact ? "visitor-language" : "setting-row"}>
        {compact ? <Languages size={18} aria-hidden /> : label}
        <select
          value={pending ?? getCurrentLocale()}
          aria-label={label}
          aria-busy={!!pending}
          aria-describedby={failed ? description : undefined}
          onChange={(event) => {
            const code = LOCALE_CODES.find((lng) => lng === event.currentTarget.value);
            if (!code) return;
            const next = { pending: code };
            setChoice(next);
            void setLocale(code).then((applied) => {
              setChoice((current) => (current === next ? { failed: !applied } : current));
            });
          }}
        >
          {LOCALE_CODES.map((code) => (
            <option
              key={code}
              value={code}
              lang={code}
              data-testid={selectors.settingsPage.localeOption({ code })}
            >
              {getLocaleConfig(code).nativeLabel}
            </option>
          ))}
        </select>
      </label>
      {failed && (
        <small id={description} role="alert" className="locale-error">
          {t(strings.common.localeUnavailable)}
        </small>
      )}
    </>
  );
}
