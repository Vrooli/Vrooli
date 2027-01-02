import { PacketCheck } from "./PacketCheck";
import { strings } from "../../consts/strings";
import { ApplicationLinks } from "../material/ApplicationLinks";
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

import { Field, FactPicker } from "./JobFields";
import { type JobPreparation } from "./useJobPreparation";
export function CoverLetters({ jobs }: { jobs: JobPreparation }) {
  const {
    t,
    openings,
    facts,
    letters,
    working,
    letterTitle,
    setLetterTitle,
    letterContent,
    setLetterContent,
    selectedOpening,
    setSelectedOpening,
    selectedFacts,
    setSelectedFacts,
    currentOpening,
    addLetter,
  } = jobs;
  return (
    <section className="grid gap-4 lg:grid-cols-[minmax(18rem,.8fr)_minmax(0,1.2fr)]">
      <Card className="h-fit">
        <CardHeader>
          <CardTitle className="text-lg">
            {t(strings.jobsDesk.practiceATailoredLetter)}
          </CardTitle>
          <CardDescription>
            {t(
              strings.jobsDesk
                .writeToTheRoleAndCompanyEveryPersonalClaimCanPoin,
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <label
            htmlFor="letter-opening"
            className="flex flex-col gap-1 text-sm"
          >
            {t(strings.jobsDesk.targetOpening)}
            <RclSelect
              id="letter-opening"
              options={[
                {
                  value: "",
                  label: t(strings.jobsDesk.chooseAnOpening),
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
            label={t(strings.jobsDesk.draftName)}
            value={letterTitle}
            onChange={setLetterTitle}
            placeholder={t(strings.jobsDesk.shortNoteForCompany)}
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
          <div className="rounded-xl bg-app-muted/40 p-3 text-sm">
            <p className="font-semibold">
              {t(strings.jobsDesk.aClearCoverLetterAnswersThreeThings)}
            </p>
            <ol className="mt-2 list-decimal space-y-1 pl-5 text-app-muted-foreground">
              <li>
                {t(strings.jobsDesk.whichPartOfThisRoleFitsYourExperience)}
              </li>
              <li>
                {t(strings.jobsDesk.whatSpecificEvidencedResultShowsThatFit)}
              </li>
              <li>{t(strings.jobsDesk.whyAreYouInterestedInThisTeamOrWork)}</li>
            </ol>
            <Button
              className="mt-3"
              variant="outline"
              disabled={!currentOpening}
              onClick={() =>
                setLetterContent(
                  `Dear ${currentOpening?.company || t(strings.jobsDesk.hiringTeam)} team,\n\nI am interested in the ${currentOpening?.title || "role"} because [connect one role requirement to your experience].\n\nFor example, [describe one result using a fact from your evidence bank].\n\nI would welcome a conversation about how I could contribute to [specific team goal or responsibility].\n\nRegards,\n[Your name]`,
                )
              }
            >
              {t(strings.jobsDesk.insertGuidedOutline)}
            </Button>
          </div>
          <label htmlFor="letter-draft" className="flex flex-col gap-1 text-sm">
            {t(strings.jobsDesk.letterDraft)}
            <RclTextarea
              id="letter-draft"
              className="min-h-64 rounded-control border border-app-border bg-app-surface p-3 text-base"
              value={letterContent}
              onChange={(event) => setLetterContent(event.target.value)}
              placeholder={t(
                strings.jobsDesk
                  .chooseAnOpeningThenUseTheGuidedOutlineOrWriteACon,
              )}
            />
          </label>
          <Button
            disabled={
              working ||
              !selectedOpening ||
              !letterTitle.trim() ||
              !letterContent.trim()
            }
            onClick={() => void addLetter()}
          >
            {t(strings.jobsDesk.saveLetter)}
          </Button>
          <p className="text-xs text-app-muted-foreground">
            {t(strings.jobsDesk.thisIsAPrivatePracticeDraftNoApplicationIsSent)}
          </p>
        </CardContent>
      </Card>
      <div className="flex flex-col gap-3">
        <div>
          <h2 className="text-xl font-semibold">
            {t(strings.jobsDesk.savedLetters)}
          </h2>
          <p className="text-sm text-app-muted-foreground">
            {t(
              strings.jobsDesk
                .keepADistinctEvidenceLinkedDraftForEachOpportunit,
            )}
          </p>
        </div>
        {letters.length === 0 ? (
          <Card>
            <CardContent className="py-8 text-center">
              <h3 className="font-medium">
                {t(strings.jobsDesk.noCoverLettersYet)}
              </h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {t(
                  strings.jobsDesk
                    .prepareAndSaveAShortTargetedDraftAfterChoosingAnO,
                )}
              </p>
            </CardContent>
          </Card>
        ) : (
          letters.map((letter) => (
            <Card key={letter.id}>
              <CardHeader>
                <CardTitle className="text-lg">{letter.title}</CardTitle>
                <CardDescription>
                  {openings.find((opening) => opening.id === letter.opening_id)
                    ?.title || t(strings.jobsDesk.tailoredDraft)}
                </CardDescription>
              </CardHeader>
              <CardContent>
                <p className="whitespace-pre-wrap text-sm leading-6">
                  {letter.content}
                </p>
                <PacketCheck letter={letter} resumes={jobs.resumes} />
                <ApplicationLinks id={letter.id} draft="cover-letter" />
                <p className="mt-3 text-xs text-app-muted-foreground">
                  {t(strings.jobsDesk.evidenceAttached)}{" "}
                  {letter.fact_ids?.length ?? 0}
                </p>
              </CardContent>
            </Card>
          ))
        )}
      </div>
    </section>
  );
}
