import { strings } from "../../consts/strings";
import { Plus } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";

import { Field } from "./JobFields";
import { type JobPreparation } from "./useJobPreparation";
export function EvidenceBank({ jobs }: { jobs: JobPreparation }) {
  const {
    t,
    facts,
    working,
    factLabel,
    setFactLabel,
    factContent,
    setFactContent,
    factSource,
    setFactSource,
    addFact,
  } = jobs;
  return (
    <section className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(18rem,.8fr)]">
      <div>
        <h2 className="text-xl font-semibold">
          {t(strings.jobsDesk.evidenceBank)}
        </h2>
        <p className="mb-4 text-sm text-app-muted-foreground">
          {t(
            strings.jobsDesk.saveExactExperienceOutcomesAndSkillsOnceResumeAnd,
          )}
        </p>
        {facts.length === 0 ? (
          <Card>
            <CardContent className="py-8 text-center">
              <h3 className="font-medium">
                {t(strings.jobsDesk.startWithAFewStrongFacts)}
              </h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {t(
                  strings.jobsDesk
                    .useSpecificWordingYouCanStandBehindTheHostileRevi,
                )}
              </p>
            </CardContent>
          </Card>
        ) : (
          <ul className="flex flex-col gap-3">
            {facts.map((fact) => (
              <li key={fact.id} className="min-w-0 [overflow-wrap:anywhere]">
                <Card>
                  <CardContent className="p-4">
                    <p className="font-semibold">{fact.label}</p>
                    <p className="mt-1 whitespace-pre-wrap text-sm leading-6">
                      {fact.content}
                    </p>
                    {fact.source && (
                      <p className="mt-2 text-xs text-app-muted-foreground">
                        {fact.source}
                      </p>
                    )}
                  </CardContent>
                </Card>
              </li>
            ))}
          </ul>
        )}
      </div>
      <Card className="h-fit">
        <CardHeader>
          <CardTitle className="text-lg">
            {t(strings.jobsDesk.addAFact)}
          </CardTitle>
          <CardDescription>
            {t(strings.jobsDesk.oneAccomplishmentSkillOrCredentialPerRecord)}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <Field
            label={t(strings.jobsDesk.shortLabel)}
            value={factLabel}
            onChange={setFactLabel}
            placeholder={t(strings.jobsDesk.reducedOnboardingTime)}
          />
          <label
            htmlFor="evidence-content"
            className="flex flex-col gap-1 text-sm"
          >
            {t(strings.jobsDesk.evidenceAndExactDetails)}
            <RclTextarea
              id="evidence-content"
              className="min-h-36 rounded-control border border-app-border bg-app-surface p-3 text-base"
              value={factContent}
              onChange={(event) => setFactContent(event.target.value)}
              placeholder={t(
                strings.jobsDesk.whatHappenedIncludeOnlyDetailsYouCanVerify,
              )}
            />
          </label>
          <Field
            label={t(strings.jobsDesk.factSource)}
            value={factSource}
            onChange={setFactSource}
            placeholder={t(strings.jobsDesk.exampleSource)}
          />
          <Button
            disabled={working || !factLabel.trim() || !factContent.trim()}
            onClick={() => void addFact()}
          >
            <Plus className="mr-2 h-4 w-4" />
            {t(strings.jobsDesk.saveFact)}
          </Button>
        </CardContent>
      </Card>
    </section>
  );
}
