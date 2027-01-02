import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { type Corpus, type Sample, path, useAction, uses } from "./api";
import { Field, Notice } from "./common";
type Selection = keyof typeof uses;
export function SampleEditor({
  c,
  x,
  draft,
  done,
}: {
  c: Corpus;
  x?: Sample;
  draft?: { title: string; text: string; id: string; generation: number };
  done: () => void;
}) {
  const { t } = useTranslation();

  const action = useAction();
  const [revision] = useState(c.revision);
  const [use, setUse] = useState<Selection>(x?.use ?? "exclude");
  const [text, setText] = useState(x?.text ?? draft?.text ?? "");
  const suspect =
    /[\w.+-]+@[\w.-]+\.\w+|(?:\+?\d[\s().-]*){10,}|(?:api[_ -]?key|password|secret|bearer)\s*[:= ]\s*\S+/i.test(
      text,
    );
  const [withdraw, setWithdraw] = useState(false);
  const route =
    path(c) + "/samples" + (x ? "/" + encodeURIComponent(x.id) : "");
  if (withdraw)
    return (
      <section>
        <h2>{t(strings.studioTraining.withdrawPermission)}</h2>
        <p>
          {t(strings.studioTraining.exclude)}
          {x?.title}
          {t(
            strings.studioTraining
              .fromFutureTrainingThisPermanentlyRevokesPermissio,
          )}{" "}
        </p>
        <button
          className="primary"
          disabled={action.busy}
          onClick={() =>
            action.run(async (send) => {
              await send(route + "/withdraw", {}, revision);
              done();
            })
          }
        >
          {t(strings.studioTraining.confirmWithdrawal)}{" "}
        </button>
        <button onClick={() => setWithdraw(false)}>
          {t(strings.studioTraining.cancel)}
        </button>
        <Notice error={action.error} />
      </section>
    );
  const required = use !== "exclude";
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        const body = {
          ...Object.fromEntries(data),
          localInference: data.has("localInference"),
          ...(!x && draft
            ? {
                sourceKind: "draft",
                sourceId: draft.id + "-" + String(draft.generation),
                threadId: draft.id,
              }
            : {}),
        };
        action.run(async (send) => {
          await send(route, body, revision, x ? "PATCH" : "POST");
          done();
        });
      }}
    >
      <fieldset className="tr-two" disabled={action.busy}>
        <section>
          <span className="tag">
            {x
              ? t(strings.studioTraining.editSample)
              : t(strings.studioTraining.newSample)}
          </span>
          <h2>
            {x?.sourceKind ??
              (draft
                ? t(strings.studioTraining.libraryCopy)
                : t(strings.studioTraining.pasted))}
          </h2>
          <Field
            title={t(strings.studioTraining.sampleName)}
            name="title"
            value={x?.title ?? draft?.title}
            required
          />
          {!draft && (
            <Field
              title={t(strings.studioTraining.bookOrSeriesIfShared)}
              name="threadId"
              value={x?.threadId}
              placeholder={t(
                strings.studioTraining.keepChaptersOnTheSameSideOfTheSplit,
              )}
            />
          )}
          <label>
            {t(strings.studioTraining.textToKeep)}{" "}
            <textarea
              name="text"
              rows={8}
              required
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          </label>
          {x && (
            <p className="quiet">
              {t(
                strings.studioTraining
                  .changingTheTextOrAuthorClearsPermissionReviewTheN,
              )}{" "}
            </p>
          )}
          {suspect && (
            <p role="alert" className="tr-issue">
              {t(
                strings.studioTraining
                  .possiblePrivateDetailRemoveItBeforeSaving,
              )}{" "}
            </p>
          )}
        </section>
        <section>
          <h3>{t(strings.studioTraining.permissionToTrain)}</h3>
          <p className="quiet">
            {t(
              strings.studioTraining
                .onlyIncludeWritingYouOwnOrHaveExplicitPermissionT,
            )}{" "}
          </p>
          <Field
            title={t(strings.studioTraining.authorID)}
            name="authorId"
            value={x?.authorId ?? c.authorId}
            required={required}
          />
          <label>
            {t(strings.studioTraining.authorship)}{" "}
            <select
              name="rights"
              defaultValue={x?.rights ?? "unknown"}
              required={required}
            >
              <option value="unknown" disabled={required}>
                {t(strings.studioTraining.rightsUnknown)}{" "}
              </option>
              <option value="own">
                {t(strings.studioTraining.myOwnWriting)}
              </option>
              <option value="permission">
                {t(strings.studioTraining.permissionRecorded)}
              </option>
            </select>
          </label>
          <Field
            title={t(strings.studioTraining.permissionNote)}
            name="evidence"
            rows={2}
            value={x?.evidence}
            required={required}
            placeholder={t(strings.studioTraining.scopeDateAndPermissionRecord)}
          />
          <label className="tr-check">
            <input
              type="checkbox"
              name="localInference"
              defaultChecked={x?.localInference}
              required={required}
            />
            {t(
              strings.studioTraining
                .iHavePermissionForTrainingTestingAndWritingOnThis,
            )}{" "}
          </label>
          <label>
            {t(strings.studioTraining.useThisSampleTo)}{" "}
            <select
              value={use}
              name="use"
              onChange={(e) => setUse(e.target.value as Selection)}
            >
              {Object.entries(uses).map(([key, label]) => (
                <option value={key} key={key}>
                  {t(label)}
                </option>
              ))}
            </select>
          </label>
          <div className="row">
            <button className="primary" disabled={suspect}>
              {x
                ? t(strings.studioTraining.saveCopy)
                : t(strings.studioTraining.addSample)}
            </button>
            <button type="button" onClick={done}>
              {t(strings.studioTraining.cancel)}{" "}
            </button>
            {x && (
              <button
                type="button"
                className="link push"
                onClick={() =>
                  action.run(async (send) => {
                    await send(route, {}, revision, "DELETE");
                    done();
                  })
                }
              >
                {t(strings.studioTraining.archive)}{" "}
              </button>
            )}
          </div>
          {x && (
            <button
              type="button"
              className="link"
              onClick={() => setWithdraw(true)}
            >
              {t(strings.studioTraining.withdrawPermission2)}{" "}
            </button>
          )}
          <Notice error={action.error} />
        </section>
      </fieldset>
    </form>
  );
}
