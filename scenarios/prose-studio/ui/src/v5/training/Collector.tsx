import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { path, url, useAction, useData, type Corpus } from "./api";
import { CollectionAgent, CollectionHistory } from "./CollectionAgent";
import { CollectionTabs } from "./CollectionControls";
import { Notice } from "./common";
import { bytes, read } from "./rows";
type Receipt = {
  id: string;
  accepted: number;
  excluded: number;
  status: string;
  gaps: string[];
};
export function Collector({ c }: { c: Corpus }) {
  const { t } = useTranslation();

  const dialog = useRef<HTMLDialogElement>(null);
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const id = params.get("collection");
  const agent = params.get("agent");
  const receipt = useData<Receipt>(
    id ? "collections/" + encodeURIComponent(id) : "",
  );
  const [source, setSource] = useState("x_post");
  const [file, setFile] = useState<File>();
  const action = useAction();
  const done = () => {
    void navigate(url(c), { replace: true });
  };
  useEffect(() => {
    const node = dialog.current;
    node?.showModal();
    return () => node?.close();
  }, []);
  return (
    <dialog
      aria-labelledby="collector-title"
      className="cc"
      ref={dialog}
      onCancel={done}
    >
      <div className="cc-top">
        <span className="tag">{c.name}</span>
        <button onClick={done}>{t(strings.studioTraining.close)}</button>
      </div>
      {agent ? (
        <CollectionAgent key={agent} c={c} id={agent} />
      ) : (
        <>
          <div className="cc-body" key={id || "export"}>
            <h2 id="collector-title">
              {t(strings.studioTraining.collectData)}
            </h2>
            {!id && (
              <>
                <CollectionTabs c={c} />
                <CollectionHistory c={c} />
              </>
            )}
            {id ? (
              <>
                <Notice error={receipt.error} retry={receipt.refetch} />
                {receipt.data ? (
                  <>
                    <h3>
                      {t(strings.studioTraining.collection)}{" "}
                      {receipt.data.status}
                    </h3>
                    <p>
                      {receipt.data.accepted}{" "}
                      {t(strings.studioTraining.newOrUpdated)}{" "}
                      {receipt.data.excluded}{" "}
                      {t(strings.studioTraining.skipped)}{" "}
                    </p>
                    <p>
                      {t(
                        strings.studioTraining
                          .allCollectedWorkIsExcludedUntilYouReviewPermissio,
                      )}{" "}
                    </p>
                    {receipt.data.gaps.map((gap, i) => (
                      <p className="tr-issue" key={i}>
                        {gap}
                      </p>
                    ))}
                  </>
                ) : (
                  receipt.isLoading && (
                    <p>{t(strings.studioTraining.openingCollection)}</p>
                  )
                )}
              </>
            ) : (
              <form
                id="collect-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  const form = new FormData(e.currentTarget);
                  action.run(async (send) => {
                    if (
                      !file ||
                      file.size > 950000 ||
                      !file.name.endsWith(".jsonl")
                    )
                      throw new Error(t(strings.studioTraining.smallJSON));
                    const limit = Number(form.get("limit"));
                    const rows = await read(file);
                    if (rows.length > limit)
                      throw new Error(t(strings.studioTraining.collectLimit));
                    if (
                      rows.some(
                        (row) =>
                          !["x_post", "x_reply", "substack"].includes(
                            String(row.sourceKind),
                          ) || row.private,
                      )
                    )
                      throw new Error(t(strings.studioTraining.removePrivate));
                    if (bytes(rows) > 990000)
                      throw new Error(t(strings.studioTraining.smallerExport));
                    const result = await send<Receipt>(
                      path(c) + "/collections",
                      {
                        ...Object.fromEntries(form),
                        limit,
                        sourceKind: source,
                        rows,
                      },
                      c.revision,
                    );
                    setParams({ collection: result.id }, { replace: true });
                  });
                }}
              >
                <p>
                  {t(
                    strings.studioTraining
                      .collectYourPublishedWritingFromALocalExportReview,
                  )}{" "}
                </p>
                <div className="cc-source">
                  {[
                    ["x_post", t(strings.studioX.posts)],
                    ["x_reply", t(strings.studioX.replies)],
                    ["substack", "Substack"],
                  ].map(([key, name]) => (
                    <button
                      type="button"
                      key={key}
                      aria-pressed={source === key}
                      onClick={() => key && setSource(key)}
                    >
                      {name}
                    </button>
                  ))}
                </div>
                <label>
                  {t(strings.studioTraining.authorID)}{" "}
                  <input name="authorId" required defaultValue={c.authorId} />
                </label>
                {source === "substack" && (
                  <label>
                    {t(strings.studioTraining.publication)}{" "}
                    <input name="publication" required />
                  </label>
                )}
                <label>
                  {t(strings.studioTraining.maximumItems)}{" "}
                  <input
                    type="number"
                    name="limit"
                    min={1}
                    max={10000}
                    defaultValue={1000}
                    required
                  />
                </label>
                <h3>{t(strings.studioTraining.access)}</h3>
                <div className="cc-access">
                  <strong>{t(strings.studioTraining.myExport)}</strong>
                  <span className="cc-meta">
                    {t(
                      strings.studioTraining
                        .onlyTheSelectedFileIsReadRemoveDirectMessagesBefo,
                    )}{" "}
                  </span>
                </div>
                <label>
                  {t(strings.studioTraining.chooseAJSONLExport)}{" "}
                  <input
                    type="file"
                    accept=".jsonl"
                    required
                    onChange={(e) => setFile(e.target.files?.[0])}
                  />
                </label>
                <p className="cc-meta">
                  {t(strings.studioTraining.oneObjectPerLineWithSourceKind)}
                  {source}
                  {t(strings.studioTraining.sourceIdAuthorIdTitleText)}{" "}
                  {source === "substack"
                    ? ", publication"
                    : source === "x_reply"
                      ? ", threadId"
                      : ""}
                  {t(
                    strings.studioTraining
                      .markRepostQuotePrivateTruncatedCoauthorOrEmbedAsT,
                  )}{" "}
                </p>
                <label className="cc-check">
                  <input required type="checkbox" />
                  {t(
                    strings.studioTraining
                      .iHavePermissionToCollectThisWritingIRemovedPrivat,
                  )}{" "}
                </label>
                <Notice error={action.error} />
              </form>
            )}
          </div>
          <div className="cc-bottom">
            <div className="cc-buttons">
              <button onClick={done}>
                {t(strings.studioTraining.samples2)}
              </button>
              {id ? (
                <Link className="primary" to={url(c) + "?use=exclude"}>
                  {t(strings.studioTraining.reviewSamples)}{" "}
                </Link>
              ) : (
                <button
                  className="primary"
                  form="collect-form"
                  disabled={action.busy}
                >
                  {action.busy
                    ? t(strings.studioTraining.collecting)
                    : t(strings.studioTraining.collectFromExport)}
                </button>
              )}
            </div>
          </div>
        </>
      )}
    </dialog>
  );
}
