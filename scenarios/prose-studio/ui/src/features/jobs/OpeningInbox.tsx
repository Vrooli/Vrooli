import { strings } from "../../consts/strings";
import { ApplicationLinks } from "../material/ApplicationLinks";
import { ExternalLink, Plus, Search } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import { jobsApi } from "../../api/jobs";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

import { Field, SearchOutcome } from "./JobFields";
import { type JobPreparation } from "./useJobPreparation";
export function OpeningInbox({ jobs }: { jobs: JobPreparation }) {
  const {
    t,
    setStage,
    openings,
    searchResults,
    searchQuery,
    setSearchQuery,
    working,
    jobTitle,
    setJobTitle,
    company,
    setCompany,
    url,
    setUrl,
    postedOn,
    setPostedOn,
    description,
    setDescription,
    category,
    setCategory,
    selectedOpening,
    setSelectedOpening,
    withWork,
    addOpening,
    discover,
    saveFoundOpening,
  } = jobs;
  return (
    <section
      className="grid gap-4 lg:grid-cols-[minmax(0,1.15fr)_minmax(18rem,.85fr)]"
      aria-label={t(strings.jobsDesk.openingInbox)}
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-col items-start justify-between gap-3 sm:flex-row sm:items-center">
          <div>
            <h2 className="text-xl font-semibold">
              {t(strings.jobsDesk.openingInbox)}
            </h2>
            <p className="text-sm text-app-muted-foreground">
              {t(
                strings.jobsDesk
                  .keepTheSourceAndRoleDetailsWithEveryOpportunity,
              )}
            </p>
          </div>
          <Button className="shrink-0" disabled={working} onClick={() => void discover()}>
            <Search className="mr-2 h-4 w-4" />
            {t(strings.jobsDesk.findRoles)}
          </Button>
        </div>
        {searchResults.map((result, index) => (
          <SearchOutcome
            key={`${result.source}-${index}`}
            result={result}
            onSave={(opening) => void saveFoundOpening(opening, result.source)}
            working={working}
          />
        ))}
        {openings.length === 0 ? (
          <Card>
            <CardContent className="py-8 text-center">
              <h3 className="font-medium">
                {t(strings.jobsDesk.yourInboxIsReady)}
              </h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                {t(
                  strings.jobsDesk
                    .saveARoleYouFindOrRunTheConfiguredSearchSourcesSe,
                )}
              </p>
            </CardContent>
          </Card>
        ) : (
          openings.map((opening) => (
            <Card
              key={opening.id}
              className={
                selectedOpening === opening.id ? "border-app-primary" : ""
              }
            >
              <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-start sm:justify-between">
                <div className="min-w-0">
                  <p className="text-xs uppercase tracking-wide text-app-muted-foreground">
                    {opening.company}
                    {opening.location ? ` · ${opening.location}` : ""}
                    {opening.source ? ` · via ${opening.source}` : ""}
                  </p>
                  <h3 className="mt-1 text-lg font-semibold">
                    {opening.title}
                  </h3>
                  <p className="mt-2 text-sm leading-5 text-app-muted-foreground">
                    {opening.description ||
                      t(strings.jobsDesk.noRoleDescriptionSavedYet)}
                  </p>
                  <ApplicationLinks id={opening.id} />
                  <div className="mt-3 flex flex-wrap items-center gap-2">
                    <label
                      htmlFor={"category-" + opening.id}
                      className="flex min-h-11 items-center gap-2 text-xs text-app-muted-foreground"
                    >
                      {t(strings.jobsDesk.category)}
                      <RclSelect
                        id={"category-" + opening.id}
                        options={[
                          ...[
                            "Needs review",
                            "Engineering",
                            "Product",
                            "Design",
                            "Leadership",
                            "Operations",
                            "Other",
                          ].map((value) => ({
                            value: value,
                            label: value,
                          })),
                        ]}
                        aria-label={`Categorize ${opening.title} at ${opening.company}`}
                        className="min-h-10 rounded-full border border-app-border bg-app-surface px-3 text-xs text-app-foreground"
                        value={opening.category || "Needs review"}
                        onValueChange={(selectedValue) =>
                          void withWork(async () => {
                            await jobsApi.updateOpening(opening.id, {
                              category: selectedValue,
                            });
                          }, t(strings.jobsDesk.openingCategoryUpdated))
                        }
                      ></RclSelect>
                    </label>
                    <span className="rounded-full bg-app-muted px-3 py-1 text-xs">
                      {opening.status || "saved"}
                    </span>
                    {opening.url && (
                      <a
                        className="inline-flex min-h-9 items-center gap-1 text-xs text-app-primary underline"
                        href={opening.url}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {t(strings.jobsDesk.viewSource)}{" "}
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                  </div>
                </div>
                <Button
                  className="shrink-0"
                  onClick={() => {
                    setSelectedOpening(opening.id);
                    setStage("resumes");
                  }}
                  aria-label={`Prepare for ${opening.title} at ${opening.company}`}
                >
                  {t(strings.jobsDesk.prepare)}
                </Button>
              </CardContent>
            </Card>
          ))
        )}
      </div>
      <div className="flex flex-col gap-4">
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">
              {t(strings.jobsDesk.saveAnOpening)}
            </CardTitle>
            <CardDescription>
              {t(
                strings.jobsDesk
                  .pasteAJobLinkAndTheDescriptionYouCanReviewItOnYou,
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <Field
              label={t(strings.jobsDesk.roleTitle)}
              value={jobTitle}
              onChange={setJobTitle}
              placeholder={t(strings.jobsDesk.productDesigner)}
            />
            <Field
              label={t(strings.jobsDesk.company)}
              value={company}
              onChange={setCompany}
              placeholder={t(strings.jobsDesk.companyName)}
            />
            <Field
              label={t(strings.jobsDesk.sourceLink)}
              value={url}
              onChange={setUrl}
              placeholder={t(strings.jobsDesk.https)}
              type="url"
            />
            <Field
              label={t(strings.jobsDesk.postedOn)}
              value={postedOn}
              onChange={setPostedOn}
              type="date"
            />
            <label
              htmlFor="role-description"
              className="flex flex-col gap-1 text-sm"
            >
              {t(strings.jobsDesk.roleDescription)}
              <RclTextarea
                id="role-description"
                className="min-h-28 rounded-control border border-app-border bg-app-surface p-3 text-base"
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                placeholder={t(
                  strings.jobsDesk.pasteTheRequirementsAndResponsibilities,
                )}
              />
            </label>
            <Field
              label={t(strings.jobsDesk.categoryOptional)}
              value={category}
              onChange={setCategory}
              placeholder={t(strings.jobsDesk.productEngineeringLeadership)}
            />
            <Button
              disabled={working || !jobTitle.trim() || !company.trim()}
              onClick={() => void addOpening()}
            >
              <Plus className="mr-2 h-4 w-4" />
              {t(strings.jobsDesk.saveOpening)}
            </Button>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">
              {t(strings.jobsDesk.findPromisingRoles)}
            </CardTitle>
            <CardDescription>
              {t(
                strings.jobsDesk
                  .searchRemoteOKListingsAndOpenMatchingSearchesInLi,
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <Field
              label={t(strings.jobsDesk.roleSkillsOrLocation)}
              value={searchQuery}
              onChange={setSearchQuery}
              placeholder={t(strings.jobsDesk.eGProductLeadershipRemote)}
            />
            <Button
              variant="outline"
              disabled={working || !searchQuery.trim()}
              onClick={() => void discover()}
            >
              <Search className="mr-2 h-4 w-4" />
              {t(strings.jobsDesk.runSearches)}
            </Button>
            <p className="text-xs text-app-muted-foreground">
              {t(
                strings.jobsDesk
                  .onSearchTheseKeywordsAreSentToRemoteOKYourResumeA,
              )}
            </p>
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
