import { useTranslation } from "../../i18n";

// Two non-empty lines are a review prompt, not a platform's measured fold.
function socialOpening(text: string): string {
  return text
    .split(/\r?\n/)
    .filter((line) => line.trim())
    .slice(0, 2)
    .join("\n");
}

export function SocialOpeningReview({ text }: { text: string }) {
  const { t } = useTranslation();
  return (
    <details className="rounded-lg border border-border p-3 text-sm">
      <summary className="cursor-pointer font-medium">
        {t("contextReview.title")}
      </summary>
      <p className="mt-2 text-muted-foreground">
        {t("contextReview.limitation")}
      </p>
      <div
        className="my-3 whitespace-pre-wrap break-words rounded-lg bg-muted/40 p-3"
        aria-label={t("contextReview.opening")}
      >
        {socialOpening(text)}
      </div>
      <p>{t("contextReview.prompt")}</p>
      <ul className="list-disc pl-5">
        <li>{t("contextReview.subject")}</li>
        <li>{t("contextReview.references")}</li>
        <li>{t("contextReview.payoff")}</li>
      </ul>
    </details>
  );
}
