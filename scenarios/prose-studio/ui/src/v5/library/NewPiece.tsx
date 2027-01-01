import { selectors } from "../../consts/selectors";
import { ContentIntake } from "../OwnerReturn";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { desk } from "../desk";
import { useStudioSettings } from "../settings/preferences";
import { type Intake } from "./intake";
import { ImportProject } from "./ImportProject";
import { Jacket } from "./Jacket";

import { useIntake, intakeKey } from "./useIntake";
const formats = [
  "Essay",
  "Chapter",
  "Newsletter",
  "Article",
  "Decision memo",
  "Email",
  "Field notes",
  "Script",
  "Poem",
  "Proposal",
  "Résumé",
  "Cover letter",
];
export function NewPiece() {
  const { t } = useTranslation();

  const { settings, query } = useStudioSettings();
  const saved = useQuery({
    queryKey: intakeKey,
    queryFn: () => desk<Intake>("/intake"),
    refetchOnWindowFocus: false,
    gcTime: 0,
    retry: false,
  });
  if (saved.isError)
    return (
      <section className="page">
        <Link to="/">{t(strings.studioShelf.library)}</Link>
        <p role="alert">{saved.error.message}</p>
        <button onClick={() => void saved.refetch()}>
          {t(strings.studioShelf.retry)}
        </button>
      </section>
    );
  if (!saved.data || query.isPending)
    return <p role="status">{t(strings.studioShelf.openingDrafts)}</p>;
  return (
    <DraftForm
      saved={saved.data}
      voice={settings.voice}
      situation={settings.situation}
    />
  );
}

function DraftForm({
  saved,
  voice,
  situation,
}: {
  saved: Intake;
  voice: string;
  situation: string;
}) {
  const { t } = useTranslation();

  const {
    quick,
    upload,
    draft,
    resumed,
    stored,
    change,
    dirty,
    file,
    setFile,
    published,
    projects,
    selected,
    options,
    voices,
    situations,
    title,
    parts,
    included,
    fileRead,
    save,
    create,
    busy,
    canSubmit,
    rescue,
    leave,
  } = useIntake(saved, voice, situation);
  const text = (
    <label>
      {quick
        ? t(strings.studioShelf.writenowsortitlater)
        : upload
          ? t(strings.studioShelf.reviewthetext)
          : t(strings.studioShelf.startwritingorpasteadraft)}
      <textarea
        id="draft"
        data-testid={selectors.studio.draft}
        className="draft-body"
        rows={quick || upload ? 12 : 6}
        value={draft.text}
        onChange={(e) => change({ text: e.target.value, excluded: [] })}
      />
    </label>
  );
  return (
    <section className="page intake">
      <Link to="/">{t(strings.studioShelf.library)}</Link>
      <h1 data-testid={selectors.studio.intake}>
        {quick
          ? t(strings.studioShelf.quickNote)
          : upload
            ? t(strings.studioShelf.bringinwriting)
            : t(strings.studioShelf.startapiece)}
      </h1>
      {upload && <ImportProject />}
      {resumed && stored.draft && (
        <p className="quiet">
          {t(
            strings.studioShelf
              .thisIsYourPrivateDraftOpeningItAsAManuscriptFrees,
          )}
        </p>
      )}
      <div className="two">
        <fieldset disabled={busy}>
          {quick && text}
          {upload && (
            <>
              <h3>{t(strings.studioShelf.wordPDFTextMarkdownOrContentDesk)}</h3>
              <ContentIntake />
              <label>
                {t(strings.studioShelf.chooseADraft)}
                <input
                  type="file"
                  data-testid={selectors.studio.file}
                  accept=".doc,.docx,.pdf,.md,.markdown,.txt,.json"
                  onChange={(e) => setFile(e.target.files?.[0])}
                />
              </label>
              <p className="quiet">
                {t(
                  strings.studioShelf
                    .wordAndPDFFilesGoToProseStudioForExtractionThePre,
                )}
              </p>
              {file && (
                <button
                  className="outline"
                  onClick={() => fileRead.mutate(file)}
                >
                  {draft.text
                    ? t(strings.studioShelf.replacedrafttextwithfile)
                    : t(strings.studioShelf.readfile)}
                </button>
              )}
              {fileRead.isPending && (
                <p role="status">{t(strings.studioShelf.readingFile)}</p>
              )}
              {fileRead.error && <p role="alert">{fileRead.error.message}</p>}
              <hr />
            </>
          )}
          {draft.receipt && <p className="quiet receipt">{draft.receipt}</p>}
          <label>
            {t(strings.studioShelf.title)}
            <input
              id="newtitle"
              value={draft.title}
              placeholder={t(strings.studioShelf.useTheFirstLine)}
              onChange={(e) => change({ title: e.target.value })}
            />
          </label>
          <label>
            {t(strings.studioShelf.format)}
            <select
              value={draft.format}
              onChange={(e) => change({ format: e.target.value })}
            >
              {Array.from(
                new Set([
                  ...formats,
                  ...(projects.data?.pages[0]?.formats ?? []),
                  draft.format,
                ]),
              ).map((f) => (
                <option key={f}>{f}</option>
              ))}
            </select>
          </label>
          <label>
            {t(strings.studioShelf.whereDoesItBelong)}
            <select
              value={draft.project}
              onChange={(e) => change({ project: e.target.value })}
            >
              <option value="">{t(strings.studioShelf.newProject)}</option>
              {draft.project &&
                !options.some((p) => p.id === draft.project) && (
                  <option value={draft.project}>
                    {t(strings.studioShelf.loadingProject)}
                  </option>
                )}
              {options.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.title}
                </option>
              ))}
            </select>
          </label>
          {projects.hasNextPage && (
            <button onClick={() => void projects.fetchNextPage()}>
              {t(strings.studioShelf.showMoreProjects)}
            </button>
          )}
          {(projects.error || selected.error) && (
            <p role="alert">
              {projects.error?.message ?? selected.error?.message}
            </p>
          )}
          {!draft.project && (
            <label>
              {t(strings.studioShelf.projectName)}
              <input
                value={draft.name}
                placeholder={t(strings.studioShelf.useThePieceTitle)}
                onChange={(e) => change({ name: e.target.value })}
              />
            </label>
          )}
          {!quick && (
            <>
              <label>
                {upload
                  ? t(strings.studioShelf.privatebrief)
                  : t(strings.studioShelf.whatshouldthereadertakeaway)}
                <textarea
                  rows={3}
                  value={draft.brief}
                  onChange={(e) => change({ brief: e.target.value })}
                />
              </label>
              {upload && (
                <label>
                  {t(strings.studioShelf.privateSource)}
                  <textarea
                    rows={3}
                    value={draft.source}
                    onChange={(e) => change({ source: e.target.value })}
                  />
                </label>
              )}
            </>
          )}
        </fieldset>
        <fieldset disabled={busy}>
          {quick ? (
            <h2>{t(strings.studioShelf.makeItADraft)}</h2>
          ) : (
            <>
              {!upload && (
                <div className="new-cover">
                  <Jacket
                    format={draft.format}
                    name={selected.data?.title || draft.name || title}
                    title={title}
                    artwork={selected.data?.artwork}
                  />
                  <div>
                    <small>{draft.format}</small>
                    <p className="quiet new-cover-title">{title}</p>
                  </div>
                </div>
              )}
              {text}
              {parts.length > 0 && (
                <>
                  <label className="row">
                    <input
                      type="checkbox"
                      checked={draft.split}
                      onChange={(e) => change({ split: e.target.checked })}
                    />
                    {t(strings.studioShelf.splitAtHeading1)}
                  </label>
                  {draft.split && (
                    <>
                      <p className="quiet">
                        {t(
                          strings.studioShelf
                            .headingsBecomeTitlesSelectThePiecesToKeep,
                        )}
                      </p>
                      {parts.map((part, i) => (
                        <label key={i} className="row">
                          <input
                            type="checkbox"
                            checked={!draft.excluded.includes(i)}
                            onChange={(e) =>
                              change({
                                excluded: e.target.checked
                                  ? draft.excluded.filter((j) => j !== i)
                                  : [...draft.excluded, i],
                              })
                            }
                          />
                          {part.title}
                        </label>
                      ))}
                    </>
                  )}
                </>
              )}
              <div className="new-options">
                <label>
                  {t(strings.studioShelf.situation)}
                  <select
                    value={draft.situation}
                    onChange={(e) => change({ situation: e.target.value })}
                  >
                    <option value="">
                      {t(strings.studioShelf.noSituation)}
                    </option>
                    {situations.data?.map((s) => (
                      <option key={s.id || s.title} value={s.id || s.title}>
                        {s.title}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  {t(strings.studioShelf.voice)}
                  <select
                    id="newVoice"
                    value={draft.voice}
                    onChange={(e) => change({ voice: e.target.value })}
                  >
                    <option value="">
                      {t(strings.studioShelf.noReference)}
                    </option>
                    {voices.data?.map((v) => (
                      <option key={v.key} value={v.key}>
                        {v.key}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              {(voices.error || situations.error) && (
                <p role="alert">
                  {voices.error?.message ?? situations.error?.message}
                </p>
              )}
            </>
          )}
          <div className="row">
            <button
              className="primary"
              disabled={!canSubmit}
              onClick={() => create.mutate(false)}
            >
              {draft.split
                ? included.length === 1
                  ? t(strings.studioShelf.addonepiece)
                  : t(strings.studioShelf.addtotalpieces, {
                      total: included.length,
                    })
                : quick
                  ? t(strings.studioShelf.moveintolibrary)
                  : upload
                    ? t(strings.studioShelf.importprivately)
                    : t(strings.studioShelf.openmanuscript)}
            </button>
            {!upload && !quick && (
              <button
                className="outline"
                disabled={!canSubmit}
                onClick={() => create.mutate(true)}
              >
                {t(strings.studioShelf.planWithABrief)}
              </button>
            )}
          </div>
          <p role="status" className="quiet">
            {busy
              ? t(strings.studioShelf.working)
              : dirty
                ? t(strings.studioShelf.unsavedchanges)
                : stored.draft
                  ? t(strings.studioShelf.savedprivately)
                  : t(
                      strings.studioShelf
                        .unfinisheddraftssaveprivatelyinProseStudio,
                    )}
          </p>
          {save.error && (
            <p role="alert">
              {save.error.message}{" "}
              <button onClick={() => save.mutate(draft)}>
                {t(strings.studioShelf.retrySave)}
              </button>
            </p>
          )}
          {create.error && <p role="alert">{create.error.message}</p>}
          {(create.error || save.error) && (
            <div className="row">
              <button onClick={rescue}>
                {t(strings.studioShelf.downloadText)}
              </button>
              <button
                onClick={() => {
                  if (window.confirm(t(strings.studioShelf.confirmLeave))) {
                    leave();
                  }
                }}
              >
                {t(strings.studioShelf.leaveUnsaved)}
              </button>
            </div>
          )}
          {!upload && (
            <Link to="/new?mode=import">
              {t(strings.studioShelf.importAFile)}
            </Link>
          )}
          {upload && (
            <Link to="/settings/backup">
              {t(strings.studioShelf.restoreALibraryBackup)}
            </Link>
          )}
          {stored.draft && !dirty && (
            <Link to="/">{t(strings.studioShelf.keepWritingLater)}</Link>
          )}
        </fieldset>
      </div>
      {published && create.error && (
        <Link to={published}>{t(strings.studioShelf.openSavedManuscript)}</Link>
      )}
    </section>
  );
}
