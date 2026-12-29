import { strings } from "../consts/strings";
import { UserRoundCheck } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../consts/selectors";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

import { OpeningInbox } from "../features/jobs/OpeningInbox";
import { EvidenceBank } from "../features/jobs/EvidenceBank";
import { ResumeVersions } from "../features/jobs/ResumeVersions";
import { CoverLetters } from "../features/jobs/CoverLetters";
import { Summary } from "../features/jobs/JobFields";
import { useJobPreparation } from "../features/jobs/useJobPreparation";
export function JobReadinessPage() {
  const jobs = useJobPreparation();
  const {
    t,
    stages,
    stage,
    setStage,
    openings,
    facts,
    resumes,
    letters,
    loading,
    error,
    retryAction,
    notice,
  } = jobs;
  return (
    <main
      data-testid={selectors.pages.jobs}
      className="mx-auto flex w-full max-w-5xl flex-col gap-5 px-1 pb-24"
      aria-labelledby="jobs-heading"
    >
      <header className="rounded-2xl border border-app-border bg-app-surface p-5 sm:p-7">
        <p className="text-xs font-semibold uppercase tracking-[0.16em] text-app-primary">
          {t(strings.jobsDesk.privateJobPreparation)}
        </p>
        <h1
          id="jobs-heading"
          data-testid={selectors.studio.jobsHeading}
          className="mt-2 text-2xl font-semibold sm:text-3xl"
        >
          {t(strings.jobsDesk.moveYourJobSearchForward)}
        </h1>
        <p className="mt-2 max-w-2xl text-sm leading-6 text-app-muted-foreground">
          {t(
            strings.jobsDesk.collectPromisingRolesKeepYourExperienceGroundedIn,
          )}
        </p>
        <div className="mt-5 grid grid-cols-3 gap-2 text-center sm:max-w-xl">
          <Summary
            value={openings.length}
            label={t(strings.jobsDesk.openings)}
          />
          <Summary
            value={facts.length}
            label={t(strings.jobsDesk.verifiedFacts)}
          />
          <Summary
            value={resumes.length + letters.length}
            label={t(strings.jobsDesk.drafts)}
          />
        </div>
      </header>

      <nav
        aria-label={t(strings.jobsDesk.jobPreparationSteps)}
        className="sticky top-0 z-10 -mx-1 flex gap-2 overflow-x-auto bg-app-background/95 px-1 py-2 backdrop-blur"
      >
        {stages.map((item) => (
          <RclButton
            key={item.id}
            type="button"
            aria-current={stage === item.id ? "step" : undefined}
            onClick={() => setStage(item.id)}
            className={`min-h-11 shrink-0 rounded-full border px-4 text-sm font-medium ${stage === item.id ? "border-app-primary bg-app-primary text-app-primary-foreground" : "border-app-border bg-app-surface text-app-foreground"}`}
          >
            {item.label}
            <span className="ml-2 opacity-75">
              {item.id === "openings"
                ? openings.length
                : item.id === "facts"
                  ? facts.length
                  : item.id === "resumes"
                    ? resumes.length
                    : letters.length}
            </span>
          </RclButton>
        ))}
      </nav>

      {error && (
        <div
          role="alert"
          className="rounded-xl border border-app-danger bg-app-surface p-4 text-sm"
        >
          <p>{error}</p>
          <Button className="mt-3" onClick={retryAction}>
            {t(strings.jobsDesk.retry)}
          </Button>
        </div>
      )}
      {notice && (
        <p
          role="status"
          className="rounded-xl border border-app-border bg-app-surface p-3 text-sm"
        >
          {notice}
        </p>
      )}
      {loading ? (
        <p role="status" className="py-8 text-center text-app-muted-foreground">
          {t(strings.jobsDesk.loadingYourSavedJobPreparation)}
        </p>
      ) : (
        <>
          {stage === "openings" && <OpeningInbox jobs={jobs} />}

          {stage === "facts" && <EvidenceBank jobs={jobs} />}

          {stage === "resumes" && <ResumeVersions jobs={jobs} />}

          {stage === "letters" && <CoverLetters jobs={jobs} />}
        </>
      )}

      <footer className="flex items-start gap-3 rounded-xl border border-app-border p-4 text-sm">
        <UserRoundCheck className="mt-0.5 h-5 w-5 shrink-0 text-app-primary" />
        <p>
          <strong>{t(strings.jobsDesk.youStayInControl)}</strong>{" "}
          {t(
            strings.jobsDesk.jobDiscoveryCanBePreparedAndDraftsCanBeReviewedHe,
          )}
        </p>
      </footer>
    </main>
  );
}
