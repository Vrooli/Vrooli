import { useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { CircleUserRound, Coins, KeyRound, Laptop, RefreshCw, ShieldCheck } from "lucide-react";
import {
  applyAccountChange,
  canGrant,
  inThisTab,
  remoteSources,
  stillApplicable,
  studioAccount,
  type AccountChange,
  type Permission,
  type RemoteSource,
  type StudioAccount,
} from "../api/studioAccount";
import { useOperatorScope } from "../app/operator";
import { Loading, Sheet } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { AccountSignIn } from "./AccountSignIn";
import "./account.css";

const labels = strings.account;
const success = { grant: labels.granted, revoke: labels.revoked, disconnect: labels.removed } as const;
const sourceLabel = { "vrooli-credits": labels.credits, "own-key": labels.ownKey };
const sourceHint = { "vrooli-credits": labels.creditsHint, "own-key": labels.keyHint };
type Review = { change: AccountChange; identity?: string };

function GrantDetails({ grant }: { grant: Permission }) {
  const { t, i18n } = useTranslation();
  const date = new Date(grant.expires_at).toLocaleString(i18n.language, {
    dateStyle: "medium",
    timeStyle: "short",
  });
  return (
    <span className="grow">
      <strong>{t(sourceLabel[grant.source])}</strong>
      <small>
        <time dateTime={grant.expires_at}>{t(labels.expires, { date })}</time>
      </small>
      <small>{t(inThisTab(grant) ? labels.inTab : labels.elsewhere)}</small>
    </span>
  );
}

function Confirmation({
  review,
  current,
  close,
  confirm,
}: {
  review: Review;
  current?: StudioAccount;
  close: () => void;
  confirm: () => void;
}) {
  const { t } = useTranslation();
  const [agreed, setAgreed] = useState(false);
  const { change, identity } = review;
  const valid = current && current.identity === identity && stillApplicable(change, current);
  const granting = change.kind === "grant";
  const title = granting
    ? change.source === "own-key"
      ? t(labels.reviewOwnKey)
      : t(labels.reviewSource, { source: t(sourceLabel[change.source]) })
    : t(change.kind === "revoke" ? labels.revokeTitle : labels.disconnectTitle);
  return (
    <Sheet title={title} close={close}>
      <div className="stack">
        {identity && <bdi className="muted">{identity}</bdi>}
        {!valid ? (
          <p role="alert" className="failure">
            {t(labels.changed)}
          </p>
        ) : (
          <>
            {granting && (
              <>
                <p>{t(labels.disclosure)}</p>
                <p>{t(labels.sensitive)}</p>
                <div className="account-notice stack tight">
                  <strong>{t(sourceHint[change.source])}</strong>
                  <p>{t(labels.remoteHint)}</p>
                </div>
                <p>{t(labels.tabHint)}</p>
                <label className="row account-consent">
                  <input
                    type="checkbox"
                    checked={agreed}
                    onChange={(event) => setAgreed(event.target.checked)}
                  />
                  {t(labels.acknowledge)}
                </label>
              </>
            )}
            {change.kind === "revoke" && (
              <>
                <div className="item account-line">
                  <GrantDetails grant={change.grant} />
                </div>
                <p>{t(labels.revokeHint)}</p>
              </>
            )}
            {change.kind === "disconnect" && <p>{t(labels.disconnectHint)}</p>}
            <button
              className={granting ? "primary" : "danger"}
              disabled={granting && !agreed}
              onClick={confirm}
            >
              {t(granting ? labels.grant : change.kind === "revoke" ? labels.revoke : labels.disconnect)}
            </button>
          </>
        )}
        <button onClick={close}>{t(strings.common.cancel)}</button>
      </div>
    </Sheet>
  );
}

function FundingSource({
  source,
  account,
  review,
  busy,
}: {
  source: RemoteSource;
  account: StudioAccount;
  review: () => void;
  busy: boolean;
}) {
  const { t } = useTranslation();
  const Icon = source === "own-key" ? KeyRound : Coins;
  const active = account.grants.some((grant) => grant.source === source && inThisTab(grant));
  const allowed = canGrant(account, source);
  const missing = source === "own-key" ? labels.noKey : labels.noCredits;
  const label = t(sourceLabel[source]);
  return (
    <div className="account-line">
      <Icon size={19} aria-hidden />
      <span className="grow">
        <strong>{label}</strong>
        <small>{t(allowed ? sourceHint[source] : missing)}</small>
      </span>
      {active ? (
        <span className="pill">{t(labels.inTab)}</span>
      ) : (
        allowed && (
          <button
            disabled={busy}
            onClick={review}
            aria-label={
              source === "own-key" ? t(labels.reviewOwnKey) : t(labels.reviewSource, { source: label })
            }
          >
            {t(labels.review)}
          </button>
        )
      )}
    </div>
  );
}

function Panel({ scope }: { scope: string }) {
  const { t, i18n } = useTranslation();
  const { state } = useLocation() as { state: { reportID?: string } | null };
  const report = state?.reportID && /^[0-9a-f-]{36}$/.test(state.reportID) ? state.reportID : undefined;
  const [review, setReview] = useState<Review>();
  const [signingIn, setSigningIn] = useState(false);
  const [notice, setNotice] = useState<(typeof success)[keyof typeof success] | typeof labels.signedIn>();
  const account = useQuery({
    queryKey: ["studio-account", scope],
    queryFn: ({ signal }) => studioAccount(signal),
    enabled: !!scope,
    gcTime: 0,
    retry: false,
    refetchInterval: (query) => {
      if (query.state.error) return false;
      const deadlines =
        query.state.data?.grants.map((item) => Date.parse(item.expires_at) - Date.now()) ?? [];
      return Math.max(1000, Math.min(30_000, ...deadlines));
    },
  });
  const current = account.error ? undefined : account.data;
  const connected = current?.status === "connected";
  const update = useMutation({
    mutationFn: (selected: Review) => applyAccountChange(selected.change, scope, selected.identity),
    retry: false,
    gcTime: 0,
    onSuccess: (_, selected) => setNotice(success[selected.change.kind]),
    onSettled: async () => {
      await account.refetch();
    },
  });
  const busy = update.isPending || account.isFetching;
  const blocked = busy || update.isError;
  const inspect = (change: AccountChange) => {
    setNotice(undefined);
    setReview({ change, identity: current?.identity });
  };
  function refresh() {
    update.reset();
    setNotice(undefined);
    void account.refetch();
  }
  function verified(confirmed: boolean) {
    setSigningIn(false);
    setNotice(confirmed ? labels.signedIn : undefined);
    void account.refetch();
  }
  return (
    <div className="stack account-settings" data-testid={selectors.pages.account}>
      {report && (
        <Link className="button" to={"/runs?execution=" + report}>
          {t(strings.analysis.back)}
        </Link>
      )}
      <div className="account-local">
        <Laptop aria-hidden size={21} />
        <div className="grow">
          <h2>{t(labels.local)}</h2>
          <p>{t(labels.localHint)}</p>
        </div>
        <strong>{t(labels.free)}</strong>
      </div>
      {scope && account.isLoading ? (
        <Loading>{t(labels.loading)}</Loading>
      ) : (
        <section className="panel stack account-summary">
          <div className="row">
            <CircleUserRound size={21} aria-hidden />
            <h2 className="grow">{t(labels.status)}</h2>
            <button
              className="ghost icon"
              disabled={busy}
              onClick={refresh}
              aria-label={t(strings.common.refresh)}
            >
              <RefreshCw size={17} aria-hidden />
            </button>
          </div>
          {!current || current.status === "unavailable" ? (
            <div className="row wrap">
              <p role="status" className="grow">
                {t(current?.session_configured ? labels.disconnectExpired : labels.offline)}
              </p>
              {current?.session_configured && (
                <button disabled={blocked} onClick={() => inspect({ kind: "disconnect" })}>
                  {t(labels.disconnect)}
                </button>
              )}
              <button disabled={busy} onClick={refresh}>
                {t(strings.common.retry)}
              </button>
            </div>
          ) : connected ? (
            <div className="row wrap">
              <div className="grow">
                <bdi>{current.identity || t(labels.connected)}</bdi>
                <dl className="account-facts">
                  {current.plan && (
                    <div>
                      <dt>{t(labels.plan)}</dt>
                      <dd>{current.plan}</dd>
                    </div>
                  )}
                  {current.credits_remaining !== undefined && (
                    <div>
                      <dt>{t(labels.balance)}</dt>
                      <dd>
                        {current.credits_remaining.toLocaleString(i18n.language, {
                          maximumFractionDigits: 6,
                        })}
                      </dd>
                    </div>
                  )}
                </dl>
              </div>
              {current.session_configured && (
                <button disabled={blocked} onClick={() => inspect({ kind: "disconnect" })}>
                  {t(labels.disconnect)}
                </button>
              )}
            </div>
          ) : (
            <div className="row wrap">
              <div className="grow">
                <strong>{t(labels.signedOut)}</strong>
                <p className="muted">
                  {t(current.sign_in_available ? labels.signedOutHint : labels.noSignIn)}
                </p>
              </div>
              {current.sign_in_available && (
                <button className="primary" disabled={blocked} onClick={() => setSigningIn(true)}>
                  {t(labels.signIn)}
                </button>
              )}
            </div>
          )}
        </section>
      )}
      {update.isError ? (
        <div className="failure row wrap" role="alert">
          <p className="grow">{t(labels.unconfirmed)}</p>
          <button onClick={refresh} disabled={busy}>
            {t(strings.common.refresh)}
          </button>
        </div>
      ) : (
        <div aria-live="polite" className="account-result">
          {update.isPending ? t(labels.changing) : notice ? t(notice) : null}
        </div>
      )}
      <section className="panel stack">
        <div className="row">
          <ShieldCheck size={21} aria-hidden />
          <h2>{t(labels.remote)}</h2>
        </div>
        <p className="muted">{t(labels.remoteHint)}</p>
        {connected &&
          current.consent_available &&
          remoteSources.map((source) => (
            <FundingSource
              key={source}
              source={source}
              account={current}
              busy={blocked}
              review={() => inspect({ kind: "grant", source })}
            />
          ))}
        {connected && !current.consent_available && <p>{t(labels.noConsent)}</p>}
        {connected && current.consent_available && (
          <>
            <h3>{t(labels.permissions)}</h3>
            {!current.grants.length && <p className="muted">{t(labels.none)}</p>}
            {current.grants.map((grant) => (
              <div className="account-line" key={grant.id}>
                <GrantDetails grant={grant} />
                <button
                  className="danger"
                  disabled={blocked}
                  onClick={() => inspect({ kind: "revoke", grant })}
                >
                  {t(labels.revoke)}
                </button>
              </div>
            ))}
          </>
        )}
      </section>
      {signingIn && current?.status === "signed_out" && current.sign_in_available && (
        <AccountSignIn close={() => setSigningIn(false)} signedIn={verified} />
      )}
      {review && (
        <Confirmation
          review={review}
          current={current}
          close={() => setReview(undefined)}
          confirm={() => {
            setReview(undefined);
            update.mutate(review);
          }}
        />
      )}
    </div>
  );
}

export default function Account() {
  const scope = useOperatorScope();
  return <Panel key={scope} scope={scope} />;
}
