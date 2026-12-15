import { Link } from "react-router-dom";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <PageHeader title={t(strings.notFound.title)} description={t(strings.notFound.description)} />
      <Link to="/" className="inline-flex min-h-11 items-center rounded-control border border-app-border bg-app-surface px-4 py-2 text-sm text-app-foreground hover:bg-app-surface-muted">
        {t(strings.notFound.backToOverview)}
      </Link>
    </div>
  );
}
