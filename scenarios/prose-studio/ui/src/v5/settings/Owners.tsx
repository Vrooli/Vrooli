import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { request } from "../../features/models/client";
import { Item, External, Jump } from "./Shared";
import { useIntegration } from "./preferences";

function Connection({
  id,
  name,
  task,
}: {
  id: string;
  name: string;
  task: string;
}) {
  const { t } = useTranslation();

  const { data, isFetching, refetch } = useIntegration(id);
  return (
    <Item
      name={name}
      hint={task}
      on={data?.online}
      status={
        isFetching
          ? t(strings.studioSettings.checking)
          : data?.online
            ? [t(strings.studioSettings.online), data.version]
                .filter(Boolean)
                .join(" · ")
            : data?.status || t(strings.studioSettings.unavailable)
      }
    >
      <div className="row">
        <button
          className="link"
          disabled={isFetching}
          aria-label={t(strings.studioSettings.test) + name}
          onClick={() => void refetch()}
        >
          {t(strings.studioSettings.test2)}{" "}
        </button>
        <External href={data?.url}>{t(strings.studioSettings.manage)}</External>
      </div>
    </Item>
  );
}
export function Integrations() {
  const { t } = useTranslation();

  return (
    <>
      <p className="st-note">
        {t(
          strings.studioSettings
            .onlineMeansTheServiceAnsweredManageSignInReconnec,
        )}{" "}
      </p>
      <h3>{t(strings.studioSettings.sampleCollection)}</h3>
      <Connection
        name={t(strings.studioSettings.deviceControl)}
        id="device-control"
        task={t(
          strings.studioSettings.useABrowserSessionForACollectionYouApprove,
        )}
      />
      <Connection
        name={t(strings.studioSettings.secretsManager)}
        id="secrets-manager"
        task={t(
          strings.studioSettings.manageSavedConnectionsKeysStayInTheVault,
        )}
      />
      <h3>{t(strings.studioSettings.writingResearch)}</h3>
      <Connection
        name={t(strings.studioSettings.aIGateway)}
        id="ai-gateway"
        task={t(
          strings.studioSettings
            .manageLocalAndHostedWritingProvidersAndModelAcces,
        )}
      />
      <Connection
        name={t(strings.studioSettings.webSearch)}
        id="web-search"
        task={t(
          strings.studioSettings.researchAClaimUsingSearchTermsYouApprove,
        )}
      />
      <h3>{t(strings.studioSettings.documents)}</h3>
      <Connection
        name={t(strings.studioSettings.documentManager)}
        id="document-manager"
        task={t(strings.studioSettings.manageDocumentImportsAndExports)}
      />
      <Connection
        name={t(strings.studioSettings.contentDesk)}
        id="content-desk"
        task={t(strings.studioSettings.exchangeASelectedPieceAndItsBrief)}
      />
      <Jump to="downloads">{t(strings.studioSettings.setUpLocalModels)}</Jump>
    </>
  );
}
type Inventory = {
  inventoryComplete: boolean;
  roles: {
    id: string;
    label: string;
    description: string;
    local?: { provider: string; model: string; status: string }[];
  }[];
  bases?: { id: string; model: string }[];
  datasets?: string[];
};
export function Downloads() {
  const { t } = useTranslation();

  const gateway = useIntegration("ai-gateway");
  const models = useQuery({
    queryKey: ["settings", "models"],
    queryFn: () => request<Inventory>("/api/v1/models/roles"),
    retry: false,
  });
  const data = models.data;
  return (
    <>
      <p>
        {t(
          strings.studioSettings
            .aIGatewayManagesWritingModelDownloadsAndRemovalFo,
        )}{" "}
      </p>
      <div className="row">
        <External href={gateway.data?.url}>
          {t(strings.studioSettings.manageModels)}
        </External>
        <button
          className="link"
          disabled={models.isFetching}
          onClick={() => void models.refetch()}
        >
          {t(strings.studioSettings.refreshInventory)}{" "}
        </button>
      </div>
      {models.error && <p role="alert">{models.error.message}</p>}
      {models.isFetching && (
        <p role="status">{t(strings.studioSettings.checkingLocalModels)}</p>
      )}
      {data && !data.inventoryComplete && (
        <p className="st-note">
          {t(
            strings.studioSettings
              .theGatewayCouldNotVerifyTheFullLocalInventory,
          )}{" "}
        </p>
      )}
      {data && (
        <>
          <h3>{t(strings.studioSettings.writingModels)}</h3>
          {data.roles.map((role) => (
            <Item key={role.id} name={role.label} hint={role.description}>
              {role.local?.length
                ? role.local.map((m) => (
                    <div key={m.provider + m.model}>
                      {m.model} · {m.status}
                    </div>
                  ))
                : data.inventoryComplete
                  ? t(strings.studioSettings.noLocalModel)
                  : t(strings.studioSettings.unknown)}
            </Item>
          ))}
          <h3>{t(strings.studioSettings.trainingBases)}</h3>
          {data.bases?.map((base) => (
            <Item key={base.id} name={base.model} hint={base.id} />
          ))}
          {!data.bases?.length && (
            <p>{t(strings.studioSettings.noLocalTrainingBasesReported)}</p>
          )}
          <p>
            {data.datasets?.length ?? 0}{" "}
            {t(strings.studioSettings.savedDatasetManifests)}
          </p>
        </>
      )}
      <div className="row">
        <Jump to="compute">{t(strings.studioSettings.chooseAComputer)}</Jump>
        <Link to="/training" className="link">
          {t(strings.studioSettings.configureTraining)}{" "}
        </Link>
      </div>
    </>
  );
}
type AccountInfo = { id: string; display_name: string; role: string };
type MeterAmounts = Record<string, number | null> | null;
type Usage = {
  business_account_id: string;
  tier: string;
  billing_period: string;
  usage: MeterAmounts;
  limits?: MeterAmounts;
  remaining: MeterAmounts;
  reserved: MeterAmounts;
  wallet?: { livemode?: boolean; available?: number; on_hold?: number };
};
function GrantNotice({
  expiresAt,
  limit,
}: {
  expiresAt: string;
  limit: string;
}) {
  const { t } = useTranslation();
  const [expired, setExpired] = useState(
    () => Date.parse(expiresAt) <= Date.now(),
  );
  useEffect(() => {
    let timer: number;
    const check = () => {
      const remaining = Date.parse(expiresAt) - Date.now();
      if (remaining > 0)
        timer = window.setTimeout(check, Math.min(remaining, 2_000_000_000));
      else setExpired(true);
    };
    check();
    return () => window.clearTimeout(timer);
  }, [expiresAt]);
  return expired ? null : (
    <p role="status">
      {t(strings.studioSettings.planLimit)} {limit} ·{" "}
      {t(strings.studioSettings.verifiedUntil)}{" "}
      {new Date(expiresAt).toLocaleString()}
    </p>
  );
}

export function Account() {
  const { t } = useTranslation();
  const credits = (value?: number | null) =>
    value != null && Number.isSafeInteger(value)
      ? value.toLocaleString()
      : t(strings.studioSettings.unavailable);
  // Finite tiers can be overdrawn by exactly one. Only the limit itself
  // establishes whether a negative remaining amount means unlimited.
  const remaining = (summary: Usage) => {
    const balance = summary.remaining?.ai_credits;
    if (balance !== -1) return credits(balance);
    const limit = summary.limits?.ai_credits;
    if (limit === -1) return t(strings.studioSettings.unlimited);
    return credits(limit != null && limit >= 0 ? balance : null);
  };
  const billing = useLocation().pathname.endsWith("/credits");
  const owner = useIntegration("vrooli-onboarding");
  const [selected, select] = useState("");
  const accounts = useQuery({
    queryKey: ["settings", "accounts"],
    queryFn: () =>
      request<{ accounts: AccountInfo[] | null }>("/api/v1/settings/accounts"),
    retry: false,
    gcTime: 0,
  });
  const list =
    accounts.error || accounts.isFetching
      ? []
      : (accounts.data?.accounts ?? []);
  const account = list.find((a) => a.id === selected) ?? list[0];
  const id = account?.id;
  const usage = useQuery({
    queryKey: ["settings", "usage", id, accounts.dataUpdatedAt],
    queryFn: () =>
      request<Usage>(
        "/api/v1/settings/usage?business_account_id=" +
          encodeURIComponent(id ?? ""),
      ),
    enabled: !!id,
    retry: false,
    gcTime: 0,
  });
  const grant = useQuery({
    queryKey: ["settings", "entitlement", id, accounts.dataUpdatedAt],
    queryFn: () =>
      request<{
        business_account_id: string;
        expiresAt: string;
        minutesLimit: number;
      }>(
        "/api/v1/settings/entitlement?business_account_id=" +
          encodeURIComponent(id ?? ""),
      ),
    enabled: false,
    gcTime: 0,
    retry: false,
  });
  const summary =
    id &&
    !usage.error &&
    !usage.isFetching &&
    usage.data?.business_account_id === id
      ? usage.data
      : undefined;
  return (
    <>
      <Item
        name={t(strings.studioSettings.vrooliCustomerAccount)}
        hint={t(
          strings.studioSettings
            .manageTheSharedCustomerSignInInVrooliOnboardingSi,
        )}
      >
        <External href={owner.data?.url}>
          {t(strings.studioSettings.openOnboarding)}
        </External>
      </Item>
      <div className="row">
        <button
          className="link"
          disabled={accounts.isFetching}
          onClick={() => void accounts.refetch()}
        >
          {t(strings.studioSettings.refreshAccount)}{" "}
        </button>
        <Jump to={billing ? "account" : "credits"}>
          {billing
            ? t(strings.studioSettings.account)
            : t(strings.studioSettings.manageCredits)}
        </Jump>
      </div>
      {accounts.error && <p role="alert">{accounts.error.message}</p>}
      {accounts.isFetching ? (
        <p role="status">{t(strings.studioSettings.checkingSignIn)}</p>
      ) : !accounts.error && !account ? (
        <p>{t(strings.studioSettings.noLinkedBusinessAccounts)}</p>
      ) : null}
      {id && (
        <>
          <label>
            {t(strings.studioSettings.billingAccount)}{" "}
            <select value={id} onChange={(e) => select(e.target.value)}>
              {list.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.display_name} · {a.role}
                </option>
              ))}
            </select>
          </label>
          {usage.isFetching && (
            <p role="status">{t(strings.studioSettings.checkingUsage)}</p>
          )}
          {usage.error && <p role="alert">{usage.error.message}</p>}
          {summary && (
            <>
              <div className="st-balance">
                <div>
                  {t(strings.studioSettings.availableAICredits)} <br />
                  <b>{remaining(summary)}</b>
                </div>
                <div>
                  {summary.tier} · {summary.billing_period}
                  <br />
                  {credits(summary.reserved?.ai_credits)}{" "}
                  {t(strings.studioSettings.reserved)} <br />
                  {credits(summary.usage?.ai_credits)}{" "}
                  {t(strings.studioSettings.used)}{" "}
                </div>
              </div>
              <Item
                name={t(strings.studioSettings.computeMinutes)}
                hint={t(strings.studioSettings.computeAuthority)}
              >
                <button
                  className="outline"
                  disabled={grant.isFetching}
                  onClick={() => void grant.refetch()}
                >
                  {grant.isFetching
                    ? t(strings.studioSettings.checking)
                    : t(strings.studioSettings.verifyGrant)}
                </button>
              </Item>
              {grant.error && <p role="alert">{grant.error.message}</p>}
              {!grant.error &&
                !grant.isFetching &&
                grant.data?.business_account_id === id && (
                  <GrantNotice
                    key={grant.data.expiresAt}
                    expiresAt={grant.data.expiresAt}
                    limit={
                      grant.data.minutesLimit === -1
                        ? t(strings.studioSettings.unlimited)
                        : credits(grant.data.minutesLimit)
                    }
                  />
                )}
              {summary.wallet && (
                <Item
                  name={t(strings.studioSettings.wallet)}
                  hint={t(strings.studioSettings.availableOnHold)}
                >
                  {summary.wallet.livemode === true ? (
                    <>
                      {credits(summary.wallet.available)} ·{" "}
                      {credits(summary.wallet.on_hold)}
                    </>
                  ) : (
                    t(strings.studioSettings.unavailable)
                  )}
                </Item>
              )}
              <p className="quiet">
                {t(strings.studioSettings.updated)}{" "}
                {new Date(usage.dataUpdatedAt).toLocaleString()}
              </p>
            </>
          )}
        </>
      )}
      {billing ? (
        <>
          <h3>{t(strings.studioSettings.activity)}</h3>
          <Item
            name={t(strings.studioSettings.computeReceipts)}
            hint={t(
              strings.studioSettings
                .localEditingUsesNoCreditsProviderChargesAndRental,
            )}
          >
            <Link className="link" to="/settings/compute#activity">
              {t(strings.studioSettings.viewActivity)}{" "}
            </Link>
          </Item>
        </>
      ) : (
        <Jump to="backup">{t(strings.studioSettings.backUpYourLibrary)}</Jump>
      )}
    </>
  );
}
