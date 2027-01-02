import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  jobsApi,
  type CoverLetter,
  type Fact,
  type Opening,
  type ResumeVariant,
  type SearchResult,
} from "../../api/jobs";

type Stage = "openings" | "facts" | "resumes" | "letters";
export const BASELINE_RESUME = "__current_resume__";

export function useJobPreparation() {
  const { t } = useTranslation();

  const stages: Array<{ id: Stage; label: string }> = [
    { id: "openings", label: t(strings.jobsDesk.openingsLabel) },
    { id: "facts", label: t(strings.jobsDesk.evidenceBank) },
    { id: "resumes", label: t(strings.jobsDesk.resumeVersions) },
    { id: "letters", label: t(strings.jobsDesk.coverLetters) },
  ];
  const [stage, setStage] = useState<Stage>("openings");
  const [openings, setOpenings] = useState<Opening[]>([]);
  const [facts, setFacts] = useState<Fact[]>([]);
  const [resumes, setResumes] = useState<ResumeVariant[]>([]);
  const [letters, setLetters] = useState<CoverLetter[]>([]);
  const [searchResults, setSearchResults] = useState<SearchResult[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [retryAction, setRetryAction] = useState<() => void>(
    () => () => undefined,
  );
  const [notice, setNotice] = useState("");
  const [jobTitle, setJobTitle] = useState("");
  const [company, setCompany] = useState("");
  const [postedOn, setPostedOn] = useState("");
  const [url, setUrl] = useState("");
  const [description, setDescription] = useState("");
  const [category, setCategory] = useState("");
  const [factLabel, setFactLabel] = useState("");
  const [factSource, setFactSource] = useState("");
  const [factContent, setFactContent] = useState("");
  const [resumeTitle, setResumeTitle] = useState("");
  const [resumeContent, setResumeContent] = useState("");
  const [letterTitle, setLetterTitle] = useState("");
  const [letterContent, setLetterContent] = useState("");
  const [selectedOpening, setSelectedOpening] = useState("");
  const [selectedFacts, setSelectedFacts] = useState<string[]>([]);

  const refresh = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [openingData, factData, resumeData, letterData] = await Promise.all(
        [
          jobsApi.openings(),
          jobsApi.facts(),
          jobsApi.resumes(),
          jobsApi.letters(),
        ],
      );
      setOpenings(openingData.openings);
      setFacts(factData.facts);
      setResumes(resumeData.resumes);
      setLetters(letterData.cover_letters);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : t(strings.jobsDesk.couldNotLoadJobReadinessWorkspace),
      );
      setRetryAction(() => () => {
        void refresh();
      });
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);
  useEffect(() => {
    if (!selectedOpening && openings.length)
      setSelectedOpening(openings[0]?.id ?? "");
  }, [openings, selectedOpening]);

  const currentOpening = useMemo(
    () => openings.find((opening) => opening.id === selectedOpening),
    [openings, selectedOpening],
  );
  const isBaselineResume = selectedOpening === BASELINE_RESUME;
  const withWork = async (action: () => Promise<unknown>, message: string) => {
    setWorking(true);
    setError("");
    setNotice("");
    try {
      const notice = await action();
      setNotice(typeof notice === "string" ? notice : message);
      await refresh();
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : t(strings.jobsDesk.theChangeCouldNotBeSavedTryAgain),
      );
      setRetryAction(() => () => {
        void withWork(action, message);
      });
    } finally {
      setWorking(false);
    }
  };

  const addOpening = () =>
    withWork(async () => {
      if (!jobTitle.trim() || !company.trim())
        throw new Error(t(strings.jobsDesk.addARoleTitleAndCompanyFirst));
      await jobsApi.addOpening({
        title: jobTitle.trim(),
        company: company.trim(),
        url: url.trim(),
        posted_on: postedOn || undefined,
        description: description.trim(),
        category: category.trim() || "Needs review",
        status: "saved",
        source: "manual",
      });
      setJobTitle("");
      setCompany("");
      setUrl("");
      setPostedOn("");
      setDescription("");
      setCategory("");
    }, t(strings.jobsDesk.openingSavedYouCanCategorizeItNowOrReturnLater));

  const addFact = () =>
    withWork(async () => {
      if (!factLabel.trim() || !factContent.trim())
        throw new Error(
          t(strings.jobsDesk.addAShortLabelAndTheExactEvidenceYouWantToReuse),
        );
      await jobsApi.addFact({
        label: factLabel.trim(),
        content: factContent.trim(),
        source: factSource.trim() || undefined,
      });
      setFactLabel("");
      setFactContent("");
      setFactSource("");
    }, t(strings.jobsDesk.evidenceSavedForReuse));

  const addResume = () =>
    withWork(async () => {
      if (!currentOpening && !isBaselineResume)
        throw new Error(
          t(strings.jobsDesk.chooseTheCurrentResumeOrSaveAnOpeningFirst),
        );
      if (!resumeTitle.trim() || !resumeContent.trim())
        throw new Error(t(strings.jobsDesk.addAVersionNameAndResumeText));
      await jobsApi.addResume({
        opening_id: currentOpening?.id,
        title: resumeTitle.trim(),
        content: resumeContent.trim(),
        fact_ids: selectedFacts,
      });
      setResumeTitle("");
      setResumeContent("");
    }, t(strings.jobsDesk.resumeVersionSavedRunTheHostileReviewBeforeRelyi));

  const addLetter = () =>
    withWork(async () => {
      if (!currentOpening)
        throw new Error(
          t(strings.jobsDesk.saveAnOpeningBeforeDraftingATailoredLetter),
        );
      if (!letterTitle.trim() || !letterContent.trim())
        throw new Error(t(strings.jobsDesk.addADraftNameAndLetterText));
      await jobsApi.addLetter({
        opening_id: currentOpening.id,
        title: letterTitle.trim(),
        content: letterContent.trim(),
        fact_ids: selectedFacts,
      });
      setLetterTitle("");
      setLetterContent("");
    }, t(strings.jobsDesk.coverLetterSavedWithItsSupportingFacts));

  const discover = () =>
    withWork(async () => {
      if (!searchQuery.trim())
        throw new Error(t(strings.jobsDesk.addARoleSkillOrLocationToSearchFor));
      const result = await jobsApi.discover(searchQuery.trim());
      setSearchResults(result.results);
      if (result.results.length === 0)
        return t(
          strings.jobsDesk.noSearchSourcesAreConfiguredYetAddAnOpeningByUrl,
        );
    }, t(strings.jobsDesk.searchFinishedEachSourceReportsItsOwnResultSoOne));

  const review = (resume: ResumeVariant) =>
    withWork(async () => {
      await jobsApi.reviewResume(resume.id);
    }, t(strings.jobsDesk.hostileReviewRefreshedReadEachFindingBeforeUsing));
  const saveFoundOpening = (opening: Opening, source: string) =>
    withWork(async () => {
      await jobsApi.addOpening({
        company: opening.company,
        title: opening.title,
        location: opening.location,
        url: opening.url,
        description: opening.description,
        category: opening.category || "Needs review",
        status: "saved",
        source,
      });
    }, t(strings.jobsDesk.openingSavedToYourInbox));
  return {
    t,
    stages,
    stage,
    setStage,
    openings,
    facts,
    resumes,
    letters,
    searchResults,
    searchQuery,
    setSearchQuery,
    loading,
    working,
    error,
    retryAction,
    notice,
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
    factLabel,
    setFactLabel,
    factContent,
    setFactContent,
    factSource,
    setFactSource,
    resumeTitle,
    setResumeTitle,
    resumeContent,
    setResumeContent,
    letterTitle,
    setLetterTitle,
    letterContent,
    setLetterContent,
    selectedOpening,
    setSelectedOpening,
    selectedFacts,
    setSelectedFacts,
    currentOpening,
    isBaselineResume,
    withWork,
    addOpening,
    addFact,
    addResume,
    addLetter,
    discover,
    review,
    saveFoundOpening,
  };
}
export type JobPreparation = ReturnType<typeof useJobPreparation>;
