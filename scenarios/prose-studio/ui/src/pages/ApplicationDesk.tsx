import { Link, useLoaderData, useNavigate } from "react-router-dom";
import type { Application } from "../features/material/application";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { WritingStudioPage } from "./WritingStudioPage";

export function ApplicationDesk() {
  const application = useLoaderData<Application>();
  const navigate = useNavigate();
  return (
    <WritingStudioPage
      application={application}
      onNewPage={() => { void navigate("/classic", { replace: true }); }}
    />
  );
}

export function ApplicationUnavailable() {
  const { t } = useTranslation();
  return (
    <main className="mx-auto grid max-w-xl gap-4 p-6">
      <p role="alert">{t(strings.workspace.applicationUnavailable)}</p>
      <Link className="inline-flex min-h-11 items-center underline" to="/jobs">
        {t(strings.workspace.jobReadiness)}
      </Link>
    </main>
  );
}
