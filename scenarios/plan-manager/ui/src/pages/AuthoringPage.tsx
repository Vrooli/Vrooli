import { useLocation } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { AuthoringWizard } from "../features/authoring/AuthoringWizard";
import { useTranslation } from "../i18n";

// Accept one encodeURIComponent value. Reject malformed UTF-8 and extra fields.
function suggestedTitle(hash: string): string {
  const prefix = "#title=";
  if (!hash.startsWith(prefix)) return "";
  const encoded = hash.slice(prefix.length);
  if (encoded.length > 180 * 12 || /[^A-Za-z0-9_.!~*'()%-]/.test(encoded)) return "";
  try {
    const title = decodeURIComponent(encoded);
    if (/[<>\p{Cc}\p{Bidi_Control}\p{Zl}\p{Zp}]/u.test(title) || [...title].length > 180) return "";
    return title.trim();
  } catch {
    return "";
  }
}

/** Authoring wizard page. */
export function AuthoringPage() {
  const { hash } = useLocation();
  const { t } = useTranslation();
  return (
    <section
      data-testid={selectors.pages.authoring}
      aria-labelledby="authoring-heading"
      className="flex flex-col gap-4"
    >
      <header className="flex flex-col gap-1">
        <h2 id="authoring-heading" className="text-2xl font-semibold">
          {t(strings.pages.authoring.title)}
        </h2>
        <p className="text-app-muted-foreground">{t(strings.pages.authoring.description)}</p>
      </header>
      <AuthoringWizard initialTitle={suggestedTitle(hash)} />
    </section>
  );
}
