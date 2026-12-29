import { strings } from "../../consts/strings";
import { ApplicationLinks } from "../material/ApplicationLinks";
import { ShieldAlert } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

import { Field, FactPicker, FindingList } from "./JobFields";
import { type JobPreparation, BASELINE_RESUME } from "./useJobPreparation";
export function ResumeVersions({ jobs }: { jobs: JobPreparation }) {
  const {
    t,
    openings,
    facts,
    resumes,
    working,
    resumeTitle,
    setResumeTitle,
    resumeContent,
    setResumeContent,
    selectedOpening,
    setSelectedOpening,
    selectedFacts,
    setSelectedFacts,
    currentOpening,
    isBaselineResume,
    addResume,
    review,
  } = jobs;
  return (
    <section className="grid gap-4 lg:grid-cols-[minmax(18rem,.8fr)_minmax(0,1.2fr)]">
      <div className="flex flex-col gap-4">
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">
              {t(strings.jobsDesk.buildAResumeVersion)}
            </CardTitle>
            <CardDescription>
              {t(
                strings.jobsDesk
                  .saveTheCurrentVersionAsABaselineOrChooseARoleAtta,
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <label
              htmlFor="resume-opening"
              className="flex flex-col gap-1 text-sm"
            >
              {t(strings.jobsDesk.targetOpening)}
              <RclSelect
                id="resume-opening"
                options={[
                  {
                    value: "",
                    label: t(strings.jobsDesk.chooseAnOpening),
                  },
                  {
                    value: BASELINE_RESUME,
                    label: t(strings.jobsDesk.currentResumeBaseline),
                  },
                  ...openings.map((opening) => ({
                    value: opening.id,
                    label: opening.title + "·" + opening.company,
                  })),
                ]}
                className="min-h-11 rounded-control border border-app-border bg-app-surface px-3"
                value={selectedOpening}
                onValueChange={(selectedValue) =>
                  setSelectedOpening(selectedValue)
                }
              ></RclSelect>
            </label>
            <Field
              label={t(strings.jobsDesk.versionName)}
              value={resumeTitle}
              onChange={setResumeTitle}
              placeholder={
                isBaselineResume
                  ? t(strings.jobsDesk.currentResume)
                  : currentOpening
                    ? `${currentOpening.title} version`
                    : t(strings.jobsDesk.roleSpecificVersion)
              }
            />
            <FactPicker
              facts={facts}
              selected={selectedFacts}
              onToggle={(toggle) =>
                setSelectedFacts((current) =>
                  current.includes(toggle)
                    ? current.filter((id) => id !== toggle)
                    : [...current, toggle],
                )
              }
            />
            <label
              htmlFor="resume-draft"
              className="flex flex-col gap-1 text-sm"
            >
              {t(strings.jobsDesk.resumeDraft)}
              <RclTextarea
                id="resume-draft"
                className="min-h-64 rounded-control border border-app-border bg-app-surface p-3 text-base"
                value={resumeContent}
                onChange={(event) => setResumeContent(event.target.value)}
                placeholder={t(
                  strings.jobsDesk
                    .pasteOrWriteYourRoleSpecificResumeKeepFactualClai,
                )}
              />
            </label>
            <Button
              disabled={
                working ||
                !selectedOpening ||
                !resumeTitle.trim() ||
                !resumeContent.trim()
              }
              onClick={() => void addResume()}
            >
              {t(strings.jobsDesk.saveVersion)}
            </Button>
            {!selectedFacts.length && (
              <p className="text-xs text-app-muted-foreground">
                {t(
                  strings.jobsDesk
                    .noFactsSelectedAHostileReviewMayFlagClaimsThatLac,
                )}
              </p>
            )}
          </CardContent>
        </Card>
      </div>
      <div className="flex flex-col gap-3">
        <div>
          <h2 className="text-xl font-semibold">
            {t(strings.jobsDesk.savedVersions)}
          </h2>
          <p className="text-sm text-app-muted-foreground">
            {t(
              strings.jobsDesk
                .reviewFindingsChallengeUnsupportedClaimsMissingEv,
            )}
          </p>
        </div>
        {resumes.length === 0 ? (
          <Card>
            <CardContent className="py-8 text-center">
              <h3 className="font-medium">
                {t(strings.jobsDesk.noResumeVersionsYet)}
              </h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {t(
                  strings.jobsDesk
                    .saveYourCurrentResumeAsABaselineThenCreateFocused,
                )}
              </p>
            </CardContent>
          </Card>
        ) : (
          resumes.map((resume) => (
            <Card key={resume.id}>
              <CardHeader>
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <CardTitle className="text-lg">{resume.title}</CardTitle>
                    <CardDescription>
                      {openings.find(
                        (opening) => opening.id === resume.opening_id,
                      )?.title ||
                        (resume.opening_id
                          ? t(strings.jobsDesk.roleSpecificDraft)
                          : t(strings.jobsDesk.currentResumeBaselineLabel))}
                    </CardDescription>
                  </div>
                  <Button
                    variant="outline"
                    disabled={working}
                    onClick={() => void review(resume)}
                  >
                    <ShieldAlert className="mr-2 h-4 w-4" />
                    {t(strings.jobsDesk.hostileReview)}
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                <p className="whitespace-pre-wrap text-sm leading-6">
                  {resume.content}
                </p>
                <ApplicationLinks id={resume.id} draft="resume" />
                <FindingList findings={resume.review_findings ?? []} />
              </CardContent>
            </Card>
          ))
        )}
      </div>
    </section>
  );
}
