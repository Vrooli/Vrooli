import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { call, path, url, useData, type Corpus } from "./api";
import {
  Body,
  CheckAccess,
  CollectionTabs,
  Summary,
} from "./CollectionControls";
import {
  fieldValue,
  record,
  route,
  type Access,
  type Collection,
  type Scope,
} from "./collection";
import { Notice } from "./common";
export function Brief({ c }: { c: Corpus }) {
  const { t } = useTranslation();
  const capability = useData<Access>("collections/capabilities");
  const [brief, setBrief] = useState<Scope>();
  const [issue, setIssue] = useState("");
  function review(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const field = (key: string) => fieldValue(data, key);
    const from = field("from"),
      through = field("through");
    const origin = field("origin").toLowerCase().replace(/\/$/, "");
    if (
      !/^https:\/\/[a-z0-9][a-z0-9-]*\.substack\.com$/.test(origin) ||
      through < from
    ) {
      setIssue(t(strings.studioTraining.badPublication));
      return;
    }
    setIssue("");
    setBrief({
      origin,
      from,
      through,
      publication: new URL(origin).hostname.split(".")[0] ?? "",
      authorId: field("authorId").toLowerCase().replace(/^@/, ""),
      deadline: new Date(
        Date.now() + Number(field("minutes")) * 60000,
      ).toISOString(),
      limit: Number(field("limit")),
      pageLimit: Number(field("pages")),
    });
  }
  return (
    <>
      <div hidden={!!brief} className="cc-stage">
        <Body
          hidden={!!brief}
          title={t(strings.studioCollector.collectMyWriting)}
          actions={
            <>
              <Link replace to={url(c, "collect")}>
                {t(strings.studioTraining.myExport)}
              </Link>
              <button
                form="brief"
                className="primary"
                disabled={!capability.data?.available || !!capability.error}
              >
                {t(strings.studioCollector.reviewAccess)}
              </button>
            </>
          }
        >
          <CollectionTabs c={c} agent />
          <p>
            {t(strings.studioCollector.gatherPublishedSubstackArticlesFor)}{" "}
            <strong>{c.name}</strong>
            {t(
              strings.studioCollector
                .eachArticleNeedsItsOwnTabShareXPostsAndRepliesReq,
            )}
          </p>
          <CheckAccess access={capability} c={c} />
          <form id="brief" onSubmit={review} autoComplete="off">
            <label>
              {t(strings.studioCollector.publicationAddress)}
              <input
                required
                type="url"
                name="origin"
                placeholder={t(strings.studioCollector.httpsNameSubstackCom)}
                maxLength={120}
              />
            </label>
            <div className="cc-inline">
              <label>
                {t(strings.studioCollector.authorHandle)}
                <input
                  required
                  name="authorId"
                  defaultValue={c.authorId}
                  spellCheck={false}
                  maxLength={65}
                  pattern="@?[a-zA-Z0-9_\-]{1,64}"
                />
              </label>
            </div>
            <div className="cc-inline">
              <label>
                {t(strings.studioCollector.from)}
                <input type="date" required name="from" />
              </label>
              <label>
                {t(strings.studioCollector.through)}
                <input type="date" required name="through" />
              </label>
            </div>
            <div className="cc-inline">
              <label>
                {t(strings.studioCollector.articles2)}
                <input
                  type="number"
                  required
                  name="limit"
                  defaultValue={1}
                  min={1}
                  max={50}
                />
              </label>
              <label>
                {t(strings.studioCollector.pages2)}
                <input
                  type="number"
                  name="pages"
                  required
                  defaultValue={1}
                  min={1}
                  max={50}
                />
              </label>
              <label>
                {t(strings.studioCollector.minutes)}
                <input
                  type="number"
                  name="minutes"
                  required
                  defaultValue={15}
                  min={1}
                  max={1440}
                />
              </label>
            </div>
            <label className="cc-check">
              <input required type="checkbox" />
              {t(
                strings.studioCollector
                  .iWroteThisWorkAndHaveTheRightToCollectIt,
              )}
            </label>
            {issue && (
              <p className="cc-error" role="alert">
                {issue}
              </p>
            )}
          </form>
        </Body>
      </div>
      {brief && <Offer c={c} scope={brief} back={() => setBrief(undefined)} />}
    </>
  );
}
export function Offer({
  c,
  scope,
  run,
  back,
}: {
  c: Corpus;
  scope: Scope;
  run?: Collection;
  back: () => void;
}) {
  const { t } = useTranslation();

  const access = useData<Access>("collections/capabilities");
  const cache = useQueryClient();
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const consent = useRef<HTMLInputElement>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  async function submit(form: HTMLFormElement) {
    if (
      !access.data?.available ||
      access.error ||
      busy ||
      !consent.current?.checked
    )
      return;
    const body = new FormData(form);
    const articleUrl = fieldValue(body, "articleUrl");
    const sharedTab = fieldValue(body, "sharedTab").toLowerCase();
    if (
      !articleUrl.startsWith(scope.origin + "/p/") ||
      !/^\/p\/[a-zA-Z0-9_-]{1,200}$/.test(
        articleUrl.slice(scope.origin.length),
      ) ||
      articleUrl === run?.lastSourceId
    ) {
      setError(new Error(t(strings.studioTraining.badArticle)));
      return;
    }
    if (Date.parse(scope.deadline) <= Date.now()) {
      setError(new Error(t(strings.studioTraining.expiredBrief)));
      return;
    }
    // A one-use tab offer must never enter router state, query keys or the retry map.
    const data = run
      ? { articleUrl, sharedTab }
      : {
          ...scope,
          sourceKind: "substack",
          mode: "sharedTab",
          articleUrl,
          sharedTab,
        };
    form.reset();
    setBusy(true);
    setError(null);
    try {
      const result = await call<Collection>(
        run ? record(run.id) + "/resume" : path(c) + "/collections",
        {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "If-Match": String(run?.revision ?? c.revision),
            "Idempotency-Key": Array.from(
              crypto.getRandomValues(new Uint32Array(4)),
            ).join("-"),
          },
          body: JSON.stringify(data),
        },
      );
      await cache.invalidateQueries({
        queryKey: ["training", path(c) + "/collections"],
      });
      if (mounted.current) {
        if (run) {
          await cache.invalidateQueries({
            queryKey: ["training", record(run.id)],
          });
          back();
        } else await navigate(route(c, result.id), { replace: true });
      }
    } catch {
      // Do not display transport diagnostics that might echo the offer.
      setError(new Error(t(strings.studioTraining.noReading)));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Body
      title={t(strings.studioCollector.chooseAgentAccess)}
      actions={
        <>
          <button disabled={busy} onClick={back}>
            {t(strings.studioCollector.back)}
          </button>
          <button
            disabled={busy || !access.data?.available || !!access.error}
            className="primary"
            form="share-article"
          >
            {t(strings.studioCollector.readThisArticle)}
          </button>
        </>
      }
    >
      <Summary c={c} scope={scope} />
      <p className="cc-access">
        <strong>{t(strings.studioCollector.deviceControl)}</strong>
        <span>
          {t(
            strings.studioCollector
              .highRiskSharingAChromeTabCanExposePrivateInformat,
          )}
        </span>
      </p>
      <p className="cc-meta">
        {t(
          strings.studioCollector
            .readOnlyNoOtherTabsSavedCredentialsOrAccountActio,
        )}
      </p>
      <CheckAccess access={access} c={c} />
      <form
        id="share-article"
        autoComplete="off"
        onSubmit={(e) => {
          e.preventDefault();
          void submit(e.currentTarget);
        }}
      >
        <fieldset disabled={busy || !access.data?.available || !!access.error}>
          <label>
            {t(strings.studioCollector.exactArticleURL)}
            <input
              name="articleUrl"
              type="url"
              required
              autoComplete="off"
              spellCheck={false}
              placeholder={scope.origin + "/p/article"}
            />
          </label>
          <p className="cc-meta">
            {t(
              strings.studioCollector
                .inChromeChooseShareThisTabForTheOpenArticlePasteT,
            )}
          </p>
          <label>
            {t(strings.studioCollector.sharedTabUUID)}
            <input
              name="sharedTab"
              type="text"
              required
              pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"
              autoComplete="off"
              spellCheck={false}
            />
          </label>
          <label className="cc-check">
            <input ref={consent} required type="checkbox" />
            {t(
              strings.studioCollector
                .iAuthorizeReadOnlyAccessToThisTabForOneArticle,
            )}
          </label>
        </fieldset>
      </form>
      {busy && (
        <p role="status">
          {t(strings.studioCollector.verifyingTheSharedArticle)}
        </p>
      )}
      <Notice error={error} />
      {error && (
        <Link className="link" to={url(c, "collect")} replace>
          {t(strings.studioCollector.previousCollections)}
        </Link>
      )}
    </Body>
  );
}
