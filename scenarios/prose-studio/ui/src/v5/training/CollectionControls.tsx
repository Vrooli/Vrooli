import { type Scope, type Access, route, stamp } from "./collection";
import { useEffect, useRef, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { url, useData, type Corpus } from "./api";
import { Notice } from "./common";
export function CollectionTabs({
  c,
  agent = false,
}: {
  c: Corpus;
  agent?: boolean | "archive";
}) {
  const { t } = useTranslation();
  return (
    <nav
      aria-label={t(strings.studioCollector.collectionMethod)}
      className="cc-source"
    >
      <Link
        replace
        to={url(c, "collect")}
        aria-current={!agent ? "page" : undefined}
      >
        {t(strings.studioTraining.myExport)}
      </Link>
      <Link
        replace
        to={url(c, "collect") + "?agent=new"}
        aria-current={agent === true ? "page" : undefined}
      >
        {t(strings.studioCollector.collectionAgent)}
      </Link>
      <Link
        replace
        to={route(c, "x-archive")}
        aria-current={agent === "archive" ? "page" : undefined}
      >
        {t(strings.studioX.tab)}
      </Link>
    </nav>
  );
}
export function Body({
  children,
  title,
  actions,
  hidden = false,
}: {
  children: ReactNode;
  title: string;
  actions: ReactNode;
  hidden?: boolean;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (!hidden) heading.current?.focus();
  }, [title, hidden]);
  return (
    <>
      <div className="cc-body">
        <h2
          id={hidden ? undefined : "collector-title"}
          ref={heading}
          tabIndex={-1}
        >
          {title}
        </h2>
        {children}
      </div>
      <div className="cc-bottom">
        <div className="cc-buttons">{actions}</div>
      </div>
    </>
  );
}
export function CheckAccess({
  access,
  c,
}: {
  access: ReturnType<typeof useData<Access>>;
  c: Corpus;
}) {
  const { t } = useTranslation();

  if (access.isLoading)
    return (
      <p role="status">{t(strings.studioCollector.checkingDeviceControl)}</p>
    );
  if (access.error)
    return <Notice error={access.error} retry={access.refetch} />;
  if (access.data?.available) return null;
  return (
    <div className="tr-issue">
      <strong>{t(strings.studioCollector.browserAccessUnavailable)}</strong>
      <p>{access.data?.reason}</p>
      <p>
        {t(
          strings.studioCollector
            .useALocalExportOrConnectDeviceControlThroughASign,
        )}
      </p>
      <Link
        className="link"
        to="/settings/integrations"
        state={{ from: route(c, "new") }}
      >
        {t(strings.studioCollector.openIntegrations)}
      </Link>
      <button type="button" onClick={() => void access.refetch()}>
        {t(strings.studioCollector.checkAgain)}
      </button>
    </div>
  );
}
export function Summary({ scope, c }: { scope: Scope; c: Corpus }) {
  const { t } = useTranslation();

  const x = scope.mode === "xArchive";
  return (
    <div className="cc-summary">
      <strong>{scope.origin}</strong>
      <div className="cc-meta">
        {x
          ? "@" + scope.publication + " · " + scope.authorId
          : "@" + scope.authorId + " · " + scope.publication}{" "}
        → {c.name}
      </div>
      <div className="cc-meta">
        {scope.from} – {scope.through}
      </div>
      <div className="cc-meta">
        {scope.limit}{" "}
        {t(
          x
            ? scope.sourceKind === "x_reply"
              ? strings.studioX.replies
              : strings.studioX.posts
            : strings.studioCollector.articles,
        )}{" "}
        {scope.pageLimit}{" "}
        {t(x ? strings.studioX.batches : strings.studioCollector.pages)}{" "}
        {stamp(scope.deadline)}
      </div>
      {!x && (
        <details>
          <summary>{t(strings.studioCollector.agentInstructions)}</summary>
          <p>
            {t(
              strings.studioCollector
                .readOnlyTheArticleOpenInTheSharedTabCheckThePubli,
            )}
          </p>
        </details>
      )}
    </div>
  );
}
